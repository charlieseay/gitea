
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
// nested groups are properly separated with forward slashes.
// This fixes issue #1872 where subgroup paths were not handled correctly.
func NormalizeSubgroupPath(path string) string {
	// Split on both forward and backward slashes, then rejoin with forward slashes
	parts := strings.FieldsFunc(path, func(r rune) bool {
		return r == '/' || r == '\\'
	})

	// Filter out empty parts
	filtered := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			filtered = append(filtered, p)
		}
	}

	return strings.Join(filtered, "/")
}

// ParseSubgroupOrg parses a Gitea organization path that may contain subgroups.
// Returns the top-level org and the full subgroup path.
// Example: "org/subgroup1/subgroup2" -> ("org", "subgroup1/subgroup2")
func ParseSubgroupOrg(orgPath string) (topLevel string, subgroups string) {
	normalized := NormalizeSubgroupPath(orgPath)
	parts := strings.SplitN(normalized, "/", 2)
	if len(parts) == 1 {
		return parts[0], ""
	}
	return parts[0], parts[1]
}

func main() {
}
