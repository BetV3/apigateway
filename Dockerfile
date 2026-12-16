# syntax=docker/dockerfile:1
# Two images from one file, selected with --target (compose does this):
#   echo     the test backend (cmd/echoserver)
#   gateway  the API gateway (cmd/gateway)
# Separate build stages mean the echo image still builds when cmd/gateway is broken or missing.

FROM golang:1.23-bookworm AS deps
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .

FROM deps AS build-echo
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/echoserver ./cmd/echoserver

FROM deps AS build-gateway
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/gateway ./cmd/gateway

FROM gcr.io/distroless/static-debian12:nonroot AS echo
COPY --from=build-echo /out/echoserver /usr/local/bin/echoserver
EXPOSE 9000
ENTRYPOINT ["/usr/local/bin/echoserver", "-port", "9000"]

FROM gcr.io/distroless/static-debian12:nonroot AS gateway
# The gateway reads configs/routes.yaml relative to its working directory (same as `make run`).
# Compose mounts the right file there; this copy is only a fallback.
WORKDIR /app
COPY configs/routes.yaml /app/configs/routes.yaml
COPY --from=build-gateway /out/gateway /usr/local/bin/gateway
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/gateway"]
