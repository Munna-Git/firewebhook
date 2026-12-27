"use client";

import { ArrowLeftRight, Filter } from "lucide-react";
import { useParams } from "next/navigation";
import { useState } from "react";
import { describeError, projectApi, type DeliveryStatus } from "@/lib/api/client";
import { useLoad } from "@/lib/use-load";
import { DeliveryTable, isActive } from "@/components/delivery-table";
import { Empty, Loading, Notice, PageHeader, Pager, TextLink, usePager } from "@/components/ui";

const FILTERS: { value: DeliveryStatus | ""; label: string }[] = [
  { value: "", label: "All" },
  { value: "pending", label: "Waiting" },
  { value: "in_flight", label: "Sending" },
  { value: "succeeded", label: "Delivered" },
  { value: "dead", label: "Gave up" },
];

export default function DeliveriesPage() {
  const { projectId } = useParams<{ projectId: string }>();
  const [status, setStatus] = useState<DeliveryStatus | "">("");
  const pager = usePager();

  const list = useLoad(
    async () => {
      const { data, error } = await projectApi(projectId).GET("/v1/deliveries", {
        params: { query: { limit: 50, cursor: pager.cursor, status: status || undefined } },
      });
      return { data, error: error && describeError(error) };
    },
    [projectId, status, pager.cursor],
    // Keep the log live while anything on screen is still being delivered.
    { refreshMs: 3000, keepRefreshing: (d) => d.data.some(isActive) },
  );

  return (
    <>
      <PageHeader
        title="Deliveries"
        description="Every attempt to send an event to one of your endpoints. Open a delivery to see each try and the response."
      />

      <div role="group" aria-label="Filter by status" className="mb-5 inline-flex flex-wrap gap-1 rounded-xl border border-rule bg-sheet p-1 shadow-card">
        {FILTERS.map((f) => (
          <button
            key={f.value}
            type="button"
            aria-pressed={status === f.value}
            onClick={() => {
              setStatus(f.value);
              pager.reset();
            }}
            className={`rounded-lg px-3 py-1.5 text-sm transition-colors ${
              status === f.value ? "bg-nav font-medium text-white shadow-card" : "text-ink-soft hover:bg-subtle hover:text-ink"
            }`}
          >
            {f.label}
          </button>
        ))}
      </div>

      {list.loading && !list.data ? (
        <Loading />
      ) : list.error ? (
        <Notice>{list.error}</Notice>
      ) : list.data && list.data.data.length > 0 ? (
        <>
          <DeliveryTable projectId={projectId} deliveries={list.data.data} />
          <Pager pager={pager} nextCursor={list.data.next_cursor} />
        </>
      ) : status ? (
        <Empty title="No deliveries with this status" icon={Filter} />
      ) : (
        <Empty title="No deliveries yet" icon={ArrowLeftRight}>
          Deliveries appear when your application sends an event that matches one of your{" "}
          <TextLink href={`/p/${projectId}/endpoints`}>endpoints</TextLink>. Create an{" "}
          <TextLink href={`/p/${projectId}/keys`}>API key</TextLink> for your application, or send a test event from an endpoint&apos;s page.
        </Empty>
      )}
    </>
  );
}
