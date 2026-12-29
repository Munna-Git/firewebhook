"use client";

import Link from "next/link";
import { useId, useState, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode } from "react";
import { AlertCircle, Check, CheckCircle2, ChevronLeft, ChevronRight, Copy, Info, Inbox, type LucideIcon } from "lucide-react";

// ---- brand ----

/** The FireWebhook mark: an ember flame on a dark tile. */
export function LogoMark({ className = "size-8" }: { className?: string }) {
  // A unique gradient id per mark: with a fixed id, a hidden copy elsewhere on
  // the page (display: none) would own it and this mark would render blank.
  const gradient = `fw-ember-${useId()}`;
  return (
    <svg viewBox="0 0 32 32" className={className} aria-hidden>
      <defs>
        <linearGradient id={gradient} x1="0" y1="1" x2="0.6" y2="0">
          <stop offset="0" stopColor="#c2410c" />
          <stop offset="0.55" stopColor="#e8590c" />
          <stop offset="1" stopColor="#f59f00" />
        </linearGradient>
      </defs>
      <rect width="32" height="32" rx="8" fill={`url(#${gradient})`} />
      <path
        d="M16.6 6.5c.4 3-1.6 4.6-3.2 6.4-1.5 1.7-2.6 3.4-2.6 5.8 0 3.5 2.6 6.3 5.6 6.3s5.6-2.6 5.6-6.1c0-2.4-1.1-4-2.3-5.3-.2 1.6-1 2.6-2.1 3 .6-3.6-.4-7.6-1-10.1Z"
        fill="#fff"
      />
      <path d="M16.3 18.2c-1.4 1.1-2.2 2.2-2.2 3.6 0 1.4 1 2.4 2.1 2.4s2.1-1 2.1-2.5c0-1.4-.8-2.5-2-3.5Z" fill="#fdba74" />
    </svg>
  );
}

export function Logo({ tone = "dark" }: { tone?: "dark" | "light" }) {
  return (
    <span className="inline-flex items-center gap-2.5">
      <LogoMark />
      <span className={`text-[15px] font-semibold tracking-[-0.01em] ${tone === "light" ? "text-white" : "text-ink"}`}>FireWebhook</span>
    </span>
  );
}

// ---- buttons ----

type Variant = "primary" | "secondary" | "danger" | "quiet";
// Padding is part of each variant (not the shared classes) so the quiet,
// link-like variant can line up with surrounding text.
const VARIANTS: Record<Variant, string> = {
  primary:
    "px-3.5 bg-brand text-white border border-brand-deep/40 shadow-[inset_0_1px_0_rgb(255_255_255/0.18),0_1px_2px_rgb(194_65_12/0.3)] hover:bg-brand-deep",
  secondary: "px-3.5 bg-sheet text-ink border border-rule-strong shadow-card hover:bg-subtle",
  danger: "px-3.5 bg-sheet text-dead border border-dead/30 shadow-card hover:bg-dead-wash",
  quiet: "px-0 text-brand-deep hover:underline underline-offset-4 border border-transparent",
};

export function Button({
  variant = "secondary",
  busy,
  className = "",
  children,
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & { variant?: Variant; busy?: boolean }) {
  return (
    <button
      {...props}
      disabled={props.disabled || busy}
      aria-busy={busy || undefined}
      className={`inline-flex h-9 items-center justify-center gap-2 rounded-lg text-sm font-medium whitespace-nowrap transition-colors disabled:cursor-not-allowed disabled:opacity-55 [&_svg]:size-4 [&_svg]:shrink-0 ${VARIANTS[variant]} ${className}`}
    >
      {busy && <span aria-hidden className="size-3.5 animate-spin rounded-full border-2 border-current border-r-transparent" />}
      {children}
    </button>
  );
}

/** A destructive action that asks for a second click instead of a browser dialog. */
export function ConfirmButton({
  label,
  confirmLabel,
  onConfirm,
  busy,
}: {
  label: string;
  confirmLabel: string;
  onConfirm: () => void;
  busy?: boolean;
}) {
  const [asking, setAsking] = useState(false);
  if (!asking) {
    return (
      <Button variant="danger" onClick={() => setAsking(true)}>
        {label}
      </Button>
    );
  }
  return (
    <span className="inline-flex items-center gap-3">
      <Button variant="danger" busy={busy} onClick={onConfirm} className="!border-dead !bg-dead !text-white">
        {confirmLabel}
      </Button>
      <Button variant="quiet" onClick={() => setAsking(false)}>
        Cancel
      </Button>
    </span>
  );
}

export function CopyButton({ value, label = "Copy" }: { value: string; label?: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <Button
      variant="secondary"
      className="h-8 px-2.5 text-[13px]"
      onClick={async () => {
        await navigator.clipboard.writeText(value);
        setCopied(true);
        setTimeout(() => setCopied(false), 1500);
      }}
    >
      {copied ? <Check className="text-ok" /> : <Copy />}
      {copied ? "Copied" : label}
    </Button>
  );
}

// ---- forms ----

export const inputClass =
  "h-10 rounded-lg border border-rule-strong bg-sheet px-3 text-[15px] text-ink shadow-card transition-shadow placeholder:text-ink-faint focus:border-brand focus:ring-3 focus:ring-brand/15 focus:outline-none aria-invalid:border-dead";

export function Field({
  label,
  hint,
  error,
  id,
  className = "",
  ...input
}: InputHTMLAttributes<HTMLInputElement> & { label: string; hint?: ReactNode; error?: string; id: string }) {
  return (
    <div className={`flex flex-col gap-1.5 ${className}`}>
      <label htmlFor={id} className="text-sm font-medium text-ink">
        {label}
      </label>
      <input
        id={id}
        {...input}
        aria-invalid={error ? true : undefined}
        aria-describedby={hint || error ? `${id}-help` : undefined}
        className={inputClass}
      />
      {(hint || error) && (
        <p id={`${id}-help`} className={`text-[13px] ${error ? "text-dead" : "text-ink-faint"}`}>
          {error ?? hint}
        </p>
      )}
    </div>
  );
}

// ---- feedback ----

export function Notice({ tone = "error", children }: { tone?: "error" | "success" | "info"; children: ReactNode }) {
  const tones = {
    error: { box: "border-dead/20 bg-dead-wash text-dead", Icon: AlertCircle },
    success: { box: "border-ok/20 bg-ok-wash text-ok", Icon: CheckCircle2 },
    info: { box: "border-rule bg-sheet text-ink-soft", Icon: Info },
  };
  const { box, Icon } = tones[tone];
  return (
    <div role={tone === "error" ? "alert" : "status"} className={`flex gap-3 rounded-xl border px-4 py-3 text-sm ${box}`}>
      <Icon aria-hidden className="mt-0.5 size-4 shrink-0" />
      <div className="min-w-0 flex-1">{children}</div>
    </div>
  );
}

export function Empty({
  title,
  icon: Icon = Inbox,
  action,
  children,
}: {
  title: string;
  icon?: LucideIcon;
  action?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <div className="flex flex-col items-center rounded-xl border border-dashed border-rule-strong bg-sheet px-6 py-12 text-center">
      <span className="flex size-11 items-center justify-center rounded-full bg-brand-wash text-brand">
        <Icon aria-hidden className="size-5" />
      </span>
      <p className="mt-4 font-medium text-ink">{title}</p>
      {children && <div className="mt-1.5 max-w-md text-sm leading-relaxed text-ink-soft">{children}</div>}
      {action && <div className="mt-5">{action}</div>}
    </div>
  );
}

/** Skeleton rows while the first response is on its way. */
export function Loading({ rows = 4 }: { rows?: number }) {
  return (
    <div className="overflow-hidden rounded-xl border border-rule bg-sheet shadow-card" aria-busy>
      <span className="sr-only">Loading…</span>
      <div className="h-10 border-b border-rule bg-subtle" />
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="flex items-center gap-6 border-b border-rule px-4 py-4 last:border-0">
          <div className="h-3 w-24 animate-pulse rounded-full bg-rule" />
          <div className="h-3 flex-1 animate-pulse rounded-full bg-subtle" />
          <div className="h-3 w-16 animate-pulse rounded-full bg-rule" />
        </div>
      ))}
    </div>
  );
}

// ---- layout ----

export function PageHeader({
  title,
  eyebrow,
  description,
  actions,
}: {
  title: string;
  eyebrow?: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <header className="mb-8 flex flex-wrap items-end justify-between gap-4">
      <div className="min-w-0">
        {eyebrow && <div className="mb-2 text-[13px] text-ink-faint">{eyebrow}</div>}
        <h1 className="text-[1.65rem] font-semibold leading-tight tracking-[-0.02em] text-ink">{title}</h1>
        {description && <div className="mt-1.5 max-w-2xl text-[15px] text-ink-soft">{description}</div>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </header>
  );
}

/** Breadcrumb trail for detail pages: links up, then the current item. */
export function Crumbs({ items }: { items: { href?: string; label: ReactNode }[] }) {
  return (
    <nav aria-label="Breadcrumb">
      <ol className="flex flex-wrap items-center gap-1.5">
        {items.map((it, i) => (
          <li key={i} className="flex items-center gap-1.5">
            {i > 0 && <ChevronRight aria-hidden className="size-3.5 text-rule-strong" />}
            {it.href ? (
              <Link href={it.href} className="hover:text-brand-deep">
                {it.label}
              </Link>
            ) : (
              <span className="text-ink-soft">{it.label}</span>
            )}
          </li>
        ))}
      </ol>
    </nav>
  );
}

export function Card({ children, className = "" }: { children: ReactNode; className?: string }) {
  return <div className={`rounded-xl border border-rule bg-sheet shadow-card ${className}`}>{children}</div>;
}

export function Section({
  title,
  description,
  actions,
  children,
}: {
  title: string;
  description?: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="mt-10">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-ink">{title}</h2>
          {description && <p className="mt-1 max-w-2xl text-sm text-ink-soft">{description}</p>}
        </div>
        {actions}
      </div>
      <div className="mt-4">{children}</div>
    </section>
  );
}

export function StatCard({
  label,
  value,
  hint,
  icon: Icon,
  tone = "neutral",
}: {
  label: string;
  value: ReactNode;
  hint?: ReactNode;
  icon: LucideIcon;
  tone?: "neutral" | "ok" | "wait" | "dead" | "brand";
}) {
  const tones = {
    neutral: "bg-subtle text-ink-soft",
    ok: "bg-ok-wash text-ok",
    wait: "bg-wait-wash text-wait",
    dead: "bg-dead-wash text-dead",
    brand: "bg-brand-wash text-brand",
  };
  return (
    <Card className="p-5">
      <div className="flex items-center justify-between gap-3">
        <p className="text-sm font-medium text-ink-soft">{label}</p>
        <span className={`flex size-8 items-center justify-center rounded-lg ${tones[tone]}`}>
          <Icon aria-hidden className="size-4" />
        </span>
      </div>
      <p className="mt-3 text-[1.75rem] font-semibold leading-none tracking-[-0.02em] text-ink tabular-nums">{value}</p>
      {hint && <p className="mt-2 text-[13px] text-ink-faint">{hint}</p>}
    </Card>
  );
}

/** Label/value pairs for detail pages, inside a card. */
export function Facts({ children, cols = 3 }: { children: ReactNode; cols?: 2 | 3 }) {
  return (
    <Card className="px-5 py-4">
      <dl className={`grid grid-cols-1 gap-x-10 gap-y-4 text-sm sm:grid-cols-2 ${cols === 3 ? "lg:grid-cols-3" : ""}`}>{children}</dl>
    </Card>
  );
}

export function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-[12px] font-medium tracking-wide text-ink-faint uppercase">{label}</dt>
      <dd className="mt-1 break-all text-ink">{children}</dd>
    </div>
  );
}

/** A dark code panel for JSON and shell snippets. */
export function CodeBlock({ children, className = "" }: { children: ReactNode; className?: string }) {
  return (
    <pre
      className={`overflow-auto rounded-xl border border-nav-line bg-nav p-4 font-mono text-[13px] leading-relaxed text-nav-text shadow-card ${className}`}
    >
      {children}
    </pre>
  );
}

/** Monospace for machine values only: IDs, URLs, keys, JSON. */
export function Mono({ children, className = "" }: { children: ReactNode; className?: string }) {
  return <span className={`font-mono text-[13px] ${className}`}>{children}</span>;
}

/** A small rounded label, e.g. an event type or a status word. */
export function Tag({ children, tone = "neutral" }: { children: ReactNode; tone?: "neutral" | "ok" | "wait" | "dead" | "brand" }) {
  const tones = {
    neutral: "bg-subtle text-ink-soft ring-rule",
    ok: "bg-ok-wash text-ok ring-ok/20",
    wait: "bg-wait-wash text-wait ring-wait/20",
    dead: "bg-dead-wash text-dead ring-dead/20",
    brand: "bg-brand-wash text-brand-deep ring-brand/20",
  };
  return (
    <span className={`inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium whitespace-nowrap ring-1 ring-inset ${tones[tone]}`}>
      {children}
    </span>
  );
}

// ---- tables ----

export function Table({ head, children }: { head: string[]; children: ReactNode }) {
  return (
    <div className="overflow-hidden rounded-xl border border-rule bg-sheet shadow-card">
      <div className="overflow-x-auto">
        <table className="w-full border-collapse text-left text-sm">
          <thead>
            <tr className="border-b border-rule bg-subtle">
              {head.map((h, i) => (
                <th key={h || i} scope="col" className="px-4 py-2.5 text-[12px] font-medium tracking-wide whitespace-nowrap text-ink-faint uppercase">
                  {h}
                </th>
              ))}
            </tr>
          </thead>
          <tbody className="[&>tr]:border-b [&>tr]:border-rule [&>tr]:transition-colors [&>tr:last-child]:border-0 [&_td]:px-4 [&_td]:py-3.5 [&_td]:align-middle">
            {children}
          </tbody>
        </table>
      </div>
    </div>
  );
}

/** Cursor pagination: remembers the cursors already visited so Previous works. */
export function usePager() {
  const [stack, setStack] = useState<string[]>([]);
  const cursor = stack[stack.length - 1];
  return {
    cursor,
    page: stack.length + 1,
    next: (c: string) => setStack((s) => [...s, c]),
    prev: () => setStack((s) => s.slice(0, -1)),
    reset: () => setStack([]),
  };
}

export function Pager({ pager, nextCursor }: { pager: ReturnType<typeof usePager>; nextCursor?: string | null }) {
  if (pager.page === 1 && !nextCursor) return null;
  return (
    <nav aria-label="Pagination" className="mt-4 flex items-center justify-between gap-3 text-sm">
      <span className="text-ink-faint">Page {pager.page}</span>
      <span className="flex gap-2">
        <Button onClick={pager.prev} disabled={pager.page === 1}>
          <ChevronLeft />
          Previous
        </Button>
        <Button onClick={() => nextCursor && pager.next(nextCursor)} disabled={!nextCursor}>
          Next
          <ChevronRight />
        </Button>
      </span>
    </nav>
  );
}

export function TextLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <Link href={href} className="font-medium text-brand-deep underline-offset-4 hover:underline">
      {children}
    </Link>
  );
}
