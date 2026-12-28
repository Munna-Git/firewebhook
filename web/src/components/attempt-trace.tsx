"use client";

import { useState } from "react";
import type { Attempt, DeliveryDetail } from "@/lib/api/client";
import { dateTime, duration, relativeTime } from "@/lib/format";
import { HttpCode } from "./status";

const succeeded = (a: Attempt) => a.response_status !== null && a.response_status >= 200 && a.response_status < 300;

/**
 * The delivery's story as a trace: every attempt is a point on the line, the
 * waits between them are the retry schedule made visible, and the line ends
 * with what happens next. A manual replay restarts the chain at attempt 1.
 */
export function AttemptTrace({ delivery }: { delivery: DeliveryDetail }) {
  const attempts = delivery.attempts;
  const [selected, setSelected] = useState<number>(attempts.length - 1);
  const current = attempts[Math.min(selected, attempts.length - 1)];

  return (
    <div>
      <ol className="flex flex-col gap-0 md:flex-row md:items-stretch md:overflow-x-auto md:pb-2" aria-label="Delivery attempts">
        {attempts.map((a, i) => {
          const prev = attempts[i - 1];
          const replayed = i > 0 && a.attempt_number === 1;
          const waited = prev ? Date.parse(a.started_at) - (Date.parse(prev.started_at) + prev.duration_ms) : 0;
          return (
            <li key={a.id} className="flex flex-col md:flex-row md:items-center">
              {prev && <Gap label={replayed ? "Replayed" : `waited ${duration(Math.max(0, waited))}`} emphasis={replayed} />}
              <AttemptNode attempt={a} active={i === selected} onSelect={() => setSelected(i)} />
            </li>
          );
        })}
        <Ending delivery={delivery} hasAttempts={attempts.length > 0} />
      </ol>

      {current ? (
        <div className="mt-5 border-t border-rule pt-5" aria-live="polite">
          <h3 className="font-medium text-ink">
            Attempt {current.attempt_number}{" "}
            <span className="font-normal text-ink-soft">started {dateTime(current.started_at)}</span>
          </h3>
          <dl className="mt-3 grid grid-cols-[max-content_1fr] gap-x-6 gap-y-2 rounded-lg bg-subtle px-4 py-3 text-sm">
            <dt className="text-ink-soft">Response</dt>
            <dd>
              <HttpCode code={current.response_status} />
            </dd>
            <dt className="text-ink-soft">Took</dt>
            <dd>{duration(current.duration_ms)}</dd>
            {current.error && (
              <>
                <dt className="text-ink-soft">Error</dt>
                <dd className="text-dead">{current.error}</dd>
              </>
            )}
          </dl>
          {current.response_body_snippet ? (
            <>
              <p className="mt-4 text-sm text-ink-soft">Response body (first 4 KB)</p>
              <pre className="mt-1.5 max-h-72 overflow-auto rounded-lg border border-nav-line bg-nav p-3 font-mono text-[13px] leading-relaxed whitespace-pre-wrap break-words text-nav-text">
                {current.response_body_snippet}
              </pre>
            </>
          ) : (
            <p className="mt-4 text-sm text-ink-faint">The endpoint sent no response body.</p>
          )}
        </div>
      ) : null}
    </div>
  );
}

function AttemptNode({ attempt, active, onSelect }: { attempt: Attempt; active: boolean; onSelect: () => void }) {
  const ok = succeeded(attempt);
  return (
    <button
      type="button"
      onClick={onSelect}
      aria-pressed={active}
      className={`group flex min-w-36 items-center gap-3 rounded-lg border px-3 py-2.5 text-left transition-all md:flex-col md:items-start md:gap-1.5 ${
        active ? "border-brand/50 bg-brand-wash/60 shadow-card ring-3 ring-brand/10" : "border-rule bg-sheet hover:border-rule-strong"
      }`}
    >
      <span
        aria-hidden
        className={`inline-block size-3.5 shrink-0 ${ok ? "rounded-full bg-ok" : "border-2 border-dead bg-sheet"}`}
      />
      <span className="flex flex-col">
        <span className="text-sm font-medium text-ink">Attempt {attempt.attempt_number}</span>
        <span className="flex items-baseline gap-2">
          <HttpCode code={attempt.response_status} />
          <span className="text-xs text-ink-faint">{duration(attempt.duration_ms)}</span>
        </span>
      </span>
    </button>
  );
}

/** The stretch of line between two attempts, labelled with the wait. */
function Gap({ label, emphasis = false, dashed = false }: { label: string; emphasis?: boolean; dashed?: boolean }) {
  const line = dashed ? "border-dashed" : "border-solid";
  return (
    <div className="flex items-center self-stretch pl-[1.15rem] md:min-w-28 md:flex-col md:justify-center md:self-auto md:pl-0">
      <span aria-hidden className={`h-8 border-l-2 md:hidden ${line} border-rule-strong`} />
      <span className={`ml-3 text-xs md:order-first md:mb-1 md:ml-0 ${emphasis ? "font-medium text-brand-deep" : "text-ink-faint"}`}>
        {label}
      </span>
      <span aria-hidden className={`hidden w-full border-t-2 md:block ${line} border-rule-strong`} />
    </div>
  );
}

/** What comes after the last attempt. */
function Ending({ delivery, hasAttempts }: { delivery: DeliveryDetail; hasAttempts: boolean }) {
  let marker: React.ReactNode;
  let text: string;
  switch (delivery.status) {
    case "succeeded":
      return null;
    case "in_flight":
      marker = <span className="inline-block size-3 rotate-45 animate-pulse-soft bg-flight" />;
      text = "Sending now";
      break;
    case "pending":
      marker = <span className="inline-block size-3.5 rounded-full border-2 border-wait" />;
      text = delivery.next_attempt_at
        ? `${hasAttempts ? "Next attempt" : "First attempt"} ${relativeTime(delivery.next_attempt_at)}`
        : "Waiting";
      break;
    case "dead":
      marker = <span className="inline-block size-3.5 bg-dead" />;
      text = hasAttempts ? "Gave up" : "Not sent";
      break;
  }
  return (
    <li className="flex flex-col md:flex-row md:items-center">
      {hasAttempts && <Gap label="" dashed={delivery.status !== "dead"} />}
      <div className="flex items-center gap-3 px-3 py-2.5">
        <span aria-hidden className="inline-flex size-3.5 items-center justify-center">
          {marker}
        </span>
        <span className="text-sm font-medium text-ink">{text}</span>
      </div>
    </li>
  );
}
