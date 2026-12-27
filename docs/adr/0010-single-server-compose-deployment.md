# ADR-0010: Deploy to one server with Docker Compose and Caddy

Status: Accepted

## Context

FireWebhook needs one live, public deployment with HTTPS, automatic deploys, backups and a
way to roll back. It runs six small processes (Caddy, API, worker, dashboard, PostgreSQL and a
backup job). Traffic is a demo plus load tests, not millions of requests.

Options considered: Kubernetes (EKS, or k3s on a VM), AWS ECS/Fargate with RDS, a platform as
a service (Fly.io, Render, Railway), and a single VM running Docker Compose.

## Decision

One Ubuntu VM running the same container images CI builds, wired together by
`deploy/compose.prod.yml`:

- **Caddy** terminates TLS with automatic Let's Encrypt certificates, routes `/v1/*` to the API
  and the rest to the dashboard, sets HSTS, and replaces any client-supplied `X-Forwarded-For`,
  which is what makes client IPs trustworthy downstream. During restarts it holds requests
  (`lb_try_duration`) instead of returning 502.
- **Images are built in GitHub Actions** and pushed to GHCR, tagged with the commit SHA. The
  server only pulls, so it can be small.
- **Deploys** run `deploy.sh <sha>` over SSH: pull, migrate (a dedicated migrate image), then
  `docker compose up --wait`, which waits for each service's health check.
- **Rollback** means redeploying an earlier SHA.
- **Backups**: a container runs a daily `pg_dump`. Restores were tested in development.
- Only ports 22, 80 and 443 are open; everything else is on a private Docker network whose
  subnet is the API's only trusted proxy range.

## Consequences

- Cheap (one small instance), quick to understand, and identical in shape to local development
  (`docker-compose.yml`). The whole production setup is about 200 lines anyone can read.
- **Single point of failure**: if the VM dies, the service is down until it is rebuilt from
  `.env.prod` and a backup. Acceptable for a portfolio deployment, not for a paid service.
- **Deploys are not zero-downtime**: containers are recreated in place. Caddy's retry window
  turns the few-second gap into a short delay rather than errors, but a slow start would still
  fail requests.
- PostgreSQL runs in a container with its data on the VM's disk. Off-server copies of backups
  are the operator's job (`docs/deployment.md`).
- Scaling is vertical: a bigger VM. Workers can be scaled on the same host with
  `docker compose up --scale worker=3`.

## When to change this

Move PostgreSQL to a managed service (RDS) first, which brings point-in-time recovery and
failover. Then run the stateless API, worker and dashboard containers on ECS/Fargate or
Kubernetes behind a load balancer. The images, health checks and configuration-by-environment
already fit that model; only the orchestration changes.

## Alternatives considered

- **Kubernetes**: the industry standard at scale, but a cluster's operational cost and
  complexity dwarf this system. It would also hide the fundamentals this project is meant to
  show.
- **ECS/Fargate + RDS**: the natural next step (see above), but several times the cost and
  setup for one demo deployment.
- **PaaS**: the least work, but it hides TLS, networking, backups and deploy mechanics, which
  are exactly the skills this deployment is meant to demonstrate.
