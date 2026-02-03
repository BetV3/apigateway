package proxy

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bet/apigateway/internal/config"
)

// Proxy handles reverse proxying to a backend.
type Proxy struct {
	backend   *config.Backend
	upstreams []*url.URL
	next      uint64 // for round-robin
	transport http.RoundTripper
}

// NewProxy creates a new proxy for a backend.
func NewProxy(backend *config.Backend) *Proxy {
	upstreams := make([]*url.URL, 0, len(backend.Upstreams))
	for _, u := range backend.Upstreams {
		parsed, err := url.Parse(u)
		if err != nil {
			slog.Error("invalid upstream URL", "backend", backend.Name, "url", u, "error", err)
			continue
		}
		upstreams = append(upstreams, parsed)
	}

	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   10,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}

	return &Proxy{
		backend:   backend,
		upstreams: upstreams,
		transport: transport,
	}
}

// ServeHTTP implements http.Handler.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if len(p.upstreams) == 0 {
		http.Error(w, `{"error":"no upstreams available"}`, http.StatusServiceUnavailable)
		return
	}

	route := RouteFromContext(req.Context())

	// Round-robin upstream selection
	idx := atomic.AddUint64(&p.next, 1) % uint64(len(p.upstreams))
	target := p.upstreams[idx]

	// Create the reverse proxy
	proxy := &httputil.ReverseProxy{
		Director: func(r *http.Request) {
			p.director(r, target, route)
		},
		Transport:    p.transport,
		ErrorHandler: p.errorHandler,
	}

	// Apply timeout if configured
	if route != nil && route.Timeout > 0 {
		ctx, cancel := context.WithTimeout(req.Context(), route.Timeout)
		defer cancel()
		req = req.WithContext(ctx)
	}

	proxy.ServeHTTP(w, req)
}

func (p *Proxy) director(req *http.Request, target *url.URL, route *config.Route) {
	originalPath := req.URL.Path

	req.URL.Scheme = target.Scheme
	req.URL.Host = target.Host
	req.Host = target.Host

	// Handle path stripping
	if route != nil && route.StripPath {
		req.URL.Path = strings.TrimPrefix(originalPath, route.Path)
		if req.URL.Path == "" {
			req.URL.Path = "/"
		}
	}

	// Join with target path if present
	if target.Path != "" && target.Path != "/" {
		req.URL.Path = singleJoiningSlash(target.Path, req.URL.Path)
	}

	// Preserve query string
	if req.URL.RawQuery == "" && target.RawQuery != "" {
		req.URL.RawQuery = target.RawQuery
	}

	// Set X-Forwarded headers
	if clientIP := getClientIP(req); clientIP != "" {
		if prior := req.Header.Get("X-Forwarded-For"); prior != "" {
			req.Header.Set("X-Forwarded-For", prior+", "+clientIP)
		} else {
			req.Header.Set("X-Forwarded-For", clientIP)
		}
	}

	req.Header.Set("X-Forwarded-Host", req.Host)
	req.Header.Set("X-Forwarded-Proto", "http") // TODO: detect from original request
}

func (p *Proxy) errorHandler(w http.ResponseWriter, req *http.Request, err error) {
	slog.Error("proxy error",
		"backend", p.backend.Name,
		"path", req.URL.Path,
		"error", err,
	)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadGateway)
	w.Write([]byte(`{"error":"backend unavailable"}`))
}

func singleJoiningSlash(a, b string) string {
	aslash := strings.HasSuffix(a, "/")
	bslash := strings.HasPrefix(b, "/")
	switch {
	case aslash && bslash:
		return a + b[1:]
	case !aslash && !bslash:
		return a + "/" + b
	}
	return a + b
}

func getClientIP(req *http.Request) string {
	// Check X-Real-IP first
	if ip := req.Header.Get("X-Real-IP"); ip != "" {
		return ip
	}

	// Fall back to remote address
	ip, _, _ := net.SplitHostPort(req.RemoteAddr)
	return ip
}
