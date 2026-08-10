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

// ParseSubgroups parses a Gitea group path that may contain subgroups.
// Gitea supports nested groups/organizations separated by "/".
// For example: "org/subgroup/subsubgroup" returns ["org", "subgroup", "subsubgroup"].
func ParseSubgroups(groupPath string) []string {
	if groupPath == "" {
		return []string{}
	}
	parts := []string{}
	current := ""
	for i := 0; i < len(groupPath); i++ {
		if groupPath[i] == '/' {
			if current != "" {
				parts = append(parts, current)
				current = ""
			}
		} else {
			current += string(groupPath[i])
		}
	}
	if current != "" {
		parts = append(parts, current)
	}
	return parts
}

// GetTopLevelGroup returns the top-level organization/group from a potentially nested group path.
// For example: "org/subgroup/repo" returns "org".
func GetTopLevelGroup(groupPath string) string {
	parts := ParseSubgroups(groupPath)
	if len(parts) == 0 {
		return ""
	}
	return parts[0]
}

// GetSubgroupPath returns the subgroup path (everything after the top-level group).
// For example: "org/subgroup/subsubgroup" returns "subgroup/subsubgroup".
func GetSubgroupPath(groupPath string) string {
	parts := ParseSubgroups(groupPath)
	if len(parts) <= 1 {
		return ""
	}
	result := ""
	for i := 1; i < len(parts); i++ {
		if i > 1 {
			result += "/"
		}
		result += parts[i]
	}
	return result
}

func main() {
}