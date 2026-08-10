permissions := &WorkflowPermissions{
    Contents:     "read",
    PullRequests: "write",
    Issues:       "write",
}

cache := NewTokenCacheWithPermissions(50*time.Millisecond, fetchFunc, permissions)
token, err := cache.GetToken()