// Proxy from the browser to the Go API: /api/fw/v1/... -> $API_URL/v1/...
//
// It adds the session token from the httpOnly cookie, so browser code never
// handles it, and it forwards X-Project-ID for project-scoped routes.
import { NextResponse, type NextRequest } from "next/server";
import { API_URL, clearSessionCookie, forwardingHeaders, isSameOrigin, jsonError, SESSION_COOKIE } from "@/lib/session";

type Ctx = { params: Promise<{ path: string[] }> };

async function proxy(req: NextRequest, ctx: Ctx): Promise<Response> {
  const { path } = await ctx.params;

  // Only the versioned API, and never the login/signup endpoints: those go
  // through /api/auth so the token is stored as a cookie, not handed to JS.
  if (path[0] !== "v1" || (path[1] === "auth" && path[2] !== "me")) {
    return jsonError(404, "not_found", "No such endpoint.");
  }
  if (req.method !== "GET" && !isSameOrigin(req)) {
    return jsonError(403, "forbidden", "Cross-site request refused.");
  }
  const token = req.cookies.get(SESSION_COOKIE)?.value;
  if (!token) return jsonError(401, "unauthorized", "Sign in to continue.");

  // Re-encode each segment so an encoded "/" or ".." cannot change the path.
  const upstreamURL = API_URL + "/" + path.map(encodeURIComponent).join("/") + req.nextUrl.search;
  const headers: Record<string, string> = { Authorization: `Bearer ${token}`, ...forwardingHeaders(req) };
  const projectID = req.headers.get("x-project-id");
  if (projectID) headers["X-Project-ID"] = projectID;
  const hasBody = req.method !== "GET" && req.method !== "DELETE";
  if (hasBody) headers["Content-Type"] = "application/json";

  let upstream: Response;
  try {
    upstream = await fetch(upstreamURL, {
      method: req.method,
      headers,
      body: hasBody ? await req.arrayBuffer() : undefined,
      cache: "no-store",
    });
  } catch {
    return jsonError(502, "api_unreachable", "The FireWebhook API is not reachable. Is it running?");
  }

  const outHeaders = new Headers();
  for (const name of ["content-type", "retry-after", "x-request-id"]) {
    const v = upstream.headers.get(name);
    if (v) outHeaders.set(name, v);
  }
  const body = upstream.status === 204 ? null : await upstream.arrayBuffer();
  const res = new NextResponse(body, { status: upstream.status, headers: outHeaders });
  if (upstream.status === 401) clearSessionCookie(res); // expired or revoked session
  return res;
}

export const GET = proxy;
export const POST = proxy;
export const PATCH = proxy;
export const DELETE = proxy;
