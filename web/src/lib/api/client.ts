"use client";

// Typed client for the FireWebhook API, generated from docs/openapi.yaml.
// Requests go to our own /api/fw proxy, which adds the session token.
import createClient, { type Middleware } from "openapi-fetch";
import type { components, paths } from "./schema";

export type Schemas = components["schemas"];
export type Delivery = Schemas["Delivery"];
export type DeliveryDetail = Schemas["DeliveryDetail"];
export type DeliveryStatus = Schemas["DeliveryStatus"];
export type Attempt = Schemas["Attempt"];
export type Endpoint = Schemas["Endpoint"];
export type Event = Schemas["Event"];
export type Project = Schemas["Project"];
export type ApiKey = Schemas["ApiKey"];
export type ApiError = Schemas["Error"];

// An expired or revoked session sends the user back to sign in, wherever they are.
const redirectOn401: Middleware = {
  onResponse({ response }) {
    if (response.status === 401 && typeof window !== "undefined" && !window.location.pathname.startsWith("/login")) {
      const next = encodeURIComponent(window.location.pathname + window.location.search);
      // A full page load (not router.push): this runs outside React, and it
      // also drops any state that belonged to the expired session.
      // eslint-disable-next-line @next/next/no-location-assign-relative-destination -- no router outside React
      window.location.href = `/login?next=${next}`;
    }
    return response;
  },
};

/** A client for account-level routes (projects, API keys, the current user). */
export function accountApi() {
  const client = createClient<paths>({ baseUrl: "/api/fw" });
  client.use(redirectOn401);
  return client;
}

/** A client scoped to one project: sends X-Project-ID on every request. */
export function projectApi(projectId: string) {
  const client = createClient<paths>({ baseUrl: "/api/fw", headers: { "X-Project-ID": projectId } });
  client.use(redirectOn401);
  return client;
}

/** Turns any API error body into one readable sentence (plus field details). */
export function describeError(error: unknown): string {
  if (error && typeof error === "object" && "error" in error) {
    const e = (error as ApiError).error;
    const details = e.details?.map((d) => `${d.field}: ${d.message}`).join("; ");
    return details ? `${e.message} ${details}` : e.message;
  }
  if (error instanceof Error) return error.message;
  return "Something went wrong. Try again.";
}
