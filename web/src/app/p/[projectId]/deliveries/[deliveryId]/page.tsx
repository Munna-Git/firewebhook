"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { useEffect, useState } from "react";
import { describeError, projectApi, type Event } from "@/lib/api/client";
import { dateTime, relativeTime } from "@/lib/format";
import { useLoad } from "@/lib/use-load";
import { isActive, useEndpointUrls } from "@/components/delivery-table";
import { AttemptTrace } from "@/components/attempt-trace";
import { StatusMark } from "@/components/status";
import { Button, Loading, Mono, Notice, PageHeader, Section } from "@/components/ui";

export default function DeliveryPage() {
  const { projectId, deliveryId } = useParams<{ projectId: string; deliveryId: string }>();
  const api = projectApi(projectId);
  const urls = useEndpointUrls(projectId);
  const [event, setEvent] = useState<Event>();
  const [replayError, setReplayError] = useState<string>();
  const [replaying, setReplaying] = useState(false);

  const delivery = useLoad(
    async () => {
      const { data, error } = await api.GET("/v1/deliveries/{delivery_id}", { params: { path: { delivery_id: deliveryId } } });
      return { data, error: error && describeError(error) };
    },
    [projectId, deliveryId],
    // Watch it live until it is delivered or given up on.
    { refreshMs: 2000, keepRefreshing: isActive },
  );

  const eventId = delivery.data?.event_id;
  useEffect(() => {
    if (!eventId) return;
    let live = true;
    projectApi(projectId)
      .GET("/v1/events/{event_id}", { params: { path: { event_id: eventId } } })
      .then(({ data }) => live && data && setEvent(data));
    return () => {
      live = false;
    };
  }, [projectId, eventId]);

  if (delivery.loading && !delivery.data) return <Loading />;
  if (delivery.error || !delivery.data) return <Notice>{delivery.error ?? "This delivery does not exist."}</Notice>;
  const d = delivery.data;
  const canReplay = d.status === "succeeded" || d.status === "dead";

  async function replay() {
    setReplaying(true);
    setReplayError(undefined);
    const { error } = await api.POST("/v1/deliveries/{delivery_id}/replay", { params: { path: { delivery_id: deliveryId } } });
    setReplaying(false);
    if (error) return setReplayError(describeError(error));
    await delivery.reload();
  }

  return (
    <>
      <PageHeader
        title={event?.event_type ?? "Delivery"}
        description={
          <>
            To <Mono className="text-ink">{urls[d.endpoint_id] ?? d.endpoint_id}</Mono>
          </>
        }
        actions={
          <Button variant="primary" onClick={replay} busy={replaying} disabled={!canReplay} title={canReplay ? undefined : "Available once this delivery has finished"}>
            Replay delivery
          </Button>
        }
      />
      {replayError && <div className="mb-6"><Notice>{replayError}</Notice></div>}

      <dl className="grid grid-cols-1 gap-x-10 gap-y-4 text-sm sm:grid-cols-2 lg:grid-cols-3">
        <Fact label="Status"><StatusMark status={d.status} attemptCount={d.attempt_count} /></Fact>
        <Fact label="Attempts in this round">{d.attempt_count}</Fact>
        <Fact label={d.status === "pending" ? "Next attempt" : "Created"}>
          {d.status === "pending" && d.next_attempt_at ? (
            <span title={dateTime(d.next_attempt_at)}>{relativeTime(d.next_attempt_at)}</span>
          ) : (
            <span title={dateTime(d.created_at)}>{relativeTime(d.created_at)}</span>
          )}
        </Fact>
        <Fact label="Delivery ID"><Mono>{d.id}</Mono></Fact>
        <Fact label="Event">
          <Link href={`/p/${projectId}/events/${d.event_id}`} className="text-dispatch hover:underline"><Mono>{d.event_id}</Mono></Link>
        </Fact>
        <Fact label="Endpoint">
          <Link href={`/p/${projectId}/endpoints/${d.endpoint_id}`} className="text-dispatch hover:underline"><Mono>{d.endpoint_id}</Mono></Link>
        </Fact>
      </dl>

      <Section
        title="Attempts"
        description="Each point is one request to your endpoint. The gaps show how long FireWebhook waited before trying again. Select an attempt to see the response."
      >
        {d.attempts.length === 0 && d.status !== "pending" && d.status !== "in_flight" ? (
          <p className="text-sm text-ink-soft">No request was sent{d.last_error ? `: ${d.last_error}` : "."}</p>
        ) : (
          <AttemptTrace delivery={d} />
        )}
      </Section>

      {event && (
        <Section title="What was sent" description="The JSON body your endpoint receives. The webhook-id header is the event ID; use it to ignore duplicates.">
          <pre className="max-h-96 overflow-auto border border-rule bg-sheet p-4 font-mono text-[13px] leading-relaxed">
            {JSON.stringify({ id: event.id, type: event.event_type, created_at: event.created_at, data: event.payload }, null, 2)}
          </pre>
        </Section>
      )}
    </>
  );
}

function Fact({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-ink-soft">{label}</dt>
      <dd className="mt-1 break-all text-ink">{children}</dd>
    </div>
  );
}
