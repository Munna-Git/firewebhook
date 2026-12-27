"use client";

import { useParams } from "next/navigation";
import { useState } from "react";
import { describeError, projectApi } from "@/lib/api/client";
import { dateTime, shortId } from "@/lib/format";
import { useLoad } from "@/lib/use-load";
import { DeliveryTable, isActive } from "@/components/delivery-table";
import { Radio, RotateCw } from "lucide-react";
import { Button, CodeBlock, Crumbs, Empty, Fact, Facts, Loading, Mono, Notice, PageHeader, Section } from "@/components/ui";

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
        eyebrow={<Crumbs items={[{ href: `/p/${projectId}/events`, label: "Events" }, { label: <Mono>{shortId(e.id)}</Mono> }]} />}
        description={<>Received {dateTime(e.created_at)}</>}
        actions={
          <Button variant="primary" onClick={replay} busy={busy}>
            <RotateCw />
            Send again
          </Button>
        }
      />
      {message && <div className="mb-6"><Notice tone={message.tone}>{message.text}</Notice></div>}

      <Facts cols={2}>
        <Fact label="Event ID"><Mono>{e.id}</Mono></Fact>
        <Fact label="Idempotency key"><Mono>{e.idempotency_key}</Mono></Fact>
      </Facts>

      <Section title="Deliveries" description="One delivery per endpoint subscribed to this event. Send again creates a new delivery for each endpoint that matches today.">
        {deliveries.data && deliveries.data.length > 0 ? (
          <DeliveryTable projectId={projectId} deliveries={deliveries.data} show={{ endpoint: true, event: false }} />
        ) : deliveries.loading ? (
          <Loading />
        ) : (
          <Empty title="Not sent anywhere" icon={Radio}>No active endpoint was subscribed to {e.event_type} when this event arrived.</Empty>
        )}
      </Section>

      <Section title="Payload">
        <CodeBlock className="max-h-[32rem]">
          {JSON.stringify(e.payload, null, 2)}
        </CodeBlock>
      </Section>
    </>
  );
}
