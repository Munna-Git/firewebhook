# ADR-0008: Metrics are served on an internal port, not the public API

Status: Accepted

## Context

Prometheus metrics reveal traffic volumes, error rates, route names and runtime details.
Serving `/metrics` on the public API port would expose them to anyone unless every deployment
remembered to block the path at a proxy.

## Decision

Each process serves `/metrics` and `/healthz` on its own listener: the API on
`API_METRICS_ADDR` (default `:9101`), the worker on `WORKER_METRICS_ADDR` (default `:9102`).
The public API port serves no metrics. The listener is bound at startup, so a port conflict
stops the process with a clear error. An empty value turns it off.

Metric labels use route patterns (`/v1/endpoints/:endpoint_id`), never raw paths, so
resource IDs cannot leak into metrics or multiply the number of time series
(`TestAPIMetricsUseRoutePatterns`).

## Consequences

- Safe by default: exposing metrics takes a deliberate choice to publish the port.
- Prometheus needs network access to these ports, which is easy inside a private network or
  docker compose.
- The worker, which serves no HTTP API, gets a health endpoint for orchestration for free.
