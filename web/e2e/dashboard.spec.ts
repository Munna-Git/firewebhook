import { expect, test, type Page } from "@playwright/test";

// The Go API, worker and chaos receiver are started by scripts/e2e.sh.
const API = process.env.E2E_API_URL ?? "http://localhost:18080";
const RECEIVER = process.env.E2E_RECEIVER_URL ?? "http://localhost:19000";
const PASSWORD = "a-long-enough-password";

function uniqueEmail(tag: string) {
  return `${tag}-${Date.now()}-${Math.floor(Math.random() * 1e6)}@example.com`;
}

async function signUpWithProject(page: Page, tag: string): Promise<string> {
  await page.goto("/signup");
  await page.getByLabel("Email").fill(uniqueEmail(tag));
  await page.getByLabel("Password").fill(PASSWORD);
  await page.getByRole("button", { name: "Create account" }).click();
  await expect(page).toHaveURL(/\/projects$/);

  await page.getByLabel("New project").fill(`Project ${tag}`);
  await page.getByRole("button", { name: "Create project" }).click();
  await expect(page).toHaveURL(/\/p\/prj_[^/]+\/endpoints$/);
  return page.url().split("/p/")[1]!.split("/")[0]!;
}

async function addEndpoint(page: Page, url: string, eventTypes: string, description = "") {
  await page.getByRole("link", { name: "Endpoints", exact: true }).click();
  await page.getByRole("button", { name: "Add endpoint" }).click();
  await page.getByLabel("URL").fill(url);
  await page.getByLabel("Event types").fill(eventTypes);
  if (description) await page.getByLabel("Description").fill(description);
  await page.getByRole("button", { name: "Add endpoint" }).last().click();
  await expect(page.getByText("Endpoint added")).toBeVisible();
  return (await page.getByText(/^whsec_/).textContent())!.trim();
}

async function createApiKey(page: Page): Promise<string> {
  await page.getByRole("link", { name: "API keys" }).click();
  await page.getByLabel("New key").fill("e2e backend");
  await page.getByRole("button", { name: "Create key" }).click();
  await expect(page.getByText(/Key created/)).toBeVisible();
  return (await page.getByText(/^fwk_/).first().textContent())!.trim();
}

/** What the customer's backend does: send an event straight to the API with its key. */
async function sendEvent(key: string, idempotencyKey: string, eventType: string, payload: object) {
  const res = await fetch(`${API}/v1/events`, {
    method: "POST",
    headers: { Authorization: `Bearer ${key}`, "Idempotency-Key": idempotencyKey, "Content-Type": "application/json" },
    body: JSON.stringify({ event_type: eventType, payload }),
  });
  expect(res.status).toBe(202);
}

async function openOnlyDelivery(page: Page) {
  await page.getByRole("link", { name: "Deliveries", exact: true }).click();
  const link = page.getByRole("link", { name: /^Delivery dlv_/ });
  await expect(link).toHaveCount(1);
  await link.click();
  await expect(page).toHaveURL(/\/deliveries\/dlv_/);
}

test("a failing endpoint is retried until the delivery succeeds", async ({ page }) => {
  await signUpWithProject(page, "retry");
  await addEndpoint(page, `${RECEIVER}/flaky/1`, "order.completed", "Order service");
  const key = await createApiKey(page);
  await sendEvent(key, "order-1042", "order.completed", { order_id: "ord_1042" });

  await openOnlyDelivery(page);
  await expect(page.getByRole("heading", { name: "order.completed" })).toBeVisible();
  // The first attempt fails with 500; the worker waits about 5 s and tries again.
  await expect(page.getByRole("button", { name: /Attempt 1/ })).toContainText("500", { timeout: 20_000 });
  await expect(page.getByText("Delivered").first()).toBeVisible({ timeout: 30_000 });
  await expect(page.getByRole("button", { name: /Attempt 2/ })).toContainText("200");
  await expect(page.getByText(/waited \d/)).toBeVisible();
  await expect(page.locator("pre").last()).toContainText("ord_1042");

  // Selecting an attempt shows its response.
  await page.getByRole("button", { name: /Attempt 1/ }).click();
  await expect(page.getByText("flaky failure 1")).toBeVisible();
});

test("a dead delivery can be replayed after fixing the endpoint", async ({ page }) => {
  await signUpWithProject(page, "replay");
  await page.getByRole("link", { name: "Settings" }).click();
  await page.getByLabel("Attempts per delivery").fill("1");
  await page.getByRole("button", { name: "Save settings" }).click();
  await expect(page.getByText("Settings saved")).toBeVisible();

  await addEndpoint(page, `${RECEIVER}/status/500`, "invoice.paid", "Billing");
  const key = await createApiKey(page);
  await sendEvent(key, "invoice-7", "invoice.paid", { invoice: 7 });

  await openOnlyDelivery(page);
  await expect(page.getByText("Gave up").first()).toBeVisible({ timeout: 20_000 });

  // Fix the endpoint, then replay from the dead letter.
  await page.getByRole("link", { name: /^ep_/ }).click();
  await page.getByLabel("URL").fill(`${RECEIVER}/ok`);
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(page.getByText("Changes saved.")).toBeVisible();

  await openOnlyDelivery(page);
  await page.getByRole("button", { name: "Replay delivery" }).click();
  await expect(page.getByText("Delivered").first()).toBeVisible({ timeout: 20_000 });
  await expect(page.getByText("Replayed")).toBeVisible();
});

test("test events, secret rotation, key revocation and signing out", async ({ page }) => {
  const projectId = await signUpWithProject(page, "manage");
  const firstSecret = await addEndpoint(page, `${RECEIVER}/ok`, "user.created");
  await page.getByRole("link", { name: "Open endpoint" }).click();

  // Secrets: reveal, then rotate; both work during the grace period.
  await page.getByRole("button", { name: "Show secret" }).click();
  await expect(page.getByText(firstSecret)).toBeVisible();
  await page.getByRole("button", { name: "Create new secret" }).click();
  await expect(page.getByText("New secret created")).toBeVisible();
  await expect(page.getByText(/^whsec_/)).toHaveCount(2);
  await expect(page.getByText(/Old secret, stops working/)).toBeVisible();

  // A test event reaches the endpoint whatever its event filter.
  await page.getByRole("button", { name: "Send test event" }).click();
  await expect(page).toHaveURL(/\/deliveries\/dlv_/);
  await expect(page.getByRole("heading", { name: "endpoint.test" })).toBeVisible();
  await expect(page.getByText("Delivered").first()).toBeVisible({ timeout: 20_000 });

  // Keys: create, then revoke with a confirming second click.
  await createApiKey(page);
  await page.getByRole("button", { name: "Revoke", exact: true }).click();
  await page.getByRole("button", { name: "Revoke key" }).click();
  await expect(page.getByText(/^Revoked/)).toBeVisible();

  // Signing out ends the session; project pages send you to sign in.
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page).toHaveURL(/\/login$/);
  await page.goto(`/p/${projectId}/deliveries`);
  await expect(page).toHaveURL(/\/login\?next=/);
});

test("wrong passwords and cross-site requests are refused", async ({ page, request }) => {
  await page.goto("/login");
  await page.getByLabel("Email").fill(uniqueEmail("nobody"));
  await page.getByLabel("Password").fill("not-the-password");
  await page.getByRole("button", { name: "Sign in" }).click();
  // (Next.js has its own empty role="alert" route announcer, so match the text.)
  await expect(page.getByRole("alert").filter({ hasText: "Invalid email or password" })).toBeVisible();

  // A request from another site is refused before it reaches the API.
  const crossSite = await request.post("/api/fw/v1/projects", {
    headers: { Origin: "https://evil.example", "Content-Type": "application/json" },
    data: { name: "pwned" },
  });
  expect(crossSite.status()).toBe(403);

  // The proxy never hands out session tokens: login goes through /api/auth only.
  const tokenGrab = await request.post("/api/fw/v1/auth/login", { data: {} });
  expect(tokenGrab.status()).toBe(404);

  // Without a session, API calls through the proxy are 401.
  expect((await request.get("/api/fw/v1/projects")).status()).toBe(401);
});
