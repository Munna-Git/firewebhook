"use client";

import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import {
  ArrowRight,
  Check,
  CheckCircle2,
  CircleAlert,
  Gauge,
  KeyRound,
  LifeBuoy,
  Radio,
  RotateCw,
  Send,
  Sparkles,
  XOctagon,
} from "lucide-react";
import { accountApi, describeError, projectApi, type Delivery, type Endpoint } from "@/lib/api/client";
import { relativeTime, shortId } from "@/lib/format";
import { useLoad } from "@/lib/use-load";
import { DeliveryTable, isActive } from "@/components/delivery-table";
import { DeliveryChart } from "@/components/delivery-chart";
import { Button, Card, Loading, Mono, Notice, PageHeader, StatCard, TextLink } from "@/components/ui";

const SAMPLE = 100;

export default function OverviewPage() {
  const { projectId } = useParams<{ projectId: string }>();

  const load = useLoad(
    async () => {
      const api = projectApi(projectId);
      const [d, e, k] = await Promise.all([
        api.GET("/v1/deliveries", { params: { query: { limit: SAMPLE } } }),
        api.GET("/v1/endpoints", { params: { query: { limit: 100 } } }),
        accountApi().GET("/v1/projects/{project_id}/api-keys", { params: { path: { project_id: projectId }, query: { limit: 100 } } }),
      ]);
      const error = d.error ?? e.error ?? k.error;
      if (error) return { error: describeError(error) };
      return {
        data: {
          deliveries: d.data?.data ?? [],
          endpoints: e.data?.data ?? [],
          hasKey: (k.data?.data ?? []).some((key) => !key.revoked_at),
        },
      };
    },
    [projectId],
    { refreshMs: 4000, keepRefreshing: (x) => x.deliveries.some(isActive) },
  );

  const header = (
    <PageHeader
      title="Overview"
      description="How your webhooks are doing right now, and what needs a look."
    />
  );

  if (load.loading && !load.data)
    return (
      <>
        {header}
        <Loading />
      </>
    );
  if (load.error || !load.data)
    return (
      <>
        {header}
        <Notice>{load.error ?? "Could not load this project."}</Notice>
      </>
    );

  const { deliveries, endpoints, hasKey } = load.data;

  if (deliveries.length === 0) {
    return (
      <>
        {header}
        <GetStarted
          projectId={projectId}
          hasEndpoint={endpoints.length > 0}
          hasKey={hasKey}
          firstEndpoint={endpoints[0]}
          endpoints={endpoints}
        />
      </>
    );
  }

  return (
    <>
      {header}
      <Dashboard projectId={projectId} deliveries={deliveries} endpoints={endpoints} reload={load.reload} />
    </>
  );
}

// ---- dashboard ----

function Dashboard({
  projectId,
  deliveries,
  endpoints,
  reload,
}: {
  projectId: string;
  deliveries: Delivery[];
  endpoints: Endpoint[];
  reload: () => Promise<void>;
}) {
  const s = summarize(deliveries);
  const sampleNote = deliveries.length >= SAMPLE ? `Last ${SAMPLE} deliveries` : `All ${deliveries.length} deliveries`;

  return (
    <div className="flex flex-col gap-6">
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard
          label="Success rate"
          icon={Gauge}
          tone={s.rate === null ? "neutral" : s.rate >= 0.95 ? "ok" : s.rate >= 0.8 ? "wait" : "dead"}
          value={s.rate === null ? "—" : `${formatPct(s.rate)}`}
          hint={s.active > 0 ? `${s.active} still in progress · ${sampleNote.toLowerCase()}` : sampleNote}
        />
        <StatCard
          label="Delivered"
          icon={CheckCircle2}
          tone="ok"
          value={s.succeeded}
          hint={s.succeeded > 0 ? `${s.firstTry} on the first try` : "None yet"}
        />
        <StatCard
          label="Recovered by retry"
          icon={LifeBuoy}
          tone="brand"
          value={s.recovered}
          hint={
            s.recovered > 0
              ? `Failed at first, then delivered. Without retries, ${s.recovered === 1 ? "it" : "they"} would have been lost.`
              : "No delivery has needed a retry yet"
          }
        />
        <StatCard
          label="Gave up"
          icon={XOctagon}
          tone={s.dead > 0 ? "dead" : "neutral"}
          value={s.dead}
          hint={s.dead > 0 ? "Fix the endpoint, then replay these" : "Nothing lost"}
        />
      </div>

      <Card className="p-5">
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          <div>
            <h2 className="font-semibold text-ink">Deliveries over time</h2>
            <p className="mt-0.5 text-[13px] text-ink-faint">{sampleNote}, grouped by when they were created</p>
          </div>
        </div>
        <DeliveryChart deliveries={deliveries} />
      </Card>

      <div className="grid gap-6 lg:grid-cols-2">
        <NeedsAttention projectId={projectId} deliveries={deliveries} endpoints={endpoints} reload={reload} />
        <EndpointHealth projectId={projectId} deliveries={deliveries} endpoints={endpoints} />
      </div>

      <section>
        <div className="mb-3 flex items-baseline justify-between">
          <h2 className="font-semibold text-ink">Recent deliveries</h2>
          <Link href={`/p/${projectId}/deliveries`} className="inline-flex items-center gap-1 text-sm font-medium text-brand-deep hover:underline">
            View all
            <ArrowRight aria-hidden className="size-3.5" />
          </Link>
        </div>
        <DeliveryTable projectId={projectId} deliveries={deliveries.slice(0, 6)} />
      </section>
    </div>
  );
}

function summarize(ds: Delivery[]) {
  let succeeded = 0,
    dead = 0,
    active = 0,
    firstTry = 0,
    recovered = 0;
  for (const d of ds) {
    if (d.status === "succeeded") {
      succeeded++;
      if (d.attempt_count > 1) recovered++;
      else firstTry++;
    } else if (d.status === "dead") dead++;
    else active++;
  }
  const finished = succeeded + dead;
  return { succeeded, dead, active, firstTry, recovered, rate: finished ? succeeded / finished : null };
}

const formatPct = (r: number) => (r === 1 ? "100%" : r === 0 ? "0%" : `${(Math.floor(r * 1000) / 10).toFixed(1)}%`);

// ---- needs attention ----

function NeedsAttention({
  projectId,
  deliveries,
  endpoints,
  reload,
}: {
  projectId: string;
  deliveries: Delivery[];
  endpoints: Endpoint[];
  reload: () => Promise<void>;
}) {
  const dead = deliveries.filter((d) => d.status === "dead").slice(0, 5);
  const failing = endpoints.filter((e) => (e.status === "active" && e.consecutive_failures > 0) || (e.status !== "active" && e.disabled_reason));
  const [busy, setBusy] = useState<string>();
  const [error, setError] = useState<string>();

  async function replay(id: string) {
    setBusy(id);
    setError(undefined);
    const { error } = await projectApi(projectId).POST("/v1/deliveries/{delivery_id}/replay", { params: { path: { delivery_id: id } } });
    setBusy(undefined);
    if (error) return setError(describeError(error));
    await reload();
  }

  const empty = dead.length === 0 && failing.length === 0;

  return (
    <Card className="flex flex-col">
      <div className="flex items-center gap-2 border-b border-rule px-5 py-4">
        <CircleAlert aria-hidden className={`size-4 ${empty ? "text-ok" : "text-dead"}`} />
        <h2 className="font-semibold text-ink">Needs attention</h2>
        {!empty && (
          <span className="ml-auto rounded-full bg-dead-wash px-2 py-0.5 text-xs font-medium text-dead">{dead.length + failing.length}</span>
        )}
      </div>
      {error && <div className="px-5 pt-4"><Notice>{error}</Notice></div>}
      {empty ? (
        <div className="flex flex-1 flex-col items-center justify-center px-5 py-10 text-center">
          <span className="flex size-10 items-center justify-center rounded-full bg-ok-wash text-ok">
            <Check aria-hidden className="size-5" />
          </span>
          <p className="mt-3 font-medium text-ink">All clear</p>
          <p className="mt-1 text-sm text-ink-soft">No failing endpoints and no deliveries given up on.</p>
        </div>
      ) : (
        <ul className="divide-y divide-rule">
          {failing.map((e) => (
            <li key={e.id} className="flex items-center gap-3 px-5 py-3">
              <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-wait-wash text-wait">
                <Radio aria-hidden className="size-4" />
              </span>
              <span className="min-w-0 flex-1">
                <Link href={`/p/${projectId}/endpoints/${e.id}`} className="block truncate text-sm font-medium text-ink hover:text-brand-deep" title={e.url}>
                  <Mono>{e.url}</Mono>
                </Link>
                <span className="text-[13px] text-wait">
                  {e.status === "active" ? `Failing, ${e.consecutive_failures} in a row` : `Disabled: ${e.disabled_reason}`}
                </span>
              </span>
              <Link href={`/p/${projectId}/endpoints/${e.id}`} className="text-sm font-medium text-brand-deep hover:underline">
                Open
              </Link>
            </li>
          ))}
          {dead.map((d) => (
            <li key={d.id} className="flex items-center gap-3 px-5 py-3">
              <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-dead-wash text-dead">
                <XOctagon aria-hidden className="size-4" />
              </span>
              <span className="min-w-0 flex-1">
                <Link href={`/p/${projectId}/deliveries/${d.id}`} className="block text-sm font-medium text-ink hover:text-brand-deep">
                  Gave up after {d.attempt_count} {d.attempt_count === 1 ? "attempt" : "attempts"} <span className="font-normal text-ink-faint">· {relativeTime(d.created_at)}</span>
                </Link>
                <span className="block truncate text-[13px] text-dead" title={d.last_error ?? undefined}>
                  {d.last_error ?? <Mono>{shortId(d.id)}</Mono>}
                </span>
              </span>
              <Button className="h-8 px-2.5 text-[13px]" busy={busy === d.id} onClick={() => replay(d.id)} aria-label={`Replay ${d.id}`}>
                <RotateCw />
                Replay
              </Button>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

// ---- endpoint health ----

function EndpointHealth({ projectId, deliveries, endpoints }: { projectId: string; deliveries: Delivery[]; endpoints: Endpoint[] }) {
  const byEndpoint = new Map<string, { ok: number; dead: number; total: number }>();
  for (const d of deliveries) {
    const row = byEndpoint.get(d.endpoint_id) ?? { ok: 0, dead: 0, total: 0 };
    row.total++;
    if (d.status === "succeeded") row.ok++;
    if (d.status === "dead") row.dead++;
    byEndpoint.set(d.endpoint_id, row);
  }
  const rows = endpoints
    .map((e) => ({ e, s: byEndpoint.get(e.id) ?? { ok: 0, dead: 0, total: 0 } }))
    .sort((a, b) => b.s.total - a.s.total)
    .slice(0, 6);

  return (
    <Card className="flex flex-col">
      <div className="flex items-center gap-2 border-b border-rule px-5 py-4">
        <Radio aria-hidden className="size-4 text-ink-faint" />
        <h2 className="font-semibold text-ink">Endpoint health</h2>
        <Link href={`/p/${projectId}/endpoints`} className="ml-auto text-sm font-medium text-brand-deep hover:underline">
          All endpoints
        </Link>
      </div>
      {rows.length === 0 ? (
        <p className="px-5 py-8 text-center text-sm text-ink-soft">No endpoints yet.</p>
      ) : (
        <ul className="divide-y divide-rule">
          {rows.map(({ e, s }) => {
            const finished = s.ok + s.dead;
            const rate = finished ? s.ok / finished : null;
            return (
              <li key={e.id} className="px-5 py-3">
                <div className="flex items-baseline justify-between gap-3">
                  <Link href={`/p/${projectId}/endpoints/${e.id}`} className="min-w-0 truncate text-sm text-ink hover:text-brand-deep" title={e.url}>
                    <Mono>{e.url}</Mono>
                  </Link>
                  <span className="shrink-0 text-sm font-medium text-ink tabular-nums">
                    {rate === null ? <span className="font-normal text-ink-faint">No data</span> : formatPct(rate)}
                  </span>
                </div>
                <div className="mt-2 flex items-center gap-3">
                  <div
                    className="flex h-1.5 flex-1 gap-[2px] overflow-hidden rounded-full bg-subtle"
                    role="img"
                    aria-label={`${s.ok} delivered, ${s.dead} gave up, ${s.total - finished} in progress`}
                  >
                    {s.total > 0 && (
                      <>
                        <span className="h-full bg-ok" style={{ width: `${(s.ok / s.total) * 100}%` }} />
                        <span className="h-full bg-[#d6a312]" style={{ width: `${((s.total - finished) / s.total) * 100}%` }} />
                        <span className="h-full bg-dead" style={{ width: `${(s.dead / s.total) * 100}%` }} />
                      </>
                    )}
                  </div>
                  <span className="w-20 shrink-0 text-right text-[12px] text-ink-faint tabular-nums">
                    {s.total} {s.total === 1 ? "delivery" : "deliveries"}
                  </span>
                </div>
              </li>
            );
          })}
        </ul>
      )}
    </Card>
  );
}

// ---- onboarding ----

function GetStarted({
  projectId,
  hasEndpoint,
  hasKey,
  firstEndpoint,
  endpoints,
}: {
  projectId: string;
  hasEndpoint: boolean;
  hasKey: boolean;
  firstEndpoint?: Endpoint;
  endpoints: Endpoint[];
}) {
  const steps = [
    {
      done: hasEndpoint,
      icon: Radio,
      title: "Add an endpoint",
      text: "The URL that should receive your webhooks, and which event types it wants.",
      href: `/p/${projectId}/endpoints`,
      cta: "Add endpoint",
    },
    {
      done: hasKey,
      icon: KeyRound,
      title: "Create an API key",
      text: "Your application uses it to send events to FireWebhook.",
      href: `/p/${projectId}/keys`,
      cta: "Create key",
    },
    {
      done: false,
      icon: Send,
      title: "Send your first event",
      text: "Send a test event from an endpoint's page, or POST /v1/events from your app. Stats appear here as soon as it is delivered.",
      href: firstEndpoint ? `/p/${projectId}/endpoints/${firstEndpoint.id}` : `/p/${projectId}/endpoints`,
      cta: "Send a test event",
    },
  ];
  const doneCount = steps.filter((s) => s.done).length;
  const next = steps.findIndex((s) => !s.done);

  return (
    <Card className="overflow-hidden">
      <div className="relative border-b border-rule bg-nav px-6 py-6 text-nav-text">
        <div aria-hidden className="pointer-events-none absolute -top-24 -right-16 size-64 rounded-full bg-brand/30 blur-3xl" />
        <p className="relative text-[12px] font-medium tracking-[0.12em] text-brand-glow uppercase">Get started</p>
        <h2 className="relative mt-2 text-xl font-semibold text-white">Send your first webhook in three steps</h2>
        <div className="relative mt-4 flex items-center gap-3">
          <div className="h-1.5 w-48 overflow-hidden rounded-full bg-nav-raised">
            <div className="h-full rounded-full bg-brand transition-all" style={{ width: `${(doneCount / steps.length) * 100}%` }} />
          </div>
          <span className="text-[13px] text-nav-muted">
            {doneCount} of {steps.length} done
          </span>
        </div>
      </div>
      <ol className="divide-y divide-rule">
        {steps.map((s, i) => {
          const Icon = s.icon;
          const current = i === next;
          return (
            <li key={s.title} className={`flex flex-wrap items-center gap-4 px-6 py-5 ${current ? "bg-brand-wash/40" : ""}`}>
              <span
                className={`flex size-9 shrink-0 items-center justify-center rounded-full ${
                  s.done ? "bg-ok text-white" : current ? "bg-brand text-white" : "bg-subtle text-ink-faint"
                }`}
              >
                {s.done ? <Check aria-hidden className="size-4" /> : <Icon aria-hidden className="size-4" />}
              </span>
              <span className="min-w-0 flex-1">
                <span className={`block font-medium ${s.done ? "text-ink-faint line-through" : "text-ink"}`}>
                  {i + 1}. {s.title}
                  {s.done && <span className="sr-only"> (done)</span>}
                </span>
                <span className="mt-0.5 block text-sm text-ink-soft">{s.text}</span>
              </span>
              {!s.done && (
                <Link
                  href={s.href}
                  className={`inline-flex h-9 items-center gap-1.5 rounded-lg px-3.5 text-sm font-medium transition-colors ${
                    current
                      ? "bg-brand text-white hover:bg-brand-deep"
                      : "border border-rule-strong bg-sheet text-ink hover:bg-subtle"
                  }`}
                >
                  {s.cta}
                  <ArrowRight aria-hidden className="size-3.5" />
                </Link>
              )}
            </li>
          );
        })}
      </ol>
      <RetryDemo projectId={projectId} endpoints={endpoints} />
      <p className="border-t border-rule bg-subtle px-6 py-3 text-[13px] text-ink-soft">
        Prefer to read first? The <TextLink href={`/p/${projectId}/keys`}>API keys page</TextLink> has a ready-to-run curl example.
      </p>
    </Card>
  );
}

// ---- one-click retry demo ----

/** The deployment's public demo receiver: fails the first two attempts of every webhook. */
const DEMO_PATH = "/receiver/flaky/2";

/** True when this site serves the demo receiver (production behind Caddy), not in local development. */
function useDemoReceiver(): boolean {
  const [available, setAvailable] = useState(false);
  useEffect(() => {
    let live = true;
    fetch("/receiver/ok", { cache: "no-store" })
      .then(async (res) => res.ok && (await res.text()) === "ok")
      .then((ok) => live && setAvailable(ok))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, []);
  return available;
}

/**
 * Points an endpoint at the demo receiver and sends it a test event, then opens
 * the delivery: the visitor watches two failures, the backoff and the success.
 * It uses the public API like any client, so URL checks and rate limits apply.
 */
function RetryDemo({ projectId, endpoints }: { projectId: string; endpoints: Endpoint[] }) {
  const router = useRouter();
  const available = useDemoReceiver();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  if (!available) return null;

  async function start() {
    setBusy(true);
    setError(undefined);
    try {
      const api = projectApi(projectId);
      const url = `${window.location.origin}${DEMO_PATH}`;
      let endpoint = endpoints.find((e) => e.url === url && e.status === "active");
      if (!endpoint) {
        const { data, error } = await api.POST("/v1/endpoints", {
          body: { url, description: "Demo: fails twice, then succeeds", event_types: ["demo.retry"] },
        });
        if (error || !data) throw new Error(describeError(error));
        endpoint = data;
      }
      const { data, error } = await api.POST("/v1/endpoints/{endpoint_id}/test", {
        params: { path: { endpoint_id: endpoint.id } },
      });
      if (error || !data) throw new Error(describeError(error));
      router.push(`/p/${projectId}/deliveries/${data.id}`);
    } catch (e) {
      setError(describeError(e));
      setBusy(false);
    }
  }

  return (
    <div className="flex flex-wrap items-center gap-4 border-t border-rule px-6 py-5">
      <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-brand-wash text-brand-deep">
        <Sparkles aria-hidden className="size-4" />
      </span>
      <span className="min-w-0 flex-1">
        <span className="block font-medium text-ink">Just looking? Watch a retry happen</span>
        <span className="mt-0.5 block text-sm text-ink-soft">
          This adds an endpoint pointing at a demo receiver that fails twice, then succeeds, and sends it a test event. You
          will see each attempt, the backoff between them, and the delivery land, in about 40 seconds.
        </span>
        {error && (
          <span className="mt-3 block">
            <Notice>{error}</Notice>
          </span>
        )}
      </span>
      <Button onClick={start} busy={busy}>
        Try a failing endpoint
      </Button>
    </div>
  );
}
