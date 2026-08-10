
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

func TestParseSubgroupPath(t *testing.T) {
	tests := []struct {
		name           string
		fullPath       string
		expectedGroups []string
		expectedRepo   string
	}{
		{
			name:           "empty path",
			fullPath:       "",
			expectedGroups: nil,
			expectedRepo:   "",
		},
		{
			name:           "repo only",
			fullPath:       "myrepo",
			expectedGroups: nil,
			expectedRepo:   "myrepo",
		},
		{
			name:           "group and repo",
			fullPath:       "mygroup/myrepo",
			expectedGroups: []string{"mygroup"},
			expectedRepo:   "myrepo",
		},
		{
			name:           "group subgroup and repo",
			fullPath:       "mygroup/subgroup/myrepo",
			expectedGroups: []string{"mygroup", "subgroup"},
			expectedRepo:   "myrepo",
		},
		{
			name:           "deep subgroups",
			fullPath:       "a/b/c/d/repo",
			expectedGroups: []string{"a", "b", "c", "d"},
			expectedRepo:   "repo",
		},
		{
			name:           "trailing slash ignored",
			fullPath:       "group/repo/",
			expectedGroups: []string{"group"},
			expectedRepo:   "repo",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			groups, repo := ParseSubgroupPath(tt.fullPath)
			if repo != tt.expectedRepo {
				t.Errorf("expected repo %q, got %q", tt.expectedRepo, repo)
			}
			if len(groups) != len(tt.expectedGroups) {
				t.Errorf("expected groups %v, got %v", tt.expectedGroups, groups)
				return
			}
			for i, g := range groups {
				if g != tt.expectedGroups[i] {
					t.Errorf("expected group[%d] = %q, got %q", i, tt.expectedGroups[i], g)
				}
			}
		})
	}
}

func TestBuildSubgroupURL(t *testing.T) {
	tests := []struct {
		name        string
		baseURL     string
		orgPath     string
		repoName    string
		expectedURL string
	}{
		{
			name:        "simple group and repo",
			baseURL:     "https://gitea.example.com",
			orgPath:     "mygroup",
			repoName:    "myrepo",
			expectedURL: "https://gitea.example.com/mygroup/myrepo",
		},
		{
			name:        "subgroup path",
			baseURL:     "https://gitea.example.com",
			orgPath:     "mygroup/subgroup",
			repoName:    "myrepo",
			expectedURL: "https://gitea.example.com/mygroup/subgroup/myrepo",
		},
		{
			name:        "trailing slash in baseURL",
			baseURL:     "https://gitea.example.com/",
			orgPath:     "mygroup",
			repoName:    "myrepo",
			expectedURL: "https://gitea.example.com/mygroup/myrepo",
		},
		{
			name:        "empty orgPath",
			baseURL:     "https://gitea.example.com",
			orgPath:     "",
			repoName:    "myrepo",
			expectedURL: "https://gitea.example.com/myrepo",
		},
		{
			name:        "empty repoName",
			baseURL:     "https://gitea.example.com",
			orgPath:     "mygroup",
			repoName:    "",
			expectedURL: "https://gitea.example.com/mygroup",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildSubgroupURL(tt.baseURL, tt.orgPath, tt.repoName)
			if got != tt.expectedURL {
				t.Errorf("expected %q, got %q", tt.expectedURL, got)
			}
		})
	}
}
