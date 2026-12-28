"use client";

import { useMemo, useState } from "react";
import { BarChart3, Table2 } from "lucide-react";
import type { Delivery } from "@/lib/api/client";

// Status colours, validated together (light surface): lightness band, chroma,
// CVD and normal-vision separation all pass. In-progress sits below 3:1
// contrast, so the chart always has a legend, tooltips and a table view.
const SERIES = [
  { key: "ok", label: "Delivered", color: "#15803d" },
  { key: "active", label: "In progress", color: "#d6a312" },
  { key: "dead", label: "Gave up", color: "#b91c1c" },
] as const;

type Bucket = { start: number; end: number; ok: number; active: number; dead: number };

const STEPS = [60e3, 5 * 60e3, 15 * 60e3, 3600e3, 6 * 3600e3, 86400e3, 7 * 86400e3];
const MAX_BUCKETS = 24;

/** Group deliveries into evenly sized time buckets ending now. */
function bucketize(ds: Delivery[], now: number): { buckets: Bucket[]; step: number } {
  const oldest = Math.min(...ds.map((d) => Date.parse(d.created_at)));
  const span = Math.max(now - oldest, 60e3);
  const step = STEPS.find((s) => span / s <= MAX_BUCKETS) ?? 7 * 86400e3;
  const count = Math.max(6, Math.min(MAX_BUCKETS, Math.ceil(span / step)));
  const end = Math.ceil(now / step) * step;
  const buckets: Bucket[] = Array.from({ length: count }, (_, i) => ({
    start: end - (count - i) * step,
    end: end - (count - i - 1) * step,
    ok: 0,
    active: 0,
    dead: 0,
  }));
  const first = end - count * step;
  for (const d of ds) {
    const b = buckets[Math.floor((Date.parse(d.created_at) - first) / step)];
    if (!b) continue;
    if (d.status === "succeeded") b.ok++;
    else if (d.status === "dead") b.dead++;
    else b.active++;
  }
  return { buckets, step };
}

function niceMax(n: number) {
  if (n <= 4) return Math.max(n, 1);
  const mag = 10 ** Math.floor(Math.log10(n));
  for (const m of [1, 2, 2.5, 5, 10]) if (m * mag >= n) return m * mag;
  return 10 * mag;
}

function timeLabel(t: number, step: number) {
  const d = new Date(t);
  if (step >= 86400e3) return d.toLocaleDateString(undefined, { month: "short", day: "numeric" });
  return d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
}

export function DeliveryChart({ deliveries }: { deliveries: Delivery[] }) {
  const [now] = useState(() => Date.now());
  const { buckets, step } = useMemo(() => bucketize(deliveries, now), [deliveries, now]);
  const [hover, setHover] = useState<number>();
  const [asTable, setAsTable] = useState(false);

  const max = niceMax(Math.max(...buckets.map((b) => b.ok + b.active + b.dead)));
  const ticks = max <= 4 ? Array.from({ length: max + 1 }, (_, i) => i) : [0, max / 2, max];

  return (
    <div className="mt-4">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <ul className="flex flex-wrap gap-4 text-[13px] text-ink-soft" aria-label="Legend">
          {SERIES.map((s) => (
            <li key={s.key} className="flex items-center gap-1.5">
              <span aria-hidden className="size-2.5 rounded-[3px]" style={{ background: s.color }} />
              {s.label}
            </li>
          ))}
        </ul>
        <button
          type="button"
          onClick={() => setAsTable((t) => !t)}
          className="inline-flex items-center gap-1.5 rounded-lg border border-rule px-2.5 py-1 text-[13px] text-ink-soft hover:bg-subtle hover:text-ink"
        >
          {asTable ? <BarChart3 aria-hidden className="size-3.5" /> : <Table2 aria-hidden className="size-3.5" />}
          {asTable ? "Show chart" : "Show table"}
        </button>
      </div>

      {asTable ? (
        <div className="max-h-64 overflow-auto rounded-lg border border-rule">
          <table className="w-full text-left text-sm">
            <thead className="sticky top-0 bg-subtle text-[12px] tracking-wide text-ink-faint uppercase">
              <tr>
                <th className="px-3 py-2 font-medium">From</th>
                {SERIES.map((s) => (
                  <th key={s.key} className="px-3 py-2 text-right font-medium">{s.label}</th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-rule tabular-nums">
              {buckets.map((b) => (
                <tr key={b.start}>
                  <td className="px-3 py-1.5 text-ink-soft">{timeLabel(b.start, step)}</td>
                  <td className="px-3 py-1.5 text-right">{b.ok}</td>
                  <td className="px-3 py-1.5 text-right">{b.active}</td>
                  <td className="px-3 py-1.5 text-right">{b.dead}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <div className="flex gap-3">
          {/* y axis */}
          <div className="relative h-44 w-6 shrink-0 text-right text-[11px] text-ink-faint tabular-nums" aria-hidden>
            {ticks.map((t) => (
              <span key={t} className="absolute right-0 translate-y-1/2 leading-none" style={{ bottom: `${(t / max) * 100}%` }}>
                {t}
              </span>
            ))}
          </div>

          <div className="min-w-0 flex-1">
            <div className="relative h-44">
              {/* recessive grid */}
              {ticks.map((t) => (
                <div
                  key={t}
                  aria-hidden
                  className={`absolute inset-x-0 border-t ${t === 0 ? "border-rule-strong" : "border-dashed border-rule"}`}
                  style={{ bottom: `${(t / max) * 100}%` }}
                />
              ))}

              <div className="absolute inset-0 flex items-end gap-[3px]" onMouseLeave={() => setHover(undefined)}>
                {buckets.map((b, i) => {
                  const total = b.ok + b.active + b.dead;
                  const label = `${timeLabel(b.start, step)}: ${b.ok} delivered, ${b.active} in progress, ${b.dead} gave up`;
                  return (
                    <div
                      key={b.start}
                      tabIndex={0}
                      role="img"
                      aria-label={label}
                      onMouseEnter={() => setHover(i)}
                      onFocus={() => setHover(i)}
                      onBlur={() => setHover(undefined)}
                      className="group relative flex h-full flex-1 cursor-default items-end justify-center rounded-sm outline-offset-0 hover:bg-subtle/80 focus-visible:bg-subtle/80"
                    >
                      {total > 0 && (
                        <div
                          className="flex w-full max-w-7 flex-col-reverse gap-[2px] overflow-hidden rounded-t-[4px]"
                          style={{ height: `${(total / max) * 100}%` }}
                        >
                          {SERIES.map((s) =>
                            b[s.key] > 0 ? <div key={s.key} style={{ background: s.color, flexGrow: b[s.key] }} className="min-h-[2px]" /> : null,
                          )}
                        </div>
                      )}

                      {hover === i && (
                        <div
                          className={`pointer-events-none absolute bottom-full z-10 mb-2 w-44 rounded-lg border border-nav-line bg-nav px-3 py-2 text-[12px] text-nav-text shadow-raised ${
                            i < 3 ? "left-0" : i > buckets.length - 4 ? "right-0" : "left-1/2 -translate-x-1/2"
                          }`}
                        >
                          <p className="font-medium text-white">
                            {timeLabel(b.start, step)} – {timeLabel(b.end, step)}
                          </p>
                          <ul className="mt-1.5 flex flex-col gap-1">
                            {SERIES.map((s) => (
                              <li key={s.key} className="flex items-center gap-2">
                                <span aria-hidden className="size-2 rounded-[2px]" style={{ background: s.color }} />
                                <span className="flex-1">{s.label}</span>
                                <span className="font-medium text-white tabular-nums">{b[s.key]}</span>
                              </li>
                            ))}
                          </ul>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>

            {/* x axis: first, middle, last */}
            <div className="relative mt-2 h-4 text-[11px] text-ink-faint" aria-hidden>
              <span className="absolute left-0">{timeLabel(buckets[0]?.start ?? now, step)}</span>
              <span className="absolute left-1/2 -translate-x-1/2">{timeLabel(buckets[Math.floor(buckets.length / 2)]?.start ?? now, step)}</span>
              <span className="absolute right-0">Now</span>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
