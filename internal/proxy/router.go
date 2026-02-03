package proxy

import (
	"net/http"
	"sort"
	"strings"

	"github.com/bet/apigateway/internal/config"
)

// Router handles route matching and dispatching.
type Router struct {
	routes   []routeEntry
	proxies  map[string]*Proxy
	notFound http.Handler
}

type routeEntry struct {
	path       string
	methods    map[string]bool
	route      *config.Route
	proxy      *Proxy
}

// NewRouter creates a new router from configuration.
func NewRouter(cfg *config.Config) *Router {
	r := &Router{
		proxies:  make(map[string]*Proxy),
		notFound: http.HandlerFunc(notFoundHandler),
	}

	// Create proxies for each backend
	for _, backend := range cfg.Backends {
		r.proxies[backend.Name] = NewProxy(&backend)
	}

	// Build route entries sorted by path length (longest first for prefix matching)
	for i := range cfg.Routes {
		route := &cfg.Routes[i]
		methods := make(map[string]bool)
		for _, m := range route.Methods {
			methods[strings.ToUpper(m)] = true
		}

		r.routes = append(r.routes, routeEntry{
			path:    route.Path,
			methods: methods,
			route:   route,
			proxy:   r.proxies[route.Backend],
		})
	}

	// Sort routes by path length descending (longest prefix first)
	sort.Slice(r.routes, func(i, j int) bool {
		return len(r.routes[i].path) > len(r.routes[j].path)
	})

	return r
}

// Match finds the matching route for a request.
func (r *Router) Match(req *http.Request) (*config.Route, *Proxy) {
	path := req.URL.Path
	method := req.Method

	for _, entry := range r.routes {
		// Prefix match
		if strings.HasPrefix(path, entry.path) {
			// Check method
			if entry.methods[method] {
				return entry.route, entry.proxy
			}
		}
	}

	return nil, nil
}

// ServeHTTP implements http.Handler.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	route, proxy := r.Match(req)
	if route == nil {
		// Check if path matches but method doesn't
		if r.pathExists(req.URL.Path) {
			methodNotAllowedHandler(w, req)
			return
		}
		r.notFound.ServeHTTP(w, req)
		return
	}

	// Store route in context for middleware
	ctx := WithRoute(req.Context(), route)
	req = req.WithContext(ctx)

	proxy.ServeHTTP(w, req)
}

func (r *Router) pathExists(path string) bool {
	for _, entry := range r.routes {
		if strings.HasPrefix(path, entry.path) {
			return true
		}
	}
	return false
}

func notFoundHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	w.Write([]byte(`{"error":"not found"}`))
}

func methodNotAllowedHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusMethodNotAllowed)
	w.Write([]byte(`{"error":"method not allowed"}`))
}
