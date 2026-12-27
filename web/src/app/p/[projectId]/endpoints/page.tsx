"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { useState } from "react";
import { describeError, projectApi } from "@/lib/api/client";
import { parseEventTypes, relativeTime } from "@/lib/format";
import { useLoad } from "@/lib/use-load";
import { Plus, Radio } from "lucide-react";
import { EndpointState } from "@/components/status";
import { Button, Card, CopyButton, Empty, Field, Loading, Mono, Notice, PageHeader, Table, Tag } from "@/components/ui";

export default function EndpointsPage() {
  const { projectId } = useParams<{ projectId: string }>();
  const api = projectApi(projectId);
  const [adding, setAdding] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const [created, setCreated] = useState<{ id: string; url: string; secret: string }>();

  const list = useLoad(async () => {
    const { data, error } = await api.GET("/v1/endpoints", { params: { query: { limit: 100 } } });
    return { data: data?.data, error: error && describeError(error) };
  }, [projectId]);

  async function create(form: FormData) {
    setBusy(true);
    setError(undefined);
    const { data, error } = await api.POST("/v1/endpoints", {
      body: {
        url: String(form.get("url") ?? "").trim(),
        description: String(form.get("description") ?? "").trim(),
        event_types: parseEventTypes(String(form.get("event_types") ?? "")),
      },
    });
    setBusy(false);
    if (error) return setError(describeError(error));
    setCreated({ id: data.id, url: data.url, secret: data.secret.secret });
    setAdding(false);
    await list.reload();
  }

  return (
    <>
      <PageHeader
        title="Endpoints"
        description="The URLs that receive your webhooks. Each endpoint gets the events whose type it subscribes to."
        actions={!adding && <Button variant="primary" onClick={() => { setAdding(true); setCreated(undefined); }}><Plus />Add endpoint</Button>}
      />

      {created && (
        <div className="mb-8">
          <Notice tone="success">
            <p className="font-medium">Endpoint added</p>
            <p className="mt-1 text-ink-soft">
              Your endpoint uses this secret to check that webhooks really come from FireWebhook. Store it with your endpoint&apos;s code. You
              can see it again on the endpoint&apos;s page.
            </p>
            <div className="mt-3 flex flex-wrap items-center gap-3">
              <Mono className="break-all text-ink">{created.secret}</Mono>
              <CopyButton value={created.secret} label="Copy secret" />
              <Link href={`/p/${projectId}/endpoints/${created.id}`} className="text-sm text-brand-deep hover:underline">
                Open endpoint
              </Link>
            </div>
          </Notice>
        </div>
      )}

      {adding && (
        <Card className="mb-10 max-w-2xl p-6">
        <form action={create} className="flex flex-col gap-5">
          <div>
            <h2 className="text-base font-semibold">New endpoint</h2>
            <p className="mt-1 text-sm text-ink-soft">FireWebhook signs every request, so your endpoint can verify it came from here.</p>
          </div>
          {error && <Notice>{error}</Notice>}
          <Field id="url" name="url" type="url" label="URL" placeholder="https://example.com/webhooks" required autoFocus />
          <Field
            id="event_types"
            name="event_types"
            label="Event types"
            placeholder="order.completed, order.refunded"
            hint="Separate with commas. Use * to receive every event."
            required
          />
          <Field id="description" name="description" label="Description" placeholder="Order service (optional)" maxLength={500} />
          <div className="flex gap-3">
            <Button type="submit" variant="primary" busy={busy}>Add endpoint</Button>
            <Button type="button" variant="quiet" onClick={() => setAdding(false)}>Cancel</Button>
          </div>
        </form>
        </Card>
      )}

      {list.loading && !list.data ? (
        <Loading />
      ) : list.error ? (
        <Notice>{list.error}</Notice>
      ) : list.data && list.data.length > 0 ? (
        <Table head={["URL", "Event types", "Status", "Added"]}>
          {list.data.map((e) => (
            <tr key={e.id} className="hover:bg-subtle/70">
              <td className="max-w-80">
                <Link href={`/p/${projectId}/endpoints/${e.id}`} className="block truncate text-ink hover:text-brand-deep hover:underline" title={e.url}>
                  <Mono>{e.url}</Mono>
                </Link>
                {e.description && <p className="mt-0.5 truncate text-ink-soft">{e.description}</p>}
              </td>
              <td className="max-w-64">
                <span className="flex flex-wrap gap-1">
                  {e.event_types.map((t) => <Tag key={t}><Mono className="text-[12px]">{t}</Mono></Tag>)}
                </span>
              </td>
              <td className="whitespace-nowrap">
                <EndpointState status={e.status} failures={e.consecutive_failures} />
              </td>
              <td className="whitespace-nowrap text-ink-soft">{relativeTime(e.created_at)}</td>
            </tr>
          ))}
        </Table>
      ) : (
        !adding && (
          <Empty
            title="No endpoints yet"
            icon={Radio}
          >
            Add the URL that should receive your webhooks. During local development, a URL on localhost works when the API runs with
            ALLOW_LOCAL_DESTINATIONS=true.
          </Empty>
        )
      )}
    </>
  );
}
