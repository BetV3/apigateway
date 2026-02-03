package ratelimit

import (
	"context"
	"time"
)

// Result represents the result of a rate limit check.
type Result struct {
	Allowed    bool
	Remaining  int
	RetryAfter time.Duration
}

// Limiter is the interface for rate limiters.
type Limiter interface {
	// Allow checks if a request is allowed for the given key.
	Allow(ctx context.Context, key string, limit int, window time.Duration, burst int) (*Result, error)
}

// KeyDeriver derives rate limit keys from requests.
type KeyDeriver interface {
	// Derive returns the rate limit key for a request.
	Derive(keyType string, clientIP string, userID string, apiKey string) string
}

// DefaultKeyDeriver implements KeyDeriver.
type DefaultKeyDeriver struct{}

// Derive returns the rate limit key based on the key type.
func (d *DefaultKeyDeriver) Derive(keyType string, clientIP string, userID string, apiKey string) string {
	switch keyType {
	case "user":
		if userID != "" {
			return "user:" + userID
		}
		return "ip:" + clientIP
	case "apikey":
		if apiKey != "" {
			return "apikey:" + apiKey
		}
		return "ip:" + clientIP
	default: // "ip"
		return "ip:" + clientIP
	}
}
