package ratelimit

import (
	"context"
	"sync"
	"time"
)

// MemoryLimiter implements an in-memory token bucket rate limiter.
type MemoryLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	cleanup *time.Ticker
	done    chan struct{}
}

type bucket struct {
	tokens     float64
	lastRefill time.Time
	limit      int
	window     time.Duration
}

// NewMemoryLimiter creates a new in-memory rate limiter.
func NewMemoryLimiter() *MemoryLimiter {
	m := &MemoryLimiter{
		buckets: make(map[string]*bucket),
		cleanup: time.NewTicker(time.Minute),
		done:    make(chan struct{}),
	}

	go m.cleanupLoop()
	return m
}

// Allow checks if a request is allowed.
func (m *MemoryLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration, burst int) (*Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()

	b, exists := m.buckets[key]
	if !exists {
		// Create new bucket with full tokens
		b = &bucket{
			tokens:     float64(burst),
			lastRefill: now,
			limit:      limit,
			window:     window,
		}
		m.buckets[key] = b
	}

	// Refill tokens based on time passed
	elapsed := now.Sub(b.lastRefill)
	refillRate := float64(limit) / window.Seconds()
	b.tokens += elapsed.Seconds() * refillRate
	if b.tokens > float64(burst) {
		b.tokens = float64(burst)
	}
	b.lastRefill = now

	// Check if request is allowed
	if b.tokens >= 1 {
		b.tokens--
		return &Result{
			Allowed:   true,
			Remaining: int(b.tokens),
		}, nil
	}

	// Calculate retry after
	tokensNeeded := 1 - b.tokens
	retryAfter := time.Duration(tokensNeeded/refillRate*1000) * time.Millisecond

	return &Result{
		Allowed:    false,
		Remaining:  0,
		RetryAfter: retryAfter,
	}, nil
}

func (m *MemoryLimiter) cleanupLoop() {
	for {
		select {
		case <-m.cleanup.C:
			m.cleanupExpired()
		case <-m.done:
			return
		}
	}
}

func (m *MemoryLimiter) cleanupExpired() {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()
	for key, b := range m.buckets {
		// Remove buckets that haven't been used in 2x window
		if now.Sub(b.lastRefill) > 2*b.window {
			delete(m.buckets, key)
		}
	}
}

// Close stops the cleanup goroutine.
func (m *MemoryLimiter) Close() {
	close(m.done)
	m.cleanup.Stop()
}
