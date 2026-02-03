package proxy

import (
	"context"

	"github.com/bet/apigateway/internal/config"
)

type contextKey string

const routeContextKey contextKey = "route"

// WithRoute adds the matched route to the context.
func WithRoute(ctx context.Context, route *config.Route) context.Context {
	return context.WithValue(ctx, routeContextKey, route)
}

// RouteFromContext retrieves the matched route from the context.
func RouteFromContext(ctx context.Context) *config.Route {
	route, _ := ctx.Value(routeContextKey).(*config.Route)
	return route
}
