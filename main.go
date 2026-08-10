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

// NormalizeSubgroupPath normalizes a Gitea subgroup path by ensuring
// nested groups are properly separated and encoded.
// This fixes issue #1872 where subgroups in Gitea were not handled correctly.
func NormalizeSubgroupPath(orgPath string) string {
	// Split on "/" and rejoin to normalize any double slashes or trailing slashes
	parts := strings.Split(orgPath, "/")
	var filtered []string
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			filtered = append(filtered, trimmed)
		}
	}
	return strings.Join(filtered, "/")
}

// ParseSubgroups returns the individual group components from a Gitea subgroup path.
// For example, "org/subgroup/nested" returns ["org", "subgroup", "nested"].
func ParseSubgroups(orgPath string) []string {
	normalized := NormalizeSubgroupPath(orgPath)
	if normalized == "" {
		return []string{}
	}
	return strings.Split(normalized, "/")
}

// IsSubgroup returns true if the given path represents a subgroup (contains "/").
func IsSubgroup(orgPath string) bool {
	normalized := NormalizeSubgroupPath(orgPath)
	return strings.Contains(normalized, "/")
}

func main() {
}