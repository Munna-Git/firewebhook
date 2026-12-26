"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { accountApi, describeError } from "@/lib/api/client";
import { relativeTime } from "@/lib/format";
import { Button, Empty, Field, Loading, Mono, Notice, PageHeader } from "@/components/ui";
import { useLoad } from "@/lib/use-load";
import { SignOutButton } from "@/components/sign-out";

export default function ProjectsPage() {
  const router = useRouter();
  const projects = useLoad(async () => {
    const { data, error } = await accountApi().GET("/v1/projects", { params: { query: { limit: 100 } } });
    return { data: data?.data, error: error && describeError(error) };
  }, []);
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);

  async function create(form: FormData) {
    setBusy(true);
    setError(undefined);
    const { data, error } = await accountApi().POST("/v1/projects", { body: { name: String(form.get("name") ?? "") } });
    setBusy(false);
    if (error) return setError(describeError(error));
    // A new project has nothing to deliver to yet: start with endpoints.
    router.push(`/p/${data.id}/endpoints`);
  }

  return (
    <main className="mx-auto max-w-3xl px-6 py-12">
      <PageHeader
        title="Projects"
        description="A project holds one application's endpoints, API keys and delivery history."
        actions={<SignOutButton />}
      />

      {projects.loading && !projects.data ? (
        <Loading />
      ) : projects.error ? (
        <Notice>{projects.error}</Notice>
      ) : projects.data && projects.data.length > 0 ? (
        <ul className="border-y border-rule-strong bg-sheet">
          {projects.data.map((p) => (
            <li key={p.id} className="border-b border-rule last:border-0">
              <Link href={`/p/${p.id}/deliveries`} className="flex items-baseline justify-between gap-4 px-4 py-4 hover:bg-paper">
                <span className="font-medium text-ink">{p.name}</span>
                <span className="flex items-baseline gap-4 text-sm text-ink-faint">
                  <Mono>{p.id}</Mono>
                  <span className="hidden sm:inline">created {relativeTime(p.created_at)}</span>
                </span>
              </Link>
            </li>
          ))}
        </ul>
      ) : (
        <Empty title="No projects yet">Create one below for the application whose webhooks you want to send.</Empty>
      )}

      <form action={create} className="mt-10 flex flex-col gap-4 sm:flex-row sm:items-end">
        <Field id="name" name="name" label="New project" placeholder="Orders service" required maxLength={100} className="flex-1" />
        <Button type="submit" variant="primary" busy={busy} className="h-10">
          Create project
        </Button>
      </form>
      {error && <div className="mt-4"><Notice>{error}</Notice></div>}
    </main>
  );
}
