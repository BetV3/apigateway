.PHONY: up down run test lint build clean echo

# Start infrastructure services
up:
	docker compose -f deploy/docker-compose.yaml up -d

# Stop infrastructure services
down:
	docker compose -f deploy/docker-compose.yaml down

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
