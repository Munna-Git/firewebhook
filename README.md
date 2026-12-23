# FireWebhook

Reliable, signed, at-least-once webhook delivery. Go, PostgreSQL, Next.js.

> Work in progress. See `docs/design.md` for the design and `docs/openapi.yaml` for the API contract.

## Quickstart (development)

Requirements: Go, Docker (with Compose), make, openssl, perl.

```bash
make setup MODULE=github.com/<you>/firewebhook   # .env with generated secrets, go.mod, go mod tidy
make doctor                                       # checks your machine and repo
make db-up                                        # Postgres in Docker
make migrate-up                                   # create the tables
make run-api                                      # http://localhost:8080/readyz
make run-worker                                   # in a second terminal
make check                                        # format check, vet, all tests with -race
```

Run `make help` for every command. Re-run `make setup` whenever new files are added.

## Try it

```bash
curl -s localhost:8080/v1/auth/signup -d '{"email":"me@example.com","password":"a-long-enough-password"}'
# copy the token, then:
curl -s localhost:8080/v1/projects -H "Authorization: Bearer <token>" -d '{"name":"demo"}'
```

## Tests

- `make test`: unit tests, no database needed.
- `make test-integration` / `make test-race`: need `make db-up`. Each test creates and drops its own
  database, so they never interfere with your development data.
