package main

import (
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Permission represents the access level for a specific permission scope.
type Permission string

const (
	PermissionRead  Permission = "read"
	PermissionWrite Permission = "write"
	PermissionNone  Permission = "none"
)

// Permissions defines the configurable permissions for an automatic token of an Actions job.
type Permissions struct {
	Actions            Permission `json:"actions,omitempty"`
	Checks             Permission `json:"checks,omitempty"`
	Contents           Permission `json:"contents,omitempty"`
	Deployments        Permission `json:"deployments,omitempty"`
	Issues             Permission `json:"issues,omitempty"`
	Metadata           Permission `json:"metadata,omitempty"`
	Packages           Permission `json:"packages,omitempty"`
	PullRequests       Permission `json:"pull-requests,omitempty"`
	RepositoryProjects Permission `json:"repository-projects,omitempty"`
	SecurityEvents     Permission `json:"security-events,omitempty"`
	Statuses           Permission `json:"statuses,omitempty"`
}

// Token represents a GitHub App installation token.
type Token struct {
	Token       string      `json:"token"`
	ExpiresAt   time.Time   `json:"expires_at"`
	Permissions Permissions `json:"permissions,omitempty"`
}

// TokenCacheConfig holds configuration for creating a TokenCache.
type TokenCacheConfig struct {
	Buffer      time.Duration
	FetchFunc   func() (*Token, error)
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
func NewTokenCacheWithConfig(cfg TokenCacheConfig) *TokenCache {
	return &TokenCache{
		buffer:      cfg.Buffer,
		fetchFunc:   cfg.FetchFunc,
		permissions: cfg.Permissions,
	}
}

// GetPermissions returns the configured permissions for this token cache.
func (c *TokenCache) GetPermissions() *Permissions {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.permissions
}

// SetPermissions updates the configured permissions and invalidates the cached token
// so it will be refreshed with the new permissions on the next GetToken call.
func (c *TokenCache) SetPermissions(perms *Permissions) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.permissions = perms
	// Invalidate cached token so next call fetches with new permissions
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