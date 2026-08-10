package main

import (
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// WorkflowPermissions defines the permissions for an automatic token in a GitHub Actions job.
type WorkflowPermissions struct {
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

// Token represents a GitHub App installation token.
type Token struct {
	Token       string               `json:"token"`
	ExpiresAt   time.Time            `json:"expires_at"`
	Permissions *WorkflowPermissions `json:"permissions,omitempty"`
}

// TokenCache manages the caching and synchronized retrieval of GitHub App installation tokens.
type TokenCache struct {
	mu          sync.RWMutex
	token       *Token
	sfGroup     singleflight.Group
	buffer      time.Duration
	fetchFunc   func() (*Token, error)
	permissions *WorkflowPermissions
}

// TokenCacheOption is a functional option for configuring a TokenCache.
type TokenCacheOption func(*TokenCache)

// WithPermissions sets the desired permissions for tokens requested by this cache.
func WithPermissions(p *WorkflowPermissions) TokenCacheOption {
	return func(c *TokenCache) {
		c.permissions = p
	}
}

// NewTokenCache creates a new TokenCache with a specified buffer and fetch function.
func NewTokenCache(buffer time.Duration, fetchFunc func() (*Token, error), opts ...TokenCacheOption) *TokenCache {
	c := &TokenCache{
		buffer:    buffer,
		fetchFunc: fetchFunc,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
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

// GetPermissions returns the configured permissions for this token cache.
func (c *TokenCache) GetPermissions() *WorkflowPermissions {
	return c.permissions
}

func main() {
}