# ADR-0009: The dashboard keeps the session token server-side

Status: Accepted

## Context

The dashboard (Next.js, `web/`) needs to call the Go API as the signed-in user. The API
issues a bearer token at login. The usual single-page-app approach stores that token in
`localStorage` and calls the API directly from the browser. That approach has two costs:

- Any cross-site scripting bug can read the token and act as the user from anywhere.
- The browser calls the API from another origin, so the API needs a CORS configuration, which
  is easy to get subtly wrong.

## Decision

The browser never sees the session token.

- `POST /api/auth/login` and `/api/auth/signup` are Next.js route handlers. They call the API
  and store the token in a cookie that is **httpOnly** (unreadable by JavaScript),
  **SameSite=Strict** (never sent on cross-site requests) and **Secure** when the dashboard is
  served over HTTPS.
- Every API call from the browser goes to `/api/fw/v1/...` on the dashboard's own origin. That
  proxy adds `Authorization: Bearer <token>` from the cookie and forwards `X-Project-ID`.
- The proxy only forwards `/v1/...` paths, re-encodes each path segment, refuses `/v1/auth/login`
  and `/v1/auth/signup` (so it can never hand a token to JavaScript), and rejects any
  non-GET request whose `Origin` is not the dashboard's own. That last check is CSRF
  protection on top of SameSite.
- A 401 from the API clears the cookie and sends the browser to the sign-in page.
- The browser's IP is passed to the API only when `FORWARD_CLIENT_IP=true`, because Next.js keeps
  a client-supplied `X-Forwarded-For` header instead of replacing it. Enable it only behind a
  reverse proxy that overwrites the header.
- The browser-side client is generated from `docs/openapi.yaml` (`openapi-typescript` plus
  `openapi-fetch`). CI fails if the generated types no longer match the spec.

## Consequences

- An XSS bug can still act within an open page, but it cannot steal a token that works
  elsewhere or after the tab closes.
- The Go API needs no CORS settings at all.
- Every dashboard request makes one extra hop (browser to Next.js to API). That is negligible
  for a management interface.
- All dashboard users reach the API from the Next.js server's address. Unless
  `FORWARD_CLIENT_IP` is on, the API's per-IP login limit is shared by every dashboard user.
  That is safe, but under attack it could slow legitimate logins.

## Alternatives considered

- **Token in localStorage, direct API calls**: simplest, but it exposes the token to XSS and needs
  CORS.
- **Moving the session to the Go API as a cookie**: possible, but it would mix cookie
  sessions and bearer tokens in one API and make CSRF the API's problem. The proxy keeps the
  API purely token-based.
