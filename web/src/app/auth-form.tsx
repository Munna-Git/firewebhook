"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useState } from "react";
import { describeError } from "@/lib/api/client";
import { Button, Field, Notice } from "@/components/ui";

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
    <main className="mx-auto flex min-h-dvh max-w-md flex-col justify-center px-6 py-12">
      <p className="text-sm font-semibold text-dispatch">FireWebhook</p>
      <h1 className="mt-3 text-3xl font-semibold tracking-[-0.015em] text-ink">
        {signup ? "Create your account" : "Sign in"}
      </h1>
      <p className="mt-2 text-[15px] leading-relaxed text-ink-soft">
        {signup
          ? "Register the endpoints you send webhooks to, and see every delivery."
          : "See every webhook you send: delivered, retrying or failed, and why."}
      </p>

      <form action={submit} className="mt-8 flex flex-col gap-5">
        {error && <Notice>{error}</Notice>}
        <Field id="email" name="email" type="email" label="Email" autoComplete="email" required />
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
        <Link href={signup ? "/login" : "/signup"} className="text-dispatch underline-offset-4 hover:underline">
          {signup ? "Sign in" : "Create an account"}
        </Link>
      </p>
    </main>
  );
}
