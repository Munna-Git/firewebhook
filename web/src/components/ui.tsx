"use client";

import Link from "next/link";
import { useState, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode } from "react";

// ---- buttons ----

type Variant = "primary" | "secondary" | "danger" | "quiet";
// Padding is part of each variant (not the shared classes) so the quiet,
// link-like variant can line up with surrounding text.
const VARIANTS: Record<Variant, string> = {
  primary: "px-3.5 bg-dispatch text-white hover:bg-dispatch-deep border border-dispatch",
  secondary: "px-3.5 bg-sheet text-ink border border-rule-strong hover:border-ink-soft",
  danger: "px-3.5 bg-sheet text-dead border border-dead/40 hover:bg-dead-wash",
  quiet: "px-0 text-dispatch hover:underline underline-offset-4 border border-transparent",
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
      className={`inline-flex h-9 items-center justify-center gap-2 rounded-[3px] text-sm font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-55 ${VARIANTS[variant]} ${className}`}
    >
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
    <span className="inline-flex items-center gap-2">
      <Button variant="danger" busy={busy} onClick={onConfirm} className="!bg-dead !text-white">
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
      onClick={async () => {
        await navigator.clipboard.writeText(value);
        setCopied(true);
        setTimeout(() => setCopied(false), 1500);
      }}
    >
      {copied ? "Copied" : label}
    </Button>
  );
}

// ---- forms ----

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
        className="h-10 rounded-[3px] border border-rule-strong bg-sheet px-3 text-[15px] text-ink placeholder:text-ink-faint aria-invalid:border-dead"
      />
      {(hint || error) && (
        <p id={`${id}-help`} className={`text-sm ${error ? "text-dead" : "text-ink-soft"}`}>
          {error ?? hint}
        </p>
      )}
    </div>
  );
}

// ---- feedback ----

export function Notice({ tone = "error", children }: { tone?: "error" | "success" | "info"; children: ReactNode }) {
  const tones = {
    error: "border-dead/30 bg-dead-wash text-dead",
    success: "border-ok/30 bg-ok-wash text-ok",
    info: "border-rule bg-sheet text-ink-soft",
  };
  return (
    <div role={tone === "error" ? "alert" : "status"} className={`border-l-4 px-4 py-3 text-sm ${tones[tone]}`}>
      {children}
    </div>
  );
}

export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="border border-dashed border-rule-strong bg-sheet px-6 py-10">
      <p className="font-medium text-ink">{title}</p>
      {children && <div className="mt-2 max-w-prose text-sm leading-relaxed text-ink-soft">{children}</div>}
    </div>
  );
}

export function Loading() {
  return <p className="py-6 text-sm text-ink-faint">Loading…</p>;
}

// ---- layout ----

export function PageHeader({ title, description, actions }: { title: string; description?: ReactNode; actions?: ReactNode }) {
  return (
    <header className="mb-8 flex flex-wrap items-end justify-between gap-4 border-b border-rule pb-5">
      <div className="min-w-0">
        <h1 className="text-[1.75rem] font-semibold leading-tight tracking-[-0.01em] text-ink">{title}</h1>
        {description && <div className="mt-1.5 max-w-prose text-[15px] text-ink-soft">{description}</div>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </header>
  );
}

export function Section({ title, description, children }: { title: string; description?: ReactNode; children: ReactNode }) {
  return (
    <section className="mt-10">
      <h2 className="text-lg font-semibold text-ink">{title}</h2>
      {description && <p className="mt-1 max-w-prose text-sm text-ink-soft">{description}</p>}
      <div className="mt-4">{children}</div>
    </section>
  );
}

/** Monospace for machine values only: IDs, URLs, keys, JSON. */
export function Mono({ children, className = "" }: { children: ReactNode; className?: string }) {
  return <span className={`font-mono text-[13px] ${className}`}>{children}</span>;
}

// ---- tables ----

export function Table({ head, children }: { head: string[]; children: ReactNode }) {
  return (
    <div className="overflow-x-auto border-y border-rule-strong bg-sheet">
      <table className="w-full border-collapse text-left text-sm">
        <thead>
          <tr className="border-b border-rule-strong">
            {head.map((h) => (
              <th key={h} scope="col" className="px-4 py-2.5 font-medium text-ink-soft">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="[&>tr]:border-b [&>tr]:border-rule [&>tr:last-child]:border-0 [&_td]:px-4 [&_td]:py-3 [&_td]:align-top">
          {children}
        </tbody>
      </table>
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
    <nav aria-label="Pagination" className="mt-4 flex items-center gap-3 text-sm">
      <Button onClick={pager.prev} disabled={pager.page === 1}>
        Previous
      </Button>
      <span className="text-ink-soft">Page {pager.page}</span>
      <Button onClick={() => nextCursor && pager.next(nextCursor)} disabled={!nextCursor}>
        Next
      </Button>
    </nav>
  );
}

export function TextLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <Link href={href} className="text-dispatch underline-offset-4 hover:underline">
      {children}
    </Link>
  );
}
