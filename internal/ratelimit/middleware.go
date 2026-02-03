package ratelimit

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/bet/apigateway/internal/auth"
	"github.com/bet/apigateway/internal/config"
	"github.com/bet/apigateway/internal/middleware"
	"github.com/bet/apigateway/internal/proxy"
)

// Middleware creates rate limiting middleware.
func Middleware(limiter Limiter, fallback Limiter) func(http.Handler) http.Handler {
	keyDeriver := &DefaultKeyDeriver{}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			route := proxy.RouteFromContext(r.Context())

			// Skip if no rate limit configured
			if route == nil || route.RateLimit == nil {
				next.ServeHTTP(w, r)
				return
			}

			cfg := route.RateLimit

			// Derive the rate limit key
			clientIP := getClientIP(r)
			userID := ""
			if claims := auth.ClaimsFromContext(r.Context()); claims != nil {
				userID = claims.Subject
			}
			apiKey := r.Header.Get("X-API-Key")

			key := keyDeriver.Derive(cfg.Key, clientIP, userID, apiKey)
			fullKey := "ratelimit:" + route.Path + ":" + key

			// Check rate limit
			ctx, cancel := context.WithTimeout(r.Context(), 100*time.Millisecond)
			defer cancel()

			result, err := limiter.Allow(ctx, fullKey, cfg.Requests, cfg.Window, cfg.Burst)

			if err != nil {
				slog.Warn("rate limiter error, using fallback", "error", err)
				// Try fallback if primary fails
				if fallback != nil {
					result, err = fallback.Allow(r.Context(), fullKey, cfg.Requests, cfg.Window, cfg.Burst)
				}
			}

			if err != nil {
				// If both fail, allow the request (fail open)
				slog.Error("rate limiter failed completely", "error", err)
				next.ServeHTTP(w, r)
				return
			}

			// Set rate limit headers
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(cfg.Requests))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(result.Remaining))

			if !result.Allowed {
				middleware.RecordRateLimited(route.Path, cfg.Key)

				w.Header().Set("Retry-After", strconv.Itoa(int(result.RetryAfter.Seconds())+1))
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				w.Write([]byte(`{"error":"rate limit exceeded"}`))
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// NewLimiterFromConfig creates a limiter based on configuration.
func NewLimiterFromConfig(cfg *config.RedisConfig) (primary Limiter, fallback Limiter) {
	fallback = NewMemoryLimiter()

	if cfg.Addr == "" {
		// No Redis configured, use memory only
		return fallback, nil
	}

	redisLimiter := NewRedisLimiter(cfg.Addr, cfg.Password, cfg.DB)

	// Test Redis connection
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := redisLimiter.Ping(ctx); err != nil {
		slog.Warn("Redis not available, using memory limiter", "error", err)
		return fallback, nil
	}

	slog.Info("using Redis rate limiter", "addr", cfg.Addr)
	return redisLimiter, fallback
}

func getClientIP(r *http.Request) string {
	if ip := r.Header.Get("X-Real-IP"); ip != "" {
		return ip
	}
	if ip := r.Header.Get("X-Forwarded-For"); ip != "" {
		return ip
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	return ip
}
