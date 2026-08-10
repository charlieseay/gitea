
package main

import (
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Token represents a GitHub App installation token.
type Token struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Permissions represents the configurable permissions for automatic tokens in Actions jobs.
// Each field corresponds to a GitHub Actions permission scope and can be set to
// "read", "write", or "none".
type Permissions struct {
	Actions            string `json:"actions,omitempty"`
	Checks             string `json:"checks,omitempty"`
	Contents           string `json:"contents,omitempty"`
	Deployments        string `json:"deployments,omitempty"`
	IDToken            string `json:"id-token,omitempty"`
	Issues             string `json:"issues,omitempty"`
	Discussions        string `json:"discussions,omitempty"`
	Packages           string `json:"packages,omitempty"`
	Pages              string `json:"pages,omitempty"`
	PullRequests       string `json:"pull-requests,omitempty"`
	RepositoryProjects string `json:"repository-projects,omitempty"`
	SecurityEvents     string `json:"security-events,omitempty"`
	Statuses           string `json:"statuses,omitempty"`
}

// TokenCacheConfig holds configuration for token cache creation including permissions.
type TokenCacheConfig struct {
	Buffer      time.Duration
	Permissions *Permissions
}

// TokenCache manages the caching and synchronized retrieval of GitHub App installation tokens.
type TokenCache struct {
	mu          sync.RWMutex
	token       *Token
	sfGroup     singleflight.Group
	buffer      time.Duration
	fetchFunc   func() (*Token, error)
	permissions *Permissions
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
		fetchFunc:   fetchFunc,
		permissions: cfg.Permissions,
	}
}

// GetPermissions returns the configured permissions for this token cache.
func (c *TokenCache) GetPermissions() *Permissions {
	return c.permissions
}

// SetPermissions updates the permissions configuration and invalidates the cached token
// so that the next call to GetToken will fetch a new token with the updated permissions.
func (c *TokenCache) SetPermissions(p *Permissions) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.permissions = p
	// Invalidate cached token so next request fetches with new permissions
	c.token = nil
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
