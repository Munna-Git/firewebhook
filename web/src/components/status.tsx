import type { DeliveryStatus } from "@/lib/api/client";

// Each delivery state has a colour AND a shape, so it reads without colour too.
const STATES: Record<DeliveryStatus, { label: string; color: string; shape: string }> = {
  succeeded: { label: "Delivered", color: "text-ok", shape: "rounded-full bg-current" },
  pending: { label: "Waiting to retry", color: "text-wait", shape: "rounded-full border-2 border-current" },
  in_flight: { label: "Sending", color: "text-dispatch", shape: "rotate-45 bg-current scale-90" },
  dead: { label: "Gave up", color: "text-dead", shape: "bg-current" },
};

export function statusLabel(status: DeliveryStatus, attemptCount = 0): string {
  if (status === "pending" && attemptCount === 0) return "Queued";
  return STATES[status].label;
}

export function StatusMark({ status, attemptCount = 0 }: { status: DeliveryStatus; attemptCount?: number }) {
  const s = STATES[status];
  return (
    <span className={`inline-flex items-center gap-2 whitespace-nowrap ${s.color}`}>
      <span aria-hidden className={`inline-block size-2.5 shrink-0 ${s.shape}`} />
      <span className="text-sm font-medium">{statusLabel(status, attemptCount)}</span>
    </span>
  );
}

/** HTTP status of an attempt, coloured by class; "No response" when none arrived. */
export function HttpCode({ code }: { code: number | null }) {
  if (code === null) return <span className="text-sm text-dead">No response</span>;
  const color = code < 300 ? "text-ok" : code < 500 ? "text-wait" : "text-dead";
  return <span className={`font-mono text-sm ${color}`}>{code}</span>;
}
