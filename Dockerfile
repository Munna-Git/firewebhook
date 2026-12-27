# Gin 1.13 needs Go 1.26 or newer. GOTOOLCHAIN=auto lets the build download a
# newer toolchain if your go.mod asks for one (it is "local" in this image).
ARG GO_VERSION=1.26

FROM golang:${GO_VERSION}-alpine AS build
ENV GOTOOLCHAIN=auto
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/testreceiver ./cmd/testreceiver

# distroless/static ships CA certificates, which the worker needs to call
# customers' HTTPS endpoints, and runs as a non-root user.
FROM gcr.io/distroless/static-debian12:nonroot AS api
COPY --from=build /out/api /api
# 8080: public API. 9101: Prometheus metrics (keep it internal).
EXPOSE 8080 9101
ENTRYPOINT ["/api"]

FROM gcr.io/distroless/static-debian12:nonroot AS worker
COPY --from=build /out/worker /worker
# 9102: Prometheus metrics (keep it internal).
EXPOSE 9102
ENTRYPOINT ["/worker"]

FROM gcr.io/distroless/static-debian12:nonroot AS testreceiver
COPY --from=build /out/testreceiver /testreceiver
EXPOSE 9000
ENTRYPOINT ["/testreceiver"]

# Database migrations, baked into an image so a server needs nothing but
# Docker to apply them: docker compose run --rm migrate
FROM migrate/migrate:v4.18.1 AS migrate
COPY migrations /migrations
ENTRYPOINT ["migrate", "-path=/migrations"]
CMD ["up"]
