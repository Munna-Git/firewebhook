"use client";

import { useParams } from "next/navigation";
import { useState } from "react";
import { accountApi, describeError } from "@/lib/api/client";
import { relativeTime } from "@/lib/format";
import { useLoad } from "@/lib/use-load";
import { KeyRound, Plus } from "lucide-react";
import { Button, Card, CodeBlock, ConfirmButton, CopyButton, Empty, Field, Loading, Mono, Notice, PageHeader, Table, Tag } from "@/components/ui";

export default function KeysPage() {
  const { projectId } = useParams<{ projectId: string }>();
  const api = accountApi();
  const path = { params: { path: { project_id: projectId } } };
  const [busy, setBusy] = useState<string>();
  const [error, setError] = useState<string>();
  const [created, setCreated] = useState<{ name: string; key: string }>();

  const keys = useLoad(async () => {
    const { data, error } = await api.GET("/v1/projects/{project_id}/api-keys", { params: { path: { project_id: projectId }, query: { limit: 100 } } });
    return { data: data?.data, error: error && describeError(error) };
  }, [projectId]);

  async function create(form: FormData) {
    setBusy("create");
    setError(undefined);
    const { data, error } = await api.POST("/v1/projects/{project_id}/api-keys", { ...path, body: { name: String(form.get("name") ?? "") } });
    setBusy(undefined);
    if (error) return setError(describeError(error));
    setCreated({ name: data.name, key: data.key });
    await keys.reload();
  }

  async function revoke(id: string) {
    setBusy(id);
    setError(undefined);
    const { error } = await api.DELETE("/v1/projects/{project_id}/api-keys/{api_key_id}", {
      params: { path: { project_id: projectId, api_key_id: id } },
    });
    setBusy(undefined);
    if (error) return setError(describeError(error));
    await keys.reload();
  }

  return (
    <>
      <PageHeader
        title="API keys"
        description="Your application uses an API key to send events. Give each application or environment its own key, so you can revoke one without touching the others."
      />

      {created && (
        <div className="mb-8">
          <Notice tone="success">
            <p className="font-medium">Key created: {created.name}</p>
            <p className="mt-1 text-ink-soft">Copy it now. FireWebhook stores only a hash, so this is the only time the full key is shown.</p>
            <div className="mt-3 flex flex-wrap items-center gap-3">
              <Mono className="break-all text-ink" >{created.key}</Mono>
              <CopyButton value={created.key} label="Copy key" />
            </div>
          </Notice>
        </div>
      )}

      <Card className="mb-8 p-5">
      <form action={create} className="flex max-w-2xl flex-col gap-3 sm:flex-row sm:items-end">
        <Field id="name" name="name" label="New key" placeholder="production backend" required maxLength={100} className="flex-1" />
        <Button type="submit" variant="primary" busy={busy === "create"} className="h-10"><Plus />Create key</Button>
      </form>
      </Card>
      {error && <div className="mb-6"><Notice>{error}</Notice></div>}

      {keys.loading && !keys.data ? (
        <Loading />
      ) : keys.error ? (
        <Notice>{keys.error}</Notice>
      ) : keys.data && keys.data.length > 0 ? (
        <Table head={["Name", "Key", "Last used", "Created", ""]}>
          {keys.data.map((k) => (
            <tr key={k.id}>
              <td className="font-medium">
                <span className="flex items-center gap-2.5">
                  <span className="flex size-7 items-center justify-center rounded-md bg-subtle text-ink-soft"><KeyRound aria-hidden className="size-3.5" /></span>
                  {k.name}
                </span>
              </td>
              <td><Mono className="text-ink-soft">{k.prefix}…</Mono></td>
              <td className="whitespace-nowrap text-ink-soft">{k.last_used_at ? relativeTime(k.last_used_at) : "Never"}</td>
              <td className="whitespace-nowrap text-ink-soft">{relativeTime(k.created_at)}</td>
              <td className="text-right">
                {k.revoked_at ? (
                  <Tag>Revoked {relativeTime(k.revoked_at)}</Tag>
                ) : (
                  <ConfirmButton label="Revoke" confirmLabel="Revoke key" onConfirm={() => revoke(k.id)} busy={busy === k.id} />
                )}
              </td>
            </tr>
          ))}
        </Table>
      ) : (
        <Empty title="No API keys yet" icon={KeyRound}>Create one above and give it to your application to start sending events.</Empty>
      )}

      <section className="mt-12 max-w-3xl">
        <h2 className="text-base font-semibold">Sending an event</h2>
        <p className="mt-1 text-sm text-ink-soft">
          Use a unique Idempotency-Key per event, such as your own order ID. Retrying with the same key never creates a second event.
        </p>
        <CodeBlock className="mt-3">{`curl -X POST $FIREWEBHOOK_API/v1/events \\
  -H "Authorization: Bearer fwk_..." \\
  -H "Idempotency-Key: order-1042-completed" \\
  -H "Content-Type: application/json" \\
  -d '{"event_type":"order.completed","payload":{"order_id":"ord_1042"}}'`}</CodeBlock>
      </section>
    </>
  );
}
