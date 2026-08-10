
package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTokenCacheConcurrency(t *testing.T) {
	var callCount int64

	// Create a mock HTTP server simulating the GitHub App installation token endpoint
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Increment call count atomically
		atomic.AddInt64(&callCount, 1)

		// Return a token that expires in 200 milliseconds
		expiresAt := time.Now().Add(200 * time.Millisecond)
		tokenResp := Token{
			Token:     "mock-token",
			ExpiresAt: expiresAt,
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(tokenResp)
	}))
	defer server.Close()

	// Define the fetch function that calls the mock server
	fetchFunc := func() (*Token, error) {
		resp, err := http.Get(server.URL)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()

		var token Token
		if err := json.NewDecoder(resp.Body).Decode(&token); err != nil {
			return nil, err
		}
		return &token, nil
	}

	// Create TokenCache with a 50ms buffer.
	// Since the token expires in 200ms, it will be considered expired after 150ms.
	buffer := 50 * time.Millisecond
	cache := NewTokenCache(buffer, fetchFunc)

	// We will run the concurrency test for 400ms to cover multiple expiration cycles.
	stopChan := make(chan struct{})
	var gotExpiredToken int32
	var totalRequests int64

	const numGoroutines = 50
	var wg sync.WaitGroup

	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stopChan:
					return
				default:
					tokenStr, err := cache.GetToken()
					if err != nil {
						t.Errorf("Failed to get token: %v", err)
						return
					}
					if tokenStr != "mock-token" {
						t.Errorf("Expected token 'mock-token', got '%s'", tokenStr)
						return
					}
					atomic.AddInt64(&totalRequests, 1)

					// Verify token validity
					cache.mu.RLock()
					cachedToken := cache.token
					cache.mu.RUnlock()

					if cachedToken == nil {
						t.Error("Cached token is nil")
						return
					}

					// Check if the token returned is expired
					if time.Now().After(cachedToken.ExpiresAt) {
						atomic.StoreInt32(&gotExpiredToken, 1)
					}

					// Small sleep to prevent tight loop CPU exhaustion
					time.Sleep(2 * time.Millisecond)
				}
			}
		}()
	}

	// Let the goroutines run for 400ms
	time.Sleep(400 * time.Millisecond)
	close(stopChan)
	wg.Wait()

	// Assertions
	if atomic.LoadInt32(&gotExpiredToken) == 1 {
		t.Error("A goroutine received an expired token")
	}

	finalCallCount := atomic.LoadInt64(&callCount)
	t.Logf("Total requests: %d, API calls: %d", atomic.LoadInt64(&totalRequests), finalCallCount)

	// Since the token expires in 200ms and buffer is 50ms, the token is refreshed every 150ms.
	// Over 400ms, we expect exactly 3 calls (at t=0, t=150ms, t=300ms).
	// Let's allow a small margin (e.g., 2 to 4 calls) due to timing variations,
	// but definitely not 50+ calls.
	if finalCallCount < 2 || finalCallCount > 4 {
		t.Errorf("Expected between 2 and 4 API calls, got %d", finalCallCount)
	}
}

func TestPermissionsConfiguration(t *testing.T) {
	fetchFunc := func() (*Token, error) {
		return &Token{
			Token:     "test-token",
			ExpiresAt: time.Now().Add(1 * time.Hour),
		}, nil
	}

	t.Run("NewTokenCacheWithConfig sets permissions", func(t *testing.T) {
		perms := &Permissions{
			Contents:     "read",
			PullRequests: "write",
			Issues:       "none",
		}
		cfg := TokenCacheConfig{
			Buffer:      50 * time.Millisecond,
			Permissions: perms,
		}
		cache := NewTokenCacheWithConfig(cfg, fetchFunc)

		got := cache.GetPermissions()
		if got == nil {
			t.Fatal("Expected permissions to be set, got nil")
		}
		if got.Contents != "read" {
			t.Errorf("Expected Contents='read', got '%s'", got.Contents)
		}
		if got.PullRequests != "write" {
			t.Errorf("Expected PullRequests='write', got '%s'", got.PullRequests)
		}
		if got.Issues != "none" {
			t.Errorf("Expected Issues='none', got '%s'", got.Issues)
		}
	})

	t.Run("SetPermissions updates and invalidates cache", func(t *testing.T) {
		cache := NewTokenCache(50*time.Millisecond, fetchFunc)

		// Get a token to populate cache
		_, err := cache.GetToken()
		if err != nil {
			t.Fatalf("Failed to get token: %v", err)
		}

		// Verify token is cached
		cache.mu.RLock()
		if cache.token == nil {
			t.Fatal("Expected token to be cached")
		}
		cache.mu.RUnlock()

		// Update permissions - should invalidate cache
		newPerms := &Permissions{
			Contents: "write",
			Actions:  "read",
		}
		cache.SetPermissions(newPerms)

		// Verify cache was invalidated
		cache.mu.RLock()
		if cache.token != nil {
			t.Error("Expected token cache to be invalidated after SetPermissions")
		}
		cache.mu.RUnlock()

		// Verify permissions were updated
		got := cache.GetPermissions()
		if got == nil {
			t.Fatal("Expected permissions to be set")
		}
		if got.Contents != "write" {
			t.Errorf("Expected Contents='write', got '%s'", got.Contents)
		}
	})

	t.Run("NewTokenCache has nil permissions by default", func(t *testing.T) {
		cache := NewTokenCache(50*time.Millisecond, fetchFunc)
		if cache.GetPermissions() != nil {
			t.Error("Expected nil permissions for default TokenCache")
		}
	})
}
