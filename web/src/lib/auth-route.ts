// Shared implementation of POST /api/auth/login and /api/auth/signup.
import "server-only";
import { NextResponse, type NextRequest } from "next/server";
import { API_URL, forwardingHeaders, isSameOrigin, jsonError, setSessionCookie } from "./session";

type Session = { token: string; expires_at: string; user: { id: string; email: string } };

export async function authenticate(req: NextRequest, upstreamPath: "/v1/auth/login" | "/v1/auth/signup") {
  if (!isSameOrigin(req)) return jsonError(403, "forbidden", "Cross-site request refused.");

  let upstream: Response;
  try {
    upstream = await fetch(API_URL + upstreamPath, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...forwardingHeaders(req) },
      body: await req.text(),
      cache: "no-store",
    });
  } catch {
    return jsonError(502, "api_unreachable", "The FireWebhook API is not reachable. Is it running?");
  }

  const body = await upstream.text();
  if (!upstream.ok) {
    // Pass the API's own error (validation details, rate limits) straight through.
    return new Response(body, {
      status: upstream.status,
      headers: { "Content-Type": "application/json", ...(upstream.headers.get("retry-after") ? { "Retry-After": upstream.headers.get("retry-after")! } : {}) },
    });
  }

  const session = JSON.parse(body) as Session;
  const res = NextResponse.json({ user: session.user }, { status: upstream.status });
  setSessionCookie(res, req, session.token, session.expires_at);
  return res;
}
