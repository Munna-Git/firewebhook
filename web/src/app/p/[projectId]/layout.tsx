import { redirect } from "next/navigation";
import { getSessionToken } from "@/lib/session";
import { Sidebar } from "@/components/sidebar";

export default async function ProjectLayout({
  children,
  params,
}: {
  children: React.ReactNode;
  params: Promise<{ projectId: string }>;
}) {
  const { projectId } = await params;
  if (!(await getSessionToken())) redirect(`/login?next=/p/${encodeURIComponent(projectId)}/deliveries`);
  return (
    <div className="md:grid md:min-h-dvh md:grid-cols-[15rem_1fr]">
      <Sidebar projectId={projectId} />
      <main className="min-w-0 px-5 py-8 md:px-10 md:py-10">
        <div className="mx-auto max-w-5xl">{children}</div>
      </main>
    </div>
  );
}
