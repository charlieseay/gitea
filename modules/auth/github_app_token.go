// Copyright 2024 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package auth

import (
	"context"
	"fmt"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// TokenExpiryBuffer is the time before actual expiration when we consider a token expired
const TokenExpiryBuffer = 2 * time.Minute

type cachedToken struct {
	Token  string
	Expiry time.Time
}

// GitHubAppTokenCache provides thread-safe caching of GitHub App installation tokens
type GitHubAppTokenCache struct {
	mu     sync.RWMutex
	tokens map[int64]*cachedToken // keyed by installation ID
	sfg    singleflight.Group
}

// NewGitHubAppTokenCache creates a new token cache
func NewGitHubAppTokenCache() *GitHubAppTokenCache {
	return &GitHubAppTokenCache{
		tokens: make(map[int64]*cachedToken),
	}
}

// GetToken retrieves a valid token for the given installation ID.
// If the cached token is expired or near expiration, it triggers a refresh.
// Concurrent requests for the same installation ID are coalesced using singleflight.
func (c *GitHubAppTokenCache) GetToken(ctx context.Context, installationID int64, refreshFunc func(context.Context, int64) (string, time.Time, error)) (string, error) {
	// Fast path: check if we have a valid cached token
	c.mu.RLock()
	if cached, exists := c.tokens[installationID]; exists {
		if time.Now().Add(TokenExpiryBuffer).Before(cached.Expiry) {
			token := cached.Token
			c.mu.RUnlock()
			return token, nil
		}
	}
	c.mu.RUnlock()

	// Token is expired or near expiration - use singleflight to ensure only one refresh
	key := fmt.Sprintf("github-token-refresh-%d", installationID)
	val, err, _ := c.sfg.Do(key, func() (interface{}, error) {
		// Double-check pattern: another goroutine might have refreshed while we waited
		c.mu.RLock()
		if cached, exists := c.tokens[installationID]; exists {
			if time.Now().Add(TokenExpiryBuffer).Before(cached.Expiry) {
				token := cached.Token
				c.mu.RUnlock()
				return token, nil
			}
		}
		c.mu.RUnlock()

		// Actually refresh the token
		token, expiry, err := refreshFunc(ctx, installationID)
		if err != nil {
			return "", err
		}

		// Update cache with new token
		c.mu.Lock()
		c.tokens[installationID] = &cachedToken{
			Token:  token,
			Expiry: expiry,
		}
		c.mu.Unlock()

		return token, nil
	})

	if err != nil {
		return "", err
	}
	return val.(string), nil
}

// InvalidateToken removes a token from the cache, forcing a refresh on next access
func (c *GitHubAppTokenCache) InvalidateToken(installationID int64) {
	c.mu.Lock()
	delete(c.tokens, installationID)
	c.mu.Unlock()
}
