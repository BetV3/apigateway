.PHONY: up down run test lint build clean echo stack smoke

COMPOSE = docker compose -f deploy/docker-compose.yaml

# Start infrastructure services (Redis, Postgres, Prometheus, Jaeger)
up:
	$(COMPOSE) up -d

# Stop everything started by `make up` or `make stack`
down:
	$(COMPOSE) --profile app down

# Infrastructure + echo backend + gateway, all in docker (gateway on :8080)
stack:
	$(COMPOSE) --profile app up -d --build

# Black-box smoke test of the gateway in docker (own project and ports, cleans up after itself)
smoke:
	bash scripts/smoke.sh

# Run the gateway locally
run:
	go run ./cmd/gateway

# Run echo server for testing
echo:
	go run ./cmd/echoserver

# Build all binaries
build:
	go build -o bin/gateway ./cmd/gateway
	go build -o bin/echoserver ./cmd/echoserver

# Run tests
test:
	go test -v -race ./...

# Run linter
lint:
	golangci-lint run ./...

# Clean build artifacts
clean:
	rm -rf bin/
