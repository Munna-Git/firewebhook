import type { Metadata } from "next";
import { redirect } from "next/navigation";
import { Suspense } from "react";
import { getSessionToken } from "@/lib/session";
import { AuthForm } from "../auth-form";

export const metadata: Metadata = { title: "Create account" };

export default async function Page() {
  if (await getSessionToken()) redirect("/projects");
  return (
    <Suspense>
      <AuthForm mode="signup" />
    </Suspense>
  );
}
