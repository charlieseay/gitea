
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

// ParseSubgroupPath parses a Gitea group path that may contain subgroups.
// For example, "group/subgroup/repo" returns ["group", "subgroup"] as groups
// and "repo" as the repository name.
// This supports Gitea's subgroup feature (issue #1872).
func ParseSubgroupPath(fullPath string) (groups []string, repo string) {
	if fullPath == "" {
		return nil, ""
	}

	parts := splitPath(fullPath)
	if len(parts) == 0 {
		return nil, ""
	}
	if len(parts) == 1 {
		return nil, parts[0]
	}

	// Last element is the repo, everything before is groups/subgroups
	groups = parts[:len(parts)-1]
	repo = parts[len(parts)-1]
	return groups, repo
}

// splitPath splits a path by "/" separator, filtering empty parts.
func splitPath(path string) []string {
	var parts []string
	start := 0
	for i := 0; i <= len(path); i++ {
		if i == len(path) || path[i] == '/' {
			if i > start {
				parts = append(parts, path[start:i])
			}
			start = i + 1
		}
	}
	return parts
}

// BuildSubgroupURL constructs a Gitea API URL that supports subgroups.
// baseURL is the Gitea instance URL, orgPath may contain nested subgroups,
// and repoName is the repository name.
func BuildSubgroupURL(baseURL, orgPath, repoName string) string {
	if baseURL == "" {
		return ""
	}
	// Trim trailing slash from baseURL
	for len(baseURL) > 0 && baseURL[len(baseURL)-1] == '/' {
		baseURL = baseURL[:len(baseURL)-1]
	}
	if orgPath == "" && repoName == "" {
		return baseURL
	}
	if orgPath == "" {
		return baseURL + "/" + repoName
	}
	if repoName == "" {
		return baseURL + "/" + orgPath
	}
	return baseURL + "/" + orgPath + "/" + repoName
}

func main() {
}
