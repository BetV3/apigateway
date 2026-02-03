package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/bet/apigateway/internal/config"
	"github.com/bet/apigateway/internal/proxy"
)

type claimsKey struct{}

// Middleware creates an authentication middleware.
func Middleware(validator *JWTValidator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			route := proxy.RouteFromContext(r.Context())

			// Determine auth mode
			authMode := "none"
			var requiredRoles []string
			if route != nil {
				authMode = route.Auth.Mode
				requiredRoles = route.Auth.RequiredRoles
			}

			// Skip auth for routes with auth: none
			if authMode == "none" {
				next.ServeHTTP(w, r)
				return
			}

			// Extract token
			tokenString, err := ExtractToken(r)
			if err != nil {
				if authMode == "optional" && errors.Is(err, ErrMissingToken) {
					// Optional auth with no token - continue without auth
					next.ServeHTTP(w, r)
					return
				}
				writeAuthError(w, http.StatusUnauthorized, "missing or invalid authorization header")
				return
			}

			// Validate token
			claims, err := validator.Validate(tokenString)
			if err != nil {
				slog.Warn("token validation failed",
					"error", err,
					"path", r.URL.Path,
				)

				if authMode == "optional" {
					// Optional auth with invalid token - continue without auth
					next.ServeHTTP(w, r)
					return
				}

				statusCode := http.StatusUnauthorized
				message := "invalid token"
				if errors.Is(err, ErrExpiredToken) {
					message = "token has expired"
				} else if errors.Is(err, ErrInvalidIssuer) {
					message = "invalid token issuer"
				} else if errors.Is(err, ErrInvalidAudience) {
					message = "invalid token audience"
				}
				writeAuthError(w, statusCode, message)
				return
			}

			// Check required roles
			if len(requiredRoles) > 0 && !claims.HasAnyRole(requiredRoles) {
				writeAuthError(w, http.StatusForbidden, "insufficient permissions")
				return
			}

			// Add claims to context
			ctx := context.WithValue(r.Context(), claimsKey{}, claims)
			r = r.WithContext(ctx)

			// Set identity headers for backend
			r.Header.Set("X-User-Id", claims.Subject)
			if claims.Email != "" {
				r.Header.Set("X-User-Email", claims.Email)
			}
			if len(claims.Roles) > 0 {
				for _, role := range claims.Roles {
					r.Header.Add("X-User-Role", role)
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}

// ClaimsFromContext retrieves claims from the context.
func ClaimsFromContext(ctx context.Context) *Claims {
	claims, _ := ctx.Value(claimsKey{}).(*Claims)
	return claims
}

// ConfiguredMiddleware creates auth middleware only if JWKS URL is configured.
func ConfiguredMiddleware(cfg *config.AuthConfig) func(http.Handler) http.Handler {
	if cfg.JWKSURL == "" {
		// No JWKS URL configured, return a pass-through middleware
		return func(next http.Handler) http.Handler {
			return next
		}
	}

	validator := NewJWTValidator(cfg.JWKSURL, cfg.Issuer, cfg.Audience, cfg.CacheExpiration)
	return Middleware(validator)
}

func writeAuthError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write([]byte(`{"error":"` + message + `"}`))
}
