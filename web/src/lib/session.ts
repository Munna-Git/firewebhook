// Server-only helpers for the dashboard session.
//
// The Go API's session token never reaches browser JavaScript: it lives in an
// httpOnly cookie set by our own route handlers, and the proxy under /api/fw
// attaches it to API calls server-side. That makes the token unreachable by
// XSS, and SameSite=Strict plus an Origin check stops cross-site requests.
import "server-only";
import { cookies } from "next/headers";
import type { NextRequest, NextResponse } from "next/server";

export const SESSION_COOKIE = "fw_session";

/** Base URL of the Go API, reachable from the Next.js server (never the browser). */
export const API_URL = (process.env.API_URL ?? "http://localhost:8080").replace(/\/+$/, "");

/** The session token for the current request, if any. */
export async function getSessionToken(): Promise<string | undefined> {
  const store = await cookies();
  return store.get(SESSION_COOKIE)?.value || undefined;
}

/** True when the browser reached us over HTTPS (directly or via a TLS-terminating proxy). */
function isHttps(req: NextRequest): boolean {
  if (process.env.COOKIE_SECURE === "true") return true;
  const forwarded = req.headers.get("x-forwarded-proto")?.split(",")[0]?.trim();
  return (forwarded ?? req.nextUrl.protocol.replace(":", "")) === "https";
}

export function setSessionCookie(res: NextResponse, req: NextRequest, token: string, expiresAt: string) {
  const maxAge = Math.max(0, Math.floor((Date.parse(expiresAt) - Date.now()) / 1000));
  res.cookies.set(SESSION_COOKIE, token, {
    httpOnly: true,
    sameSite: "strict",
    secure: isHttps(req),
    path: "/",
    maxAge,
  });
}

export function clearSessionCookie(res: NextResponse) {
  res.cookies.set(SESSION_COOKIE, "", { httpOnly: true, sameSite: "strict", path: "/", maxAge: 0 });
}

/**
 * Rejects state-changing requests that did not come from our own pages.
 * Browsers always send Origin on POST, PATCH and DELETE, so a missing or
 * foreign Origin means a cross-site request (or a non-browser client, which
 * should call the Go API directly with an API key instead).
 */
export function isSameOrigin(req: NextRequest): boolean {
  const origin = req.headers.get("origin");
  if (!origin) return false;
  const host = req.headers.get("x-forwarded-host")?.split(",")[0]?.trim() ?? req.headers.get("host");
  try {
    return new URL(origin).host === host;
  } catch {
    return false;
  }
}

/** A JSON error in the same shape the Go API uses, for errors raised here. */
export function jsonError(status: number, code: string, message: string): Response {
  return Response.json({ error: { code, message, request_id: "" } }, { status });
}

/**
 * Headers that pass the browser's IP to the API, so its per-IP login rate
 * limit sees individual users rather than this server.
 *
 * Off unless FORWARD_CLIENT_IP=true. Next.js keeps an X-Forwarded-For header
 * sent by the client instead of replacing it, so when this server faces the
 * internet directly the header is attacker-controlled: forwarding it would let
 * anyone dodge the login rate limit with fake IPs. Turn it on only behind a
 * reverse proxy that overwrites X-Forwarded-For (Caddy, nginx, a cloud load
 * balancer), and list this server in the API's TRUSTED_PROXIES.
 */
export function forwardingHeaders(req: NextRequest): Record<string, string> {
  if (process.env.FORWARD_CLIENT_IP !== "true") return {};
  const xff = req.headers.get("x-forwarded-for");
  return xff ? { "X-Forwarded-For": xff } : {};
}
