"use client";

import { useParams } from "next/navigation";
import { useState } from "react";
import { describeError, projectApi } from "@/lib/api/client";
import { dateTime } from "@/lib/format";
import { useLoad } from "@/lib/use-load";
import { DeliveryTable, isActive } from "@/components/delivery-table";
import { Button, Empty, Loading, Mono, Notice, PageHeader, Section } from "@/components/ui";

export default function EventPage() {
  const { projectId, eventId } = useParams<{ projectId: string; eventId: string }>();
  const api = projectApi(projectId);
  const [message, setMessage] = useState<{ tone: "success" | "error"; text: string }>();
  const [busy, setBusy] = useState(false);

  const event = useLoad(async () => {
    const { data, error } = await api.GET("/v1/events/{event_id}", { params: { path: { event_id: eventId } } });
    return { data, error: error && describeError(error) };
  }, [projectId, eventId]);

  const deliveries = useLoad(
    async () => {
      const { data, error } = await api.GET("/v1/deliveries", { params: { query: { event_id: eventId, limit: 100 } } });
      return { data: data?.data, error: error && describeError(error) };
    },
    [projectId, eventId],
    { refreshMs: 3000, keepRefreshing: (ds) => ds.some(isActive) },
  );

  if (event.loading && !event.data) return <Loading />;
  if (event.error || !event.data) return <Notice>{event.error ?? "This event does not exist."}</Notice>;
  const e = event.data;

  async function replay() {
    setBusy(true);
    setMessage(undefined);
    const { data, error } = await api.POST("/v1/events/{event_id}/replay", { params: { path: { event_id: eventId } } });
    setBusy(false);
    if (error) return setMessage({ tone: "error", text: describeError(error) });
    setMessage({
      tone: "success",
      text: data.deliveries_created === 0 ? "No active endpoint subscribes to this event type, so nothing was sent." : `Sending to ${data.deliveries_created} endpoint${data.deliveries_created === 1 ? "" : "s"}.`,
    });
    await deliveries.reload();
  }

  return (
    <>
      <PageHeader
        title={e.event_type}
        description={<>Received {dateTime(e.created_at)}</>}
        actions={
          <Button variant="primary" onClick={replay} busy={busy}>
            Send again
          </Button>
        }
      />
      {message && <div className="mb-6"><Notice tone={message.tone}>{message.text}</Notice></div>}

      <dl className="grid grid-cols-1 gap-x-10 gap-y-4 text-sm sm:grid-cols-2">
        <div><dt className="text-ink-soft">Event ID</dt><dd className="mt-1"><Mono>{e.id}</Mono></dd></div>
        <div><dt className="text-ink-soft">Idempotency key</dt><dd className="mt-1 break-all"><Mono>{e.idempotency_key}</Mono></dd></div>
      </dl>

      <Section title="Deliveries" description="One delivery per endpoint subscribed to this event. Send again creates a new delivery for each endpoint that matches today.">
        {deliveries.data && deliveries.data.length > 0 ? (
          <DeliveryTable projectId={projectId} deliveries={deliveries.data} show={{ endpoint: true, event: false }} />
        ) : deliveries.loading ? (
          <Loading />
        ) : (
          <Empty title="Not sent anywhere">No active endpoint was subscribed to {e.event_type} when this event arrived.</Empty>
        )}
      </Section>

      <Section title="Payload">
        <pre className="max-h-[32rem] overflow-auto border border-rule bg-sheet p-4 font-mono text-[13px] leading-relaxed">
          {JSON.stringify(e.payload, null, 2)}
        </pre>
      </Section>
    </>
  );
}
