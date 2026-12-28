"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { useState } from "react";
import { describeError, projectApi } from "@/lib/api/client";
import { relativeTime } from "@/lib/format";
import { useLoad } from "@/lib/use-load";
import { Search, Send } from "lucide-react";
import { Button, Empty, Field, Loading, Mono, Notice, PageHeader, Pager, Table, Tag, usePager } from "@/components/ui";

export default function EventsPage() {
  const { projectId } = useParams<{ projectId: string }>();
  const [type, setType] = useState("");
  const pager = usePager();

  const list = useLoad(async () => {
    const { data, error } = await projectApi(projectId).GET("/v1/events", {
      params: { query: { limit: 50, cursor: pager.cursor, event_type: type || undefined } },
    });
    return { data, error: error && describeError(error) };
  }, [projectId, type, pager.cursor]);

  return (
    <>
      <PageHeader title="Events" description="Everything your application has sent to FireWebhook, newest first." />

      <form
        action={(form) => {
          setType(String(form.get("type") ?? "").trim());
          pager.reset();
        }}
        className="mb-6 flex flex-col gap-3 rounded-xl border border-rule bg-sheet p-4 shadow-card sm:flex-row sm:items-end"
      >
        <Field id="type" name="type" label="Event type" placeholder="order.completed" defaultValue={type} className="sm:w-72" />
        <Button type="submit" className="h-10"><Search />Filter</Button>
        {type && (
          <Button type="button" variant="quiet" className="h-10" onClick={() => setType("")}>
            Show all
          </Button>
        )}
      </form>

      {list.loading && !list.data ? (
        <Loading />
      ) : list.error ? (
        <Notice>{list.error}</Notice>
      ) : list.data && list.data.data.length > 0 ? (
        <>
          <Table head={["Type", "Event ID", "Idempotency key", "Received"]}>
            {list.data.data.map((e) => (
              <tr key={e.id} className="hover:bg-subtle/70">
                <td>
                  <Link href={`/p/${projectId}/events/${e.id}`} className="hover:opacity-80">
                    <Tag tone="brand"><Mono className="text-[12px]">{e.event_type}</Mono></Tag>
                  </Link>
                </td>
                <td><Mono className="text-ink-soft">{e.id}</Mono></td>
                <td className="max-w-56 truncate"><Mono className="text-ink-soft">{e.idempotency_key}</Mono></td>
                <td className="whitespace-nowrap text-ink-soft" title={e.created_at}>{relativeTime(e.created_at)}</td>
              </tr>
            ))}
          </Table>
          <Pager pager={pager} nextCursor={list.data.next_cursor} />
        </>
      ) : (
        <Empty title={type ? `No ${type} events` : "No events yet"} icon={Send}>
          {type ? null : (
            <>
              Your application sends events with <Mono>POST /v1/events</Mono> and an API key. Each event is delivered to every endpoint
              subscribed to its type.
            </>
          )}
        </Empty>
      )}
    </>
  );
}
