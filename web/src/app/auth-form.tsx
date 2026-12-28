"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useState } from "react";
import { describeError } from "@/lib/api/client";
import { Activity, RotateCw, ShieldCheck } from "lucide-react";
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
      <main className="flex flex-col px-6 py-8 sm:px-12">
        <Logo />
        <div className="mx-auto flex w-full max-w-sm flex-1 flex-col justify-center py-12">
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
        </div>
      </main>

      <aside className="relative hidden overflow-hidden bg-nav p-12 text-nav-text lg:flex lg:flex-col lg:justify-between">
        <div aria-hidden className="pointer-events-none absolute -top-40 -right-40 size-[32rem] rounded-full bg-brand/25 blur-3xl" />
        <div aria-hidden className="pointer-events-none absolute -bottom-48 -left-24 size-[28rem] rounded-full bg-brand-glow/10 blur-3xl" />

        <div className="relative max-w-md">
          <p className="text-[12px] font-medium tracking-[0.12em] text-brand-glow uppercase">Webhook delivery</p>
          <p className="mt-4 text-[2rem] leading-tight font-semibold tracking-[-0.02em] text-white">
            Send webhooks you never have to babysit.
          </p>
          <ul className="mt-10 flex flex-col gap-6">
            {FEATURES.map(({ icon: Icon, title, text }) => (
              <li key={title} className="flex gap-4">
                <span className="flex size-9 shrink-0 items-center justify-center rounded-lg border border-nav-line bg-nav-raised text-brand-glow">
                  <Icon aria-hidden className="size-4" />
                </span>
                <span>
                  <span className="block font-medium text-white">{title}</span>
                  <span className="mt-0.5 block text-sm leading-relaxed text-nav-muted">{text}</span>
                </span>
              </li>
            ))}
          </ul>
        </div>

        <TracePreview />
      </aside>
    </div>
  );
}

const FEATURES = [
  { icon: ShieldCheck, title: "Signed payloads", text: "Every request carries a Standard Webhooks signature your endpoint can verify." },
  { icon: RotateCw, title: "Automatic retries", text: "Failed deliveries back off and retry for up to a day, so a short outage loses nothing." },
  { icon: Activity, title: "Full attempt trace", text: "See each try, the response your endpoint sent, and replay with one click." },
];

/** A static illustration of a delivery that recovered on its second try. */
function TracePreview() {
  return (
    <div aria-hidden className="relative rounded-xl border border-nav-line bg-nav-raised/70 p-4 font-mono text-[12px] backdrop-blur">
      <div className="flex items-center justify-between text-nav-muted">
        <span>order.completed</span>
        <span className="rounded-full bg-ok/15 px-2 py-0.5 font-sans text-[11px] font-medium text-[#4ade80]">Delivered</span>
      </div>
      <div className="mt-4 flex items-center gap-2">
        <span className="size-2.5 border-2 border-[#f87171]" />
        <span className="text-nav-text">#1</span>
        <span className="text-[#f87171]">503</span>
        <span className="h-px flex-1 border-t border-dashed border-nav-line" />
        <span className="text-nav-muted">waited 5 s</span>
        <span className="h-px flex-1 border-t border-dashed border-nav-line" />
        <span className="size-2.5 rounded-full bg-[#4ade80]" />
        <span className="text-nav-text">#2</span>
        <span className="text-[#4ade80]">200</span>
      </div>
    </div>
  );
}
