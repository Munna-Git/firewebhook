"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { accountApi, describeError } from "@/lib/api/client";
import { relativeTime } from "@/lib/format";
import { ArrowRight, FolderPlus, Plus } from "lucide-react";
import { Button, Card, Empty, Field, Loading, Logo, Mono, Notice, PageHeader } from "@/components/ui";
import { ProjectAvatar } from "@/components/sidebar";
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
    <div className="min-h-dvh">
      <header className="border-b border-rule bg-sheet">
        <div className="mx-auto flex max-w-5xl items-center justify-between gap-4 px-6 py-3.5">
          <Logo />
          <SignOutButton />
        </div>
      </header>

      <main className="mx-auto max-w-5xl px-6 py-10">
        <PageHeader
          title="Projects"
          description="A project holds one application's endpoints, API keys and delivery history."
        />

        {projects.loading && !projects.data ? (
          <Loading rows={3} />
        ) : projects.error ? (
          <Notice>{projects.error}</Notice>
        ) : projects.data && projects.data.length > 0 ? (
          <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {projects.data.map((p) => (
              <li key={p.id}>
                <Link
                  href={`/p/${p.id}/overview`}
                  className="group flex h-full flex-col rounded-xl border border-rule bg-sheet p-5 shadow-card transition hover:-translate-y-0.5 hover:border-brand/40 hover:shadow-raised"
                >
                  <span className="flex items-center gap-3">
                    <ProjectAvatar name={p.name} />
                    <span className="min-w-0 flex-1 truncate font-medium text-ink">{p.name}</span>
                    <ArrowRight aria-hidden className="size-4 text-ink-faint transition group-hover:translate-x-0.5 group-hover:text-brand" />
                  </span>
                  <span className="mt-5 flex items-center justify-between gap-3 border-t border-rule pt-3 text-[13px] text-ink-faint">
                    <Mono className="truncate">{p.id}</Mono>
                    <span className="whitespace-nowrap">{relativeTime(p.created_at)}</span>
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        ) : (
          <Empty title="No projects yet" icon={FolderPlus}>
            Create one below for the application whose webhooks you want to send.
          </Empty>
        )}

        <Card className="mt-10 p-5">
          <h2 className="font-semibold text-ink">Create a project</h2>
          <p className="mt-1 text-sm text-ink-soft">Use one project per application or environment.</p>
          <form action={create} className="mt-4 flex flex-col gap-4 sm:flex-row sm:items-end">
            <Field id="name" name="name" label="New project" placeholder="Orders service" required maxLength={100} className="flex-1" />
            <Button type="submit" variant="primary" busy={busy} className="h-10">
              <Plus />
              Create project
            </Button>
          </form>
          {error && <div className="mt-4"><Notice>{error}</Notice></div>}
        </Card>
      </main>
    </div>
  );
}
