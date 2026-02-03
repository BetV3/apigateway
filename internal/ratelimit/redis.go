package ratelimit

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisLimiter implements a Redis-based sliding window rate limiter.
type RedisLimiter struct {
	client *redis.Client
}

// NewRedisLimiter creates a new Redis rate limiter.
func NewRedisLimiter(addr, password string, db int) *RedisLimiter {
	client := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: password,
		DB:       db,
	})

	return &RedisLimiter{client: client}
}

// Allow checks if a request is allowed using sliding window log algorithm.
func (r *RedisLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration, burst int) (*Result, error) {
	now := time.Now()
	windowStart := now.Add(-window).UnixMilli()

	// Use Lua script for atomic operation
	script := redis.NewScript(`
		local key = KEYS[1]
		local now = tonumber(ARGV[1])
		local window_start = tonumber(ARGV[2])
		local limit = tonumber(ARGV[3])
		local window_ms = tonumber(ARGV[4])

		-- Remove old entries
		redis.call('ZREMRANGEBYSCORE', key, '-inf', window_start)

		-- Count current requests
		local count = redis.call('ZCARD', key)

		if count < limit then
			-- Add this request
			redis.call('ZADD', key, now, now .. '-' .. math.random())
			redis.call('PEXPIRE', key, window_ms)
			return {1, limit - count - 1, 0}
		else
			-- Get oldest entry to calculate retry after
			local oldest = redis.call('ZRANGE', key, 0, 0, 'WITHSCORES')
			local retry_after = 0
			if #oldest > 0 then
				retry_after = tonumber(oldest[2]) + window_ms - now
				if retry_after < 0 then retry_after = 0 end
			end
			return {0, 0, retry_after}
		end
	`)

	result, err := script.Run(ctx, r.client, []string{key},
		now.UnixMilli(),
		windowStart,
		limit,
		window.Milliseconds(),
	).Int64Slice()

	if err != nil {
		return nil, err
	}

	return &Result{
		Allowed:    result[0] == 1,
		Remaining:  int(result[1]),
		RetryAfter: time.Duration(result[2]) * time.Millisecond,
	}, nil
}

// Ping checks the Redis connection.
func (r *RedisLimiter) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}

// Close closes the Redis connection.
func (r *RedisLimiter) Close() error {
	return r.client.Close()
}
