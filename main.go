package main

import (
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Token represents a GitHub App installation token.
type Token struct {
	Token       string            `json:"token"`
	ExpiresAt   time.Time         `json:"expires_at"`
	Permissions map[string]string `json:"permissions,omitempty"`
}

// TokenCacheConfig holds configuration for the TokenCache including permission settings.
type TokenCacheConfig struct {
	// Buffer is the duration before expiry to consider the token as expired.
	Buffer time.Duration
	// Permissions defines the permission scopes for automatic tokens in Actions jobs.
	// Example: {"contents": "read", "pull_requests": "write"}
	Permissions map[string]string
}

// TokenCache manages the caching and synchronized retrieval of GitHub App installation tokens.
type TokenCache struct {
	mu          sync.RWMutex
	token       *Token
	sfGroup     singleflight.Group
	buffer      time.Duration
	permissions map[string]string
	fetchFunc   func() (*Token, error)
}

// NewTokenCache creates a new TokenCache with a specified buffer and fetch function.
func NewTokenCache(buffer time.Duration, fetchFunc func() (*Token, error)) *TokenCache {
	return &TokenCache{
		buffer:    buffer,
		fetchFunc: fetchFunc,
	}
}

// NewTokenCacheWithConfig creates a new TokenCache with full configuration including permissions.
func NewTokenCacheWithConfig(cfg TokenCacheConfig, fetchFunc func() (*Token, error)) *TokenCache {
	return &TokenCache{
		buffer:      cfg.Buffer,
		permissions: cfg.Permissions,
		fetchFunc:   fetchFunc,
	}
}

// SetPermissions configures the permission scopes for automatic tokens of Actions jobs.
// Permissions map keys are permission names (e.g., "contents", "pull_requests"),
// and values are access levels (e.g., "read", "write", "none").
func (c *TokenCache) SetPermissions(permissions map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.permissions = permissions
	// Invalidate cached token so next GetToken call fetches with new permissions
	c.token = nil
}

// GetPermissions returns the currently configured permission scopes.
func (c *TokenCache) GetPermissions() map[string]string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.permissions == nil {
		return nil
	}
	result := make(map[string]string, len(c.permissions))
	for k, v := range c.permissions {
		result[k] = v
	}
	return result
}

// GetToken retrieves a valid token from the cache, or refreshes it if expired or nearing expiration.
func (c *TokenCache) GetToken() (string, error) {
	// 1. Fast path: read lock to check if we have a valid cached token
	c.mu.RLock()
	if c.token != nil && time.Now().Add(c.buffer).Before(c.token.ExpiresAt) {
		token := c.token.Token
		c.mu.RUnlock()
		return token, nil
	}
	c.mu.RUnlock()

	// 2. Slow path: token is expired or nearing expiration. Use singleflight to refresh.
	val, err, _ := c.sfGroup.Do("github-token-refresh", func() (interface{}, error) {
		// Double-checked locking: check cache again inside the singleflight
		c.mu.RLock()
		if c.token != nil && time.Now().Add(c.buffer).Before(c.token.ExpiresAt) {
			token := c.token.Token
			c.mu.RUnlock()
			return token, nil
		}
		c.mu.RUnlock()

		// Call the fetch function to get a fresh token
		freshToken, err := c.fetchFunc()
		if err != nil {
			return nil, err
		}

		// Update the cache with write lock
		c.mu.Lock()
		c.token = freshToken
		c.mu.Unlock()

		return freshToken.Token, nil
	})

	if err != nil {
		return "", err
	}
	return val.(string), nil
}

func main() {
}