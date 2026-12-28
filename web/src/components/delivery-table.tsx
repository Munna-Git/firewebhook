"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { projectApi, type Delivery } from "@/lib/api/client";
import { relativeTime, shortId } from "@/lib/format";
import { StatusMark } from "./status";
import { Mono, Table } from "./ui";

/** Maps endpoint IDs to their URLs so tables can show where a delivery went. */
export function useEndpointUrls(projectId: string) {
  const [urls, setUrls] = useState<Record<string, string>>({});
  useEffect(() => {
    let live = true;
    projectApi(projectId)
      .GET("/v1/endpoints", { params: { query: { limit: 100 } } })
      .then(({ data }) => {
        if (live && data) setUrls(Object.fromEntries(data.data.map((e) => [e.id, e.url])));
      });
    return () => {
      live = false;
    };
  }, [projectId]);
  return urls;
}

export function DeliveryTable({
  projectId,
  deliveries,
  show = { endpoint: true, event: true },
}: {
  projectId: string;
  deliveries: Delivery[];
  show?: { endpoint?: boolean; event?: boolean };
}) {
  const urls = useEndpointUrls(projectId);
  const head = ["Status", ...(show.endpoint ? ["Endpoint"] : []), ...(show.event ? ["Event"] : []), "Attempts", "Last error", "Created"];
  return (
    <Table head={head}>
      {deliveries.map((d) => (
        <tr key={d.id} className="hover:bg-subtle/70">
          <td>
            <Link href={`/p/${projectId}/deliveries/${d.id}`} className="rounded-[2px] hover:underline" aria-label={`Delivery ${d.id}`}>
              <StatusMark status={d.status} attemptCount={d.attempt_count} />
            </Link>
          </td>
          {show.endpoint && (
            <td className="max-w-72 truncate">
              <Link href={`/p/${projectId}/endpoints/${d.endpoint_id}`} className="hover:text-brand-deep" title={urls[d.endpoint_id] ?? d.endpoint_id}>
                <Mono>{urls[d.endpoint_id] ?? shortId(d.endpoint_id)}</Mono>
              </Link>
            </td>
          )}
          {show.event && (
            <td>
              <Link href={`/p/${projectId}/events/${d.event_id}`} className="hover:text-brand-deep">
                <Mono>{shortId(d.event_id)}</Mono>
              </Link>
            </td>
          )}
          <td className="tabular-nums">{d.attempt_count}</td>
          <td className="max-w-56 truncate text-dead" title={d.last_error ?? undefined}>
            {d.last_error ?? <span className="text-ink-faint">None</span>}
          </td>
          <td className="whitespace-nowrap text-ink-soft" title={d.created_at}>
            {relativeTime(d.created_at)}
          </td>
        </tr>
      ))}
    </Table>
  );
}

export const isActive = (d: { status: string }) => d.status === "pending" || d.status === "in_flight";
