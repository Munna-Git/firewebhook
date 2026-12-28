"use client";

import { useParams, useRouter } from "next/navigation";
import { useState } from "react";
import { describeError, projectApi, type Schemas } from "@/lib/api/client";
import { dateTime, parseEventTypes, relativeTime, shortId } from "@/lib/format";
import { useLoad } from "@/lib/use-load";
import { DeliveryTable } from "@/components/delivery-table";
import { Eye, Pause, Play, RefreshCw, Zap } from "lucide-react";
import { EndpointState } from "@/components/status";
import {
  Button,
  Card,
  ConfirmButton,
  CopyButton,
  Crumbs,
  Empty,
  Fact,
  Facts,
  Field,
  inputClass,
  Loading,
  Mono,
  Notice,
  PageHeader,
  Section,
  Tag,
} from "@/components/ui";

type Secret = Schemas["SigningSecret"];

const GRACE = [
  { seconds: 86400, label: "Keep the old secret working for 24 hours" },
  { seconds: 3600, label: "Keep the old secret working for 1 hour" },
  { seconds: 604800, label: "Keep the old secret working for 7 days" },
  { seconds: 0, label: "Stop the old secret immediately" },
];

export default function EndpointPage() {
  const { projectId, endpointId } = useParams<{ projectId: string; endpointId: string }>();
  const router = useRouter();
  const api = projectApi(projectId);
  const path = { params: { path: { endpoint_id: endpointId } } };

  const [message, setMessage] = useState<{ tone: "success" | "error"; text: string }>();
  const [busy, setBusy] = useState<string>();
  const [secrets, setSecrets] = useState<Secret[]>();
  const [grace, setGrace] = useState(86400);

  const endpoint = useLoad(async () => {
    const { data, error } = await api.GET("/v1/endpoints/{endpoint_id}", path);
    return { data, error: error && describeError(error) };
  }, [projectId, endpointId]);

  const recent = useLoad(async () => {
    const { data, error } = await api.GET("/v1/deliveries", { params: { query: { endpoint_id: endpointId, limit: 10 } } });
    return { data: data?.data, error: error && describeError(error) };
  }, [projectId, endpointId]);

  if (endpoint.loading && !endpoint.data) return <Loading />;
  if (endpoint.error || !endpoint.data) return <Notice>{endpoint.error ?? "This endpoint does not exist."}</Notice>;
  const ep = endpoint.data;
  const active = ep.status === "active";

  async function run(name: string, fn: () => Promise<string | undefined>) {
    setBusy(name);
    setMessage(undefined);
    try {
      const err = await fn();
      if (err) setMessage({ tone: "error", text: err });
    } finally {
      setBusy(undefined);
    }
  }

  const save = (form: FormData) =>
    run("save", async () => {
      const { error } = await api.PATCH("/v1/endpoints/{endpoint_id}", {
        ...path,
        body: {
          url: String(form.get("url") ?? "").trim(),
          description: String(form.get("description") ?? "").trim(),
          event_types: parseEventTypes(String(form.get("event_types") ?? "")),
        },
      });
      if (error) return describeError(error);
      setMessage({ tone: "success", text: "Changes saved." });
      await endpoint.reload();
    });

  const toggle = () =>
    run("toggle", async () => {
      const { error } = await api.PATCH("/v1/endpoints/{endpoint_id}", { ...path, body: { status: active ? "disabled" : "active" } });
      if (error) return describeError(error);
      setMessage({ tone: "success", text: active ? "Endpoint disabled. It receives nothing until you enable it." : "Endpoint enabled." });
      await endpoint.reload();
    });

  const sendTest = () =>
    run("test", async () => {
      const { data, error } = await api.POST("/v1/endpoints/{endpoint_id}/test", path);
      if (error) return describeError(error);
      router.push(`/p/${projectId}/deliveries/${data.id}`);
    });

  const reveal = () =>
    run("reveal", async () => {
      const { data, error } = await api.GET("/v1/endpoints/{endpoint_id}/secret", path);
      if (error) return describeError(error);
      setSecrets(data.secrets);
    });

  const rotate = () =>
    run("rotate", async () => {
      const { error } = await api.POST("/v1/endpoints/{endpoint_id}/rotate-secret", { ...path, body: { grace_period_seconds: grace } });
      if (error) return describeError(error);
      const { data } = await api.GET("/v1/endpoints/{endpoint_id}/secret", path);
      setSecrets(data?.secrets);
      setMessage({ tone: "success", text: "New secret created. Update your endpoint to use it before the old one stops working." });
    });

  const remove = () =>
    run("delete", async () => {
      const { error } = await api.DELETE("/v1/endpoints/{endpoint_id}", path);
      if (error) return describeError(error);
      router.push(`/p/${projectId}/endpoints`);
    });

  return (
    <>
      <PageHeader
        title={ep.description || "Endpoint"}
        eyebrow={<Crumbs items={[{ href: `/p/${projectId}/endpoints`, label: "Endpoints" }, { label: <Mono>{shortId(ep.id)}</Mono> }]} />}
        description={<Mono className="break-all text-ink">{ep.url}</Mono>}
        actions={
          <>
            <Button variant="primary" onClick={sendTest} busy={busy === "test"} disabled={!active}>
              <Zap />
              Send test event
            </Button>
            <Button onClick={toggle} busy={busy === "toggle"}>
              {active ? <Pause /> : <Play />}
              {active ? "Disable" : "Enable"}
            </Button>
          </>
        }
      />
      {message && <div className="mb-6"><Notice tone={message.tone}>{message.text}</Notice></div>}

      <Facts>
        <Fact label="Status">
          <span className="flex flex-wrap items-center gap-2">
            <EndpointState status={ep.status} failures={0} />
            {!active && ep.disabled_reason && <span className="text-ink-faint">{ep.disabled_reason}</span>}
          </span>
        </Fact>
        <Fact label="Failures in a row">
          <span className={ep.consecutive_failures > 0 ? "font-medium text-wait" : ""}>{ep.consecutive_failures}</span>
        </Fact>
        <Fact label="Endpoint ID"><Mono>{ep.id}</Mono></Fact>
        <Fact label="Event types">
          <span className="flex flex-wrap gap-1">
            {ep.event_types.map((t) => <Tag key={t}><Mono className="text-[12px]">{t}</Mono></Tag>)}
          </span>
        </Fact>
      </Facts>

      <Section title="Recent deliveries">
        {recent.data && recent.data.length > 0 ? (
          <DeliveryTable projectId={projectId} deliveries={recent.data} show={{ endpoint: false, event: true }} />
        ) : recent.loading ? (
          <Loading />
        ) : (
          <Empty title="Nothing delivered here yet" icon={Zap}>Send a test event to check that your endpoint answers and verifies signatures.</Empty>
        )}
      </Section>

      <Section title="Settings">
        <Card className="p-6">
        <form action={save} className="flex max-w-2xl flex-col gap-5" key={ep.updated_at}>
          <Field id="url" name="url" type="url" label="URL" defaultValue={ep.url} required />
          <Field
            id="event_types"
            name="event_types"
            label="Event types"
            defaultValue={ep.event_types.join(", ")}
            hint="Separate with commas. Use * to receive every event."
            required
          />
          <Field id="description" name="description" label="Description" defaultValue={ep.description} maxLength={500} />
          <div>
            <Button type="submit" busy={busy === "save"}>Save changes</Button>
          </div>
        </form>
        </Card>
      </Section>

      <Section
        title="Signing secret"
        description="Your endpoint uses this secret to verify the webhook-signature header. Viewing it is recorded in the project's audit log."
      >
        <Card className="p-6">
        {secrets ? (
          <ul className="flex flex-col gap-3">
            {secrets.map((s, i) => (
              <li key={s.secret} className="flex flex-wrap items-center gap-3 rounded-lg border border-rule bg-subtle px-3 py-2.5">
                <Mono className="break-all text-ink">{s.secret}</Mono>
                <CopyButton value={s.secret} />
                <span className="text-sm text-ink-soft">
                  {s.expires_at
                    ? `Old secret, stops working ${relativeTime(s.expires_at)} (${dateTime(s.expires_at)})`
                    : i === 0
                      ? "Current"
                      : ""}
                </span>
              </li>
            ))}
          </ul>
        ) : (
          <Button onClick={reveal} busy={busy === "reveal"}><Eye />Show secret</Button>
        )}

        <div className="mt-6 flex max-w-2xl flex-col gap-3 sm:flex-row sm:items-end">
          <div className="flex flex-1 flex-col gap-1.5">
            <label htmlFor="grace" className="text-sm font-medium">Rotate secret</label>
            <select
              id="grace"
              value={grace}
              onChange={(e) => setGrace(Number(e.target.value))}
              className={inputClass}
            >
              {GRACE.map((g) => (
                <option key={g.seconds} value={g.seconds}>{g.label}</option>
              ))}
            </select>
          </div>
          <Button onClick={rotate} busy={busy === "rotate"} className="h-10"><RefreshCw />Create new secret</Button>
        </div>
        <p className="mt-2 max-w-prose text-sm text-ink-soft">
          While both secrets work, every webhook carries a signature for each, so your endpoint can switch without missing any.
        </p>
        </Card>
      </Section>

      <Section title="Delete endpoint" description="It stops receiving events immediately. Waiting deliveries are cancelled; past deliveries stay in the log.">
        <Card className="flex flex-wrap items-center justify-between gap-4 border-dead/25 p-5">
          <p className="text-sm text-ink-soft">This cannot be undone.</p>
          <ConfirmButton label="Delete endpoint" confirmLabel="Delete permanently" onConfirm={remove} busy={busy === "delete"} />
        </Card>
      </Section>
    </>
  );
}
