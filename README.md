# API Gateway

A high-performance Go API gateway that sits in front of multiple backend services, providing centralized control for authentication, rate limiting, routing, and observability.

## Table of Contents

- [Overview](#overview)
- [Architecture](#architecture)
- [Request Flow](#request-flow)
- [Project Structure](#project-structure)
- [Configuration](#configuration)
- [Components](#components)
- [Getting Started](#getting-started)
- [API Reference](#api-reference)
- [Examples](#examples)

---

## Overview

This API gateway acts as the single entry point for all client requests. It handles:

- **Routing**: Directs requests to appropriate backend services based on path prefixes
- **Load Balancing**: Distributes traffic across multiple backend instances (round-robin)
- **Authentication**: Validates JWT tokens and enforces role-based access control
- **Rate Limiting**: Protects backends from overload (in-memory + Redis)
- **Observability**: Structured logging and Prometheus metrics

---

## Architecture

```
                                    ┌─────────────────────────────────────────────────────────┐
                                    │                     API Gateway                          │
                                    │                                                          │
    ┌──────────┐                    │  ┌─────────────────────────────────────────────────┐    │
    │          │  HTTP Request      │  │              Middleware Chain                    │    │
    │  Client  │ ──────────────────►│  │                                                  │    │
    │          │                    │  │  1. Request ID  ─►  Generates unique trace ID    │    │
    └──────────┘                    │  │       │                                          │    │
                                    │  │       ▼                                          │    │
                                    │  │  2. Logging     ─►  Records request details      │    │
                                    │  │       │                                          │    │
                                    │  │       ▼                                          │    │
                                    │  │  3. Metrics     ─►  Prometheus counters/histos   │    │
                                    │  │       │                                          │    │
                                    │  │       ▼                                          │    │
                                    │  │  4. Auth        ─►  JWT validation + RBAC        │    │
                                    │  │       │                                          │    │
                                    │  │       ▼                                          │    │
                                    │  │  5. Rate Limit  ─►  Token bucket / sliding window│    │
                                    │  │       │                                          │    │
                                    │  └───────┼──────────────────────────────────────────┘    │
                                    │          ▼                                               │
                                    │  ┌─────────────┐      ┌─────────────┐                   │
                                    │  │   Router    │─────►│    Proxy    │                   │
                                    │  │ (path match)│      │(reverse proxy)                  │
                                    │  └─────────────┘      └──────┬──────┘                   │
                                    │                              │                          │
                                    └──────────────────────────────┼──────────────────────────┘
                                                                   │
                                           ┌───────────────────────┼───────────────────────┐
                                           │                       │                       │
                                           ▼                       ▼                       ▼
                                    ┌─────────────┐         ┌─────────────┐         ┌─────────────┐
                                    │  Backend A  │         │  Backend B  │         │  Backend C  │
                                    │  (echo:9000)│         │ (api:9001)  │         │ (api:9002)  │
                                    └─────────────┘         └─────────────┘         └─────────────┘
```

**Supporting Services:**

```
┌─────────────┐     ┌─────────────┐     ┌─────────────┐
│    Redis    │     │ Prometheus  │     │   Jaeger    │
│  (rate limit│     │  (metrics)  │     │  (tracing)  │
│   storage)  │     │             │     │             │
└─────────────┘     └─────────────┘     └─────────────┘
```

---

## Request Flow

Here's exactly what happens when a request hits the gateway:

### Step-by-Step Flow

```
1. CLIENT REQUEST
   └─► GET /api/v1/users/123
       Headers: Authorization: Bearer <jwt>

2. REQUEST ID MIDDLEWARE (internal/middleware/requestid.go)
   └─► Generates: X-Request-ID: a1b2c3d4e5f6...
   └─► Stores ID in request context for logging

3. LOGGING MIDDLEWARE (internal/middleware/logging.go)
   └─► Starts timer
   └─► Wraps ResponseWriter to capture status code
   └─► On completion: logs {request_id, method, path, status, duration}

4. METRICS MIDDLEWARE (internal/middleware/metrics.go)
   └─► Increments: inflight_requests gauge
   └─► On completion:
       └─► Increments: http_requests_total{route="/api/v1/users", method="GET", status="200"}
       └─► Observes: http_request_duration_seconds

5. ROUTER (internal/proxy/router.go)
   └─► Matches path "/api/v1/users" to route config
   └─► Checks if method "GET" is allowed
   └─► Stores matched route in context
   └─► If no match: returns 404/405

6. AUTH MIDDLEWARE (internal/middleware/auth.go)
   └─► Reads route config from context
   └─► If auth.mode == "required":
       └─► Extracts Bearer token
       └─► Validates JWT signature via JWKS
       └─► Checks expiration, issuer, audience
       └─► Verifies required roles
       └─► Sets identity headers: X-User-Id, X-User-Email, X-User-Role
   └─► If invalid: returns 401/403

7. RATE LIMIT MIDDLEWARE (internal/ratelimit/middleware.go)
   └─► Reads route config from context
   └─► Derives rate limit key:
       └─► key=ip:    uses client IP (X-Forwarded-For)
       └─► key=user:  uses JWT subject (X-User-Id)
       └─► key=apikey: uses X-API-Key header
   └─► Full key: "ratelimit:/api/v1/users:<derived_key>"
   └─► Checks Redis limiter (falls back to memory if Redis down)
   └─► If over limit: returns 429 with Retry-After header

8. PROXY (internal/proxy/proxy.go)
   └─► Selects backend upstream via round-robin
   └─► Director function:
       └─► Rewrites URL to backend: http://localhost:9001/api/v1/users/123
       └─► Optionally strips path prefix (if stripPath: true)
       └─► Adds: X-Forwarded-For, X-Forwarded-Host
   └─► Forwards request to backend

9. BACKEND SERVICE
   └─► Processes request
   └─► Returns response

10. RESPONSE
    └─► Flows back through middleware (metrics recorded, logged)
    └─► Client receives response with X-Request-ID header
```

---

## Project Structure

```
apigateway/
├── cmd/
│   ├── gateway/
│   │   └── main.go              # Main entry point - wires everything together
│   └── echoserver/
│       └── main.go              # Test backend server for development
│
├── internal/
│   ├── config/
│   │   └── config.go            # YAML parsing and validation
│   │
│   ├── proxy/
│   │   ├── router.go            # Path matching and route selection
│   │   └── proxy.go             # Reverse proxy with load balancing
│   │
│   ├── middleware/
│   │   ├── requestid.go         # Generates unique request IDs
│   │   ├── logging.go           # Structured JSON logging
│   │   ├── metrics.go           # Prometheus metrics collection
│   │   └── auth.go              # JWT validation and RBAC
│   │
│   ├── auth/
│   │   └── jwt.go               # JWT parsing, JWKS fetching, claims
│   │
│   ├── ratelimit/
│   │   ├── limiter.go           # Limiter interface
│   │   ├── memory.go            # In-memory token bucket implementation
│   │   ├── redis.go             # Redis sliding window implementation
│   │   └── middleware.go        # Rate limit middleware
│   │
│   └── health/
│       └── health.go            # Liveness and readiness probes
│
├── configs/
│   └── routes.yaml              # Gateway configuration
│
├── deploy/
│   ├── docker-compose.yaml      # Redis, Postgres, Prometheus, Jaeger
│   └── prometheus.yml           # Prometheus scrape configuration
│
├── Makefile                     # Build, run, and deployment commands
├── go.mod
└── go.sum
```

---

## Configuration

The gateway is configured via `configs/routes.yaml`. Here's the full schema:

### Server Settings

```yaml
server:
  port: 8080              # HTTP port to listen on
  readTimeout: 10s        # Max time to read request headers
  writeTimeout: 10s       # Max time to write response
  idleTimeout: 60s        # Max time for keep-alive connections
  shutdownTimeout: 30s    # Graceful shutdown timeout
```

### Authentication Settings

```yaml
auth:
  jwksUrl: "https://your-auth-provider/.well-known/jwks.json"  # Public keys endpoint
  issuer: "https://your-auth-provider/"                        # Expected token issuer
  audience: "your-api"                                         # Expected audience claim
  cacheExpiration: 5m                                          # How long to cache JWKS
```

### Redis Settings (for distributed rate limiting)

```yaml
redis:
  addr: "localhost:6379"  # Redis address
  password: ""            # Redis password (if any)
  db: 0                   # Redis database number
```

### Backend Services

```yaml
backends:
  - name: echo                        # Unique backend identifier
    upstreams:                        # List of backend instances
      - "http://localhost:9000"
      - "http://localhost:9000"       # Add more for load balancing
    healthCheck: /health              # Health endpoint (for future use)
```

### Routes

```yaml
routes:
  - path: /api/v1/users               # Path prefix to match
    methods: [GET, POST, PUT, DELETE] # Allowed HTTP methods
    backend: api                      # Backend service name
    stripPath: false                  # Remove path prefix before proxying?
    timeout: 30s                      # Request timeout (optional)

    auth:
      mode: required                  # none | optional | required
      requiredRoles: [admin, user]    # Roles needed (optional)

    rateLimit:
      requests: 60                    # Max requests per window
      window: 1m                      # Time window
      burst: 10                       # Max burst (token bucket capacity)
      key: user                       # ip | user | apikey
```

### Auth Modes Explained

| Mode | Behavior |
|------|----------|
| `none` | No authentication required |
| `optional` | Token validated if present, but not required |
| `required` | Valid token required; returns 401/403 otherwise |

### Rate Limit Key Types

| Key | How it's derived |
|-----|------------------|
| `ip` | Client IP from X-Forwarded-For or X-Real-IP |
| `user` | JWT subject claim (falls back to IP if no token) |
| `apikey` | X-API-Key header value (falls back to IP) |

---

## Components

### Router (`internal/proxy/router.go`)

**Purpose:** Matches incoming requests to configured routes.

**How it works:**
1. Routes are sorted by path length (longest first) for correct precedence
2. Uses prefix matching: `/api/v1/users` matches `/api/v1/users/123`
3. Checks if HTTP method is allowed for the route
4. Returns 404 for unknown paths, 405 for wrong methods

```go
// Route selection priority example:
// Request: GET /api/v1/users/123
//
// Routes (sorted by length):
// 1. /api/v1/users/admin  (19 chars) - No match
// 2. /api/v1/users        (13 chars) - MATCH!
// 3. /api/v1              (7 chars)  - Would match, but lower priority
```

### Proxy (`internal/proxy/proxy.go`)

**Purpose:** Forwards requests to backend services.

**How it works:**
1. Selects upstream using round-robin load balancing
2. Rewrites request URL to target backend
3. Adds forwarded headers (X-Forwarded-For, X-Forwarded-Host)
4. Optionally strips path prefix (if `stripPath: true`)

```
stripPath: false
  /api/v1/users/123 → http://backend:9000/api/v1/users/123

stripPath: true
  /api/v1/users/123 → http://backend:9000/users/123
  (removes /api/v1 prefix)
```

### JWT Validator (`internal/auth/jwt.go`)

**Purpose:** Validates JWT tokens for authentication.

**How it works:**
1. Fetches public keys from JWKS endpoint
2. Caches keys in memory (configurable TTL)
3. Validates token signature, expiration, issuer, audience
4. Extracts claims: subject, email, roles

**Claims structure:**
```json
{
  "sub": "user-123",
  "iss": "https://auth-provider/",
  "aud": "your-api",
  "exp": 1699999999,
  "email": "user@example.com",
  "roles": ["admin", "user"]
}
```

### Rate Limiter

**Memory Limiter (`internal/ratelimit/memory.go`)**

Uses the **token bucket algorithm**:
- Bucket starts full with `burst` tokens
- Each request consumes 1 token
- Tokens refill at rate of `requests/window`
- Request denied if no tokens available

```
Example: requests=60, window=1m, burst=10

Bucket capacity: 10 tokens
Refill rate: 1 token per second

Burst of 10 requests: all allowed (bucket now empty)
Next request: denied until 1 second passes
After 5 seconds: 5 tokens available
```

**Redis Limiter (`internal/ratelimit/redis.go`)**

Uses **sliding window log algorithm**:
- Stores timestamps of each request in a sorted set
- Removes timestamps outside the window
- Counts remaining entries to check limit

**Fallback behavior:**
1. Try Redis limiter first
2. If Redis fails, fall back to memory limiter
3. If both fail, allow request (fail open)

### Middleware Chain

The middleware executes in this order:

```
Request  →  RequestID  →  Logging  →  Metrics  →  Auth  →  RateLimit  →  Router  →  Proxy
Response ←  RequestID  ←  Logging  ←  Metrics  ←  Auth  ←  RateLimit  ←  Router  ←  Proxy
```

Each middleware wraps the next, creating a nested call stack.

---

## Getting Started

### Prerequisites

- Go 1.21+
- Docker and Docker Compose
- Make

### Quick Start

```bash
# 1. Start infrastructure (Redis, Prometheus)
make up

# 2. Start the echo test server (in a separate terminal)
make echo

# 3. Start the gateway (in another terminal)
make run

# 4. Test it!
curl http://localhost:8080/healthz
curl http://localhost:8080/echo
```

Or run everything in Docker, no local Go needed:

```bash
make stack    # redis + echo + gateway, gateway on :8080
make smoke    # 13 black-box checks, cleans up after itself
```

### Available Make Commands

| Command | Description |
|---------|-------------|
| `make up` | Start Docker infrastructure (Redis, Prometheus, etc.) |
| `make down` | Stop Docker infrastructure (and the app services, if running) |
| `make stack` | Run redis, echo and the gateway all in Docker (gateway on :8080) |
| `make smoke` | Black-box smoke test of the gateway in Docker; prints PASS/FAIL per check |
| `make run` | Run the gateway locally |
| `make echo` | Run the echo test server |
| `make build` | Build gateway and echo server binaries |
| `make test` | Run tests with race detection |
| `make lint` | Run golangci-lint |
| `make clean` | Remove build artifacts |

---

## API Reference

### Health Endpoints

**Liveness Probe**
```
GET /healthz
Response: 200 OK
```

**Readiness Probe**
```
GET /readyz
Response: 200 OK (ready) or 503 Service Unavailable (not ready)
```

### Metrics Endpoint

```
GET /metrics
Response: Prometheus metrics in text format
```

**Available Metrics:**

| Metric | Type | Description |
|--------|------|-------------|
| `http_requests_total` | Counter | Total requests by route, method, status |
| `http_request_duration_seconds` | Histogram | Request latency by route, method |
| `inflight_requests` | Gauge | Current in-flight requests |
| `rate_limited_total` | Counter | Rate-limited requests by route, key type |

### Error Responses

All error responses are JSON:

```json
{"error": "error message here"}
```

| Status | Meaning |
|--------|---------|
| 401 | Missing or invalid JWT token |
| 403 | Valid token but insufficient permissions |
| 404 | No route matches the path |
| 405 | Route exists but method not allowed |
| 429 | Rate limit exceeded |
| 502 | Backend service unavailable |

### Rate Limit Headers

When rate limiting is active, responses include:

```
X-RateLimit-Limit: 60       # Max requests per window
X-RateLimit-Remaining: 45   # Requests remaining
Retry-After: 30             # Seconds until limit resets (on 429)
```

---

## Examples

### Basic Request

```bash
# Hit the echo endpoint
curl http://localhost:8080/echo

# Response:
{
  "method": "GET",
  "path": "/echo",
  "timestamp": "2024-01-15T10:30:00Z"
}
```

### Request with Authentication

```bash
# Get a token from your auth provider first
TOKEN="eyJhbGciOiJSUzI1NiIs..."

# Make authenticated request
curl -H "Authorization: Bearer $TOKEN" \
     http://localhost:8080/api/v1/users
```

### Triggering Rate Limits

```bash
# Rapid requests to trigger rate limit
for i in {1..25}; do
  curl -s -o /dev/null -w "%{http_code}\n" http://localhost:8080/echo
done

# Output (assuming burst=20):
# 200 (x20)
# 429 (x5)
```

### Check Prometheus Metrics

```bash
# View all gateway metrics
curl http://localhost:8080/metrics

# Or query Prometheus directly
curl "http://localhost:9090/api/v1/query?query=http_requests_total"
```

### Using the Echo Server for Testing

The echo server is useful for development:

```bash
# Start echo server
make echo

# It runs on port 9000 and echoes request details
curl http://localhost:9000/anything

# Response shows exactly what the gateway sent:
{
  "method": "GET",
  "path": "/anything",
  "headers": {
    "X-Forwarded-For": "127.0.0.1",
    "X-Forwarded-Host": "localhost:8080"
  }
}
```

---

## Troubleshooting

### Gateway won't start

1. Check if port 8080 is available: `lsof -i :8080`
2. Verify `configs/routes.yaml` is valid YAML
3. Check backend URLs are reachable

### 502 Bad Gateway errors

1. Backend service is down or unreachable
2. Check backend health: `curl http://localhost:9000/health`
3. Verify upstream URLs in config

### Rate limiting not working

1. Check if Redis is running: `docker ps | grep redis`
2. Verify Redis connectivity: `redis-cli ping`
3. Memory limiter should work even without Redis

### Authentication failures

1. Verify JWKS URL is accessible
2. Check token expiration
3. Ensure issuer/audience match config

---

## Technology Stack

| Component | Technology |
|-----------|------------|
| Language | Go 1.23 |
| HTTP | net/http, httputil.ReverseProxy |
| JWT | github.com/golang-jwt/jwt/v5 |
| Metrics | github.com/prometheus/client_golang |
| Rate Limiting | github.com/redis/go-redis/v9 |
| Config | gopkg.in/yaml.v3 |
| Logging | log/slog (standard library) |
