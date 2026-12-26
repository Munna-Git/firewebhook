# ADR-0007: SSRF is checked at registration and again at connect time

Status: Accepted

## Context

FireWebhook makes HTTP requests to URLs its users choose, which is the textbook setup for
server-side request forgery. An attacker could register `http://169.254.169.254/` (cloud
metadata), `http://localhost:5432/`, or a private service, and use our servers to reach them.

Checking the URL only when it is registered is not enough:

- **DNS rebinding**: a hostname resolves to a public IP during validation and to `127.0.0.1`
  when the worker connects.
- **Redirects**: a public URL answers `302 Location: http://10.0.0.5/`.
- **Proxies**: with `HTTP_PROXY` set, a dial-time check would judge the proxy's address instead
  of the destination's.

## Decision

1. **At registration** (`security.URLValidator`): https only (except in development mode), no
   credentials in the URL, no single-label hosts, and every resolved address must be public.
   If any address is blocked, the URL is refused.
2. **At connect time** (`sender`): the `net.Dialer` `Control` hook receives the exact IP being
   connected to and refuses loopback, private, link-local (including 169.254.169.254), CGNAT,
   multicast, reserved and documentation ranges. IPv4-mapped IPv6 addresses are judged by the
   IPv4 address inside them, and the NAT64 and 6to4 ranges (which can embed any IPv4 address)
   are blocked outright.
3. Redirects are never followed. Proxy environment variables are ignored.
4. `ALLOW_LOCAL_DESTINATIONS=true` turns both checks off for local development. The application
   refuses to start with it when `APP_ENV=prod`.

## Consequences

- Rebinding, redirects and proxies cannot get around the check. Tests prove a hostname resolving
  to loopback is blocked even though the URL looks harmless
  (`TestSendBlocksPrivateAddressesAtConnectTime`, `TestWorkerBlocksPrivateAddressesAtConnectTime`).
- A blocked attempt is recorded like any failure, so the user can see why.
- Legitimate receivers on private networks cannot be targeted. That is intended for a
  multi-tenant service.
