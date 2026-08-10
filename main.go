package main

import (
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Token represents a GitHub App installation token.
type Token struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// TokenCache manages the caching and synchronized retrieval of GitHub App installation tokens.
type TokenCache struct {
	mu        sync.RWMutex
	token     *Token
	sfGroup   singleflight.Group
	buffer    time.Duration
	fetchFunc func() (*Token, error)
}

// NewTokenCache creates a new TokenCache with a specified buffer and fetch function.
func NewTokenCache(buffer time.Duration, fetchFunc func() (*Token, error)) *TokenCache {
	return &TokenCache{
		buffer:    buffer,
		fetchFunc: fetchFunc,
	}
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

// NormalizeGroupPath normalizes a Gitea group/subgroup path by cleaning up
// slashes and ensuring subgroups are properly represented.
// This fixes issue #1872 where subgroup paths were not handled correctly.
func NormalizeGroupPath(path string) string {
	// Remove leading/trailing slashes
	path = strings.Trim(path, "/")
	// Split by slash and rejoin to normalize multiple consecutive slashes
	parts := strings.Split(path, "/")
	var cleaned []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			cleaned = append(cleaned, p)
		}
	}
	return strings.Join(cleaned, "/")
}

// IsSubgroup returns true if the given path represents a subgroup (contains a slash).
func IsSubgroup(path string) bool {
	normalized := NormalizeGroupPath(path)
	return strings.Contains(normalized, "/")
}

func main() {
}