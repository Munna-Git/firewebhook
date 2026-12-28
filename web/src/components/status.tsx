import type { DeliveryStatus } from "@/lib/api/client";

// Each delivery state has a colour AND a shape, so it reads without colour too.
// None of them uses the brand colour: ember means "action", not "state".
const STATES: Record<DeliveryStatus, { label: string; pill: string; shape: string }> = {
  succeeded: { label: "Delivered", pill: "bg-ok-wash text-ok ring-ok/20", shape: "rounded-full bg-current" },
  pending: { label: "Waiting to retry", pill: "bg-wait-wash text-wait ring-wait/25", shape: "rounded-full border-2 border-current" },
  in_flight: {
    label: "Sending",
    pill: "bg-flight-wash text-flight ring-flight/20",
    shape: "rotate-45 scale-90 bg-current animate-pulse-soft",
  },
  dead: { label: "Gave up", pill: "bg-dead-wash text-dead ring-dead/20", shape: "rounded-[1px] bg-current" },
};

export function statusLabel(status: DeliveryStatus, attemptCount = 0): string {
  if (status === "pending" && attemptCount === 0) return "Queued";
  return STATES[status].label;
}

export function StatusMark({ status, attemptCount = 0 }: { status: DeliveryStatus; attemptCount?: number }) {
  const s = STATES[status];
  return (
    <span className={`inline-flex items-center gap-1.5 rounded-full py-0.5 pr-2.5 pl-2 whitespace-nowrap ring-1 ring-inset ${s.pill}`}>
      <span aria-hidden className={`inline-block size-2 shrink-0 ${s.shape}`} />
      <span className="text-xs font-medium">{statusLabel(status, attemptCount)}</span>
    </span>
  );
}

/** HTTP status of an attempt, coloured by class; "No response" when none arrived. */
export function HttpCode({ code }: { code: number | null }) {
  if (code === null) return <span className="text-sm text-dead">No response</span>;
  const color = code < 300 ? "text-ok" : code < 500 ? "text-wait" : "text-dead";
  return <span className={`font-mono text-sm font-medium ${color}`}>{code}</span>;
}

/** Endpoint state as a pill: active, failing, or disabled. */
export function EndpointState({ status, failures }: { status: string; failures: number }) {
  if (status !== "active")
    return (
      <span className="inline-flex items-center gap-1.5 rounded-full bg-subtle py-0.5 pr-2.5 pl-2 text-xs font-medium whitespace-nowrap text-ink-faint ring-1 ring-rule ring-inset">
        <span aria-hidden className="size-2 rounded-full border-2 border-current" />
        Disabled
      </span>
    );
  if (failures > 0)
    return (
      <span className="inline-flex items-center gap-1.5 rounded-full bg-wait-wash py-0.5 pr-2.5 pl-2 text-xs font-medium whitespace-nowrap text-wait ring-1 ring-wait/25 ring-inset">
        <span aria-hidden className="size-2 rounded-full border-2 border-current" />
        Failing ({failures} in a row)
      </span>
    );
  return (
    <span className="inline-flex items-center gap-1.5 rounded-full bg-ok-wash py-0.5 pr-2.5 pl-2 text-xs font-medium whitespace-nowrap text-ok ring-1 ring-ok/20 ring-inset">
      <span aria-hidden className="size-2 rounded-full bg-current" />
      Active
    </span>
  );
}
