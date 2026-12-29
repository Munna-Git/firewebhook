"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useEffect, useState } from "react";
import { describeError } from "@/lib/api/client";
import { ArrowUpRight, RotateCw, ServerCrash, ShieldCheck } from "lucide-react";
import { Button, Field, Logo, Notice } from "@/components/ui";

/** Sign-in and sign-up share one form; only the endpoint and wording differ. */
export function AuthForm({ mode }: { mode: "login" | "signup" }) {
  const router = useRouter();
  const params = useSearchParams();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const signup = mode === "signup";

  async function submit(form: FormData) {
    setBusy(true);
    setError(undefined);
    try {
      const res = await fetch(`/api/auth/${mode}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ email: form.get("email"), password: form.get("password") }),
      });
      if (!res.ok) {
        setError(describeError(await res.json().catch(() => null)));
        return;
      }
      const next = params.get("next");
      // Only follow local paths, never another site.
      router.replace(next && next.startsWith("/") && !next.startsWith("//") ? next : "/projects");
      router.refresh();
    } catch {
      setError("Could not reach FireWebhook. Check your connection and try again.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="grid min-h-dvh lg:grid-cols-[1fr_1.05fr]">
      <MobileStory />
      <main className="flex flex-col px-6 py-8 sm:px-12">
        <div className="hidden lg:block">
          <Logo />
        </div>
        <div className="mx-auto flex w-full max-w-sm flex-1 flex-col justify-center lg:py-12">
          <h1 className="text-[1.75rem] font-semibold tracking-[-0.02em] text-ink">
            {signup ? "Create your account" : "Welcome back"}
          </h1>
          <p className="mt-2 text-[15px] leading-relaxed text-ink-soft">
            {signup
              ? "Register the endpoints you send webhooks to, and see every delivery."
              : "Sign in to see every webhook you send: delivered, retrying or failed, and why."}
          </p>

          <form action={submit} className="mt-8 flex flex-col gap-5">
            {error && <Notice>{error}</Notice>}
            <Field id="email" name="email" type="email" label="Email" placeholder="you@company.com" autoComplete="email" required />
            <Field
              id="password"
              name="password"
              type="password"
              label="Password"
              autoComplete={signup ? "new-password" : "current-password"}
              minLength={signup ? 10 : undefined}
              hint={signup ? "At least 10 characters." : undefined}
              required
            />
            <Button type="submit" variant="primary" busy={busy} className="mt-1 h-10">
              {signup ? "Create account" : "Sign in"}
            </Button>
          </form>

          <p className="mt-6 text-sm text-ink-soft">
            {signup ? "Already have an account? " : "New to FireWebhook? "}
            <Link href={signup ? "/login" : "/signup"} className="font-medium text-brand-deep underline-offset-4 hover:underline">
              {signup ? "Sign in" : "Create an account"}
            </Link>
          </p>

          {/* Phones: the live retry and the project links, below the form (the side panel is desktop only). */}
          <div className="mt-10 flex flex-col gap-4 lg:hidden">
            <p className="text-[12px] font-medium tracking-[0.12em] text-ink-faint uppercase">A retry, as the worker runs it</p>
            <TracePreview className="bg-nav shadow-raised" />
            <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 text-[13px] text-ink-faint">
              <span>Go · PostgreSQL · Next.js</span>
              <ProjectLinks className="text-brand-deep" />
            </div>
          </div>
        </div>
      </main>

      <aside className="relative hidden overflow-hidden bg-nav p-12 text-nav-text lg:flex lg:flex-col lg:justify-between">
        <div aria-hidden className="pointer-events-none absolute -top-40 -right-40 size-[32rem] rounded-full bg-brand/25 blur-3xl" />
        <div aria-hidden className="pointer-events-none absolute -bottom-48 -left-24 size-[28rem] rounded-full bg-brand-glow/10 blur-3xl" />

        <div className="relative max-w-lg">
          <p className="text-[12px] font-medium tracking-[0.12em] text-brand-glow uppercase">Reliable webhook delivery</p>
          <p className="mt-4 text-[2rem] leading-tight font-semibold tracking-[-0.02em] text-white">
            Webhook delivery, tested to fail.
          </p>
          <p className="mt-3 text-[15px] leading-relaxed text-nav-muted">
            Signed with Standard Webhooks, retried with backoff for up to a day, with every attempt on the record. These are the
            tests behind that promise.
          </p>
          <ul className="mt-9 flex flex-col gap-6">
            {PROOF.map(({ icon: Icon, title, text, href }) => (
              <li key={title} className="flex gap-4">
                <span className="flex size-9 shrink-0 items-center justify-center rounded-lg border border-nav-line bg-nav-raised text-brand-glow">
                  <Icon aria-hidden className="size-4" />
                </span>
                <span>
                  <span className="block font-medium text-white">{title}</span>
                  <span className="mt-0.5 block text-sm leading-relaxed text-nav-muted">{text}</span>
                  <a
                    href={href}
                    target="_blank"
                    rel="noreferrer"
                    className="mt-1 inline-flex items-center gap-0.5 text-[13px] font-medium text-brand-glow underline-offset-4 hover:underline"
                  >
                    See the test
                    <ArrowUpRight aria-hidden className="size-3.5" />
                  </a>
                </span>
              </li>
            ))}
          </ul>
        </div>

        <div className="relative mt-12 flex flex-col gap-5">
          <TracePreview />
          <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 text-[13px] text-nav-muted">
            <span>Go · PostgreSQL · Next.js</span>
            <ProjectLinks className="text-nav-text" />
          </div>
        </div>
      </aside>
    </div>
  );
}

const REPO = "https://github.com/Munna-Git/firewebhook";
const BENCHMARKS = `${REPO}/blob/main/docs/benchmarks.md`;

const PROOF = [
  {
    icon: ServerCrash,
    title: "Survives a crashed worker",
    text: "Killed with kill -9 mid-burst: 2,000 of 2,000 events still delivered.",
    href: `${BENCHMARKS}#3-crash-test-kill--9-a-worker-during-the-burst`,
    stat: "0",
    statText: "events lost when a worker was killed mid-burst (2,000 sent)",
  },
  {
    icon: RotateCw,
    title: "Retries until it lands",
    text: "300 events to an endpoint that failed twice each: 600 retries, 0 lost.",
    href: `${BENCHMARKS}#4b-retries-300-events-to-a-receiver-that-fails-twice`,
    stat: "600",
    statText: "automatic retries against a failing endpoint, every event delivered",
  },
  {
    icon: ShieldCheck,
    title: "Safe to retry, safe to point anywhere",
    text: "848 throttled requests retried, 0 duplicate events. Private addresses are blocked when connecting, not just at registration.",
    href: `${BENCHMARKS}#4a-steady-load-at-the-rate-limit-3000-events-20-senders`,
    stat: "0",
    statText: "duplicate events across 848 retried requests, in production",
  },
];

/** Phones and small screens: the side panel's story as a header, with the numbers up front. */
function MobileStory() {
  return (
    <section className="relative overflow-hidden bg-nav px-6 pt-8 pb-9 text-nav-text sm:px-12 lg:hidden">
      <div aria-hidden className="pointer-events-none absolute -top-32 -right-32 size-80 rounded-full bg-brand/25 blur-3xl" />
      <div className="relative">
        <Logo tone="light" />
        <p className="mt-8 text-[12px] font-medium tracking-[0.12em] text-brand-glow uppercase">Reliable webhook delivery</p>
        <p className="mt-3 text-[1.6rem] leading-tight font-semibold tracking-[-0.02em] text-white">
          Webhook delivery, tested to fail.
        </p>
        <p className="mt-2 text-[14px] leading-relaxed text-nav-muted">
          Signed, retried with backoff, every attempt on the record. Measured, not promised:
        </p>
        <ul className="mt-6 flex flex-col gap-2.5">
          {PROOF.map(({ title, href, stat, statText }) => (
            <li key={title}>
              <a
                href={href}
                target="_blank"
                rel="noreferrer"
                className="flex items-center gap-4 rounded-xl border border-nav-line bg-nav-raised/70 px-4 py-3 transition-colors hover:border-brand-glow/50"
              >
                <span className="w-14 shrink-0 text-[1.65rem] leading-none font-semibold tracking-[-0.02em] text-brand-glow tabular-nums">
                  {stat}
                </span>
                <span className="min-w-0 flex-1 text-[13px] leading-snug text-nav-text">{statText}</span>
                <ArrowUpRight aria-hidden className="size-4 shrink-0 text-nav-muted" />
                <span className="sr-only"> (see the test)</span>
              </a>
            </li>
          ))}
        </ul>
      </div>
    </section>
  );
}

function ProjectLinks({ className = "" }: { className?: string }) {
  const links = [
    { label: "Source code", href: REPO },
    { label: "Architecture", href: `${REPO}/blob/main/docs/architecture.md` },
    { label: "Benchmarks", href: BENCHMARKS },
  ];
  return (
    <span className={`flex flex-wrap gap-x-4 gap-y-1 font-medium ${className}`}>
      {links.map((l) => (
        <a key={l.label} href={l.href} target="_blank" rel="noreferrer" className="underline-offset-4 hover:underline">
          {l.label}
        </a>
      ))}
    </span>
  );
}

// ---- the animated delivery ----

type Frame = { first: "sending" | "failed"; wait?: number; second?: "sending" | "ok" };

/** One delivery recovering on its second try, as the worker would run it (5 s backoff). */
const FRAMES: { frame: Frame; ms: number }[] = [
  { frame: { first: "sending" }, ms: 900 },
  ...[5, 4, 3, 2, 1].map((wait) => ({ frame: { first: "failed", wait } as Frame, ms: 1000 })),
  { frame: { first: "failed", second: "sending" }, ms: 900 },
  { frame: { first: "failed", second: "ok" }, ms: 3200 },
];
const LAST = FRAMES.length - 1;
const DONE: Frame = { first: "failed", second: "ok" };

/** Plays FRAMES in a loop; shows the finished delivery when the visitor prefers reduced motion. */
function useDeliveryAnimation(): Frame {
  const [index, setIndex] = useState(LAST);
  useEffect(() => {
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    let i = LAST;
    let timer: ReturnType<typeof setTimeout>;
    const step = () => {
      i = (i + 1) % FRAMES.length;
      setIndex(i);
      timer = setTimeout(step, FRAMES[i]?.ms ?? 1000);
    };
    timer = setTimeout(step, 1200);
    return () => clearTimeout(timer);
  }, []);
  return FRAMES[index]?.frame ?? DONE;
}

/** An illustration of a delivery that fails, waits out its backoff, and succeeds. */
function TracePreview({ className = "bg-nav-raised/70 backdrop-blur" }: { className?: string }) {
  const f = useDeliveryAnimation();
  const delivered = f.second === "ok";
  return (
    <div aria-hidden className={`rounded-xl border border-nav-line p-4 font-mono text-[12px] ${className}`}>
      <div className="flex items-center justify-between text-nav-muted">
        <span>order.completed</span>
        <span
          className={`rounded-full px-2 py-0.5 font-sans text-[11px] font-medium transition-colors ${
            delivered ? "bg-ok/15 text-[#4ade80]" : "bg-brand-glow/15 text-brand-glow"
          }`}
        >
          {delivered ? "Delivered" : f.first === "sending" ? "Sending" : "Retrying"}
        </span>
      </div>
      <div className="mt-4 flex items-center gap-2">
        <Attempt n={1} state={f.first === "sending" ? "sending" : "failed"} />
        <span className="h-px flex-1 border-t border-dashed border-nav-line" />
        <span className="w-24 text-center text-nav-muted tabular-nums">
          {f.first === "sending" ? "" : f.wait ? `retry in ${f.wait} s` : "waited 5 s"}
        </span>
        <span className="h-px flex-1 border-t border-dashed border-nav-line" />
        <Attempt n={2} state={f.second} />
      </div>
    </div>
  );
}

function Attempt({ n, state }: { n: number; state?: "sending" | "failed" | "ok" }) {
  if (state === "failed")
    return (
      <>
        <span className="size-2.5 border-2 border-[#f87171]" />
        <span className="text-nav-text">#{n}</span>
        <span className="text-[#f87171]">503</span>
      </>
    );
  if (state === "ok")
    return (
      <>
        <span className="size-2.5 rounded-full bg-[#4ade80]" />
        <span className="text-nav-text">#{n}</span>
        <span className="text-[#4ade80]">200</span>
      </>
    );
  return (
    <>
      <span className={`size-2.5 rounded-full ${state === "sending" ? "animate-pulse-soft bg-nav-text" : "border border-nav-line"}`} />
      <span className={state === "sending" ? "text-nav-text" : "text-nav-muted/60"}>#{n}</span>
      <span className="w-[3ch] text-nav-muted">{state === "sending" ? "…" : ""}</span>
    </>
  );
}
