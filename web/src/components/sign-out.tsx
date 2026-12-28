"use client";

import { LogOut } from "lucide-react";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { Button } from "./ui";

async function signOut(router: ReturnType<typeof useRouter>) {
  await fetch("/api/auth/logout", { method: "POST" });
  router.replace("/login");
  router.refresh();
}

export function SignOutButton({ variant = "secondary" }: { variant?: "secondary" | "quiet" | "nav" }) {
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const go = async () => {
    setBusy(true);
    await signOut(router);
  };
  if (variant === "nav") {
    return (
      <button
        type="button"
        onClick={go}
        disabled={busy}
        title="Sign out"
        aria-label="Sign out"
        className="flex size-8 shrink-0 items-center justify-center rounded-lg text-nav-muted transition-colors hover:bg-nav-raised hover:text-white disabled:opacity-50"
      >
        <LogOut aria-hidden className="size-4" />
      </button>
    );
  }
  return (
    <Button variant={variant} busy={busy} onClick={go}>
      {variant === "secondary" && <LogOut />}
      Sign out
    </Button>
  );
}
