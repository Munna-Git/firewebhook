"use client";

import { useParams } from "next/navigation";
import { useState } from "react";
import { accountApi, describeError } from "@/lib/api/client";
import { useLoad } from "@/lib/use-load";
import { Button, Card, Field, Loading, Mono, Notice, PageHeader } from "@/components/ui";

export default function SettingsPage() {
  const { projectId } = useParams<{ projectId: string }>();
  const api = accountApi();
  const path = { params: { path: { project_id: projectId } } };
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<{ tone: "success" | "error"; text: string }>();

  const project = useLoad(async () => {
    const { data, error } = await api.GET("/v1/projects/{project_id}", path);
    return { data, error: error && describeError(error) };
  }, [projectId]);

  if (project.loading && !project.data) return <Loading />;
  if (project.error || !project.data) return <Notice>{project.error ?? "This project does not exist."}</Notice>;
  const p = project.data;

  async function save(form: FormData) {
    setBusy(true);
    setMessage(undefined);
    const { error } = await api.PATCH("/v1/projects/{project_id}", {
      ...path,
      body: {
        name: String(form.get("name") ?? ""),
        settings: {
          max_attempts: Number(form.get("max_attempts")),
          timeout_seconds: Number(form.get("timeout_seconds")),
          retention_days: Number(form.get("retention_days")),
        },
      },
    });
    setBusy(false);
    if (error) return setMessage({ tone: "error", text: describeError(error) });
    setMessage({ tone: "success", text: "Settings saved. They apply to the next delivery attempts." });
    await project.reload();
  }

  return (
    <>
      <PageHeader title="Settings" description={<>Project <Mono>{p.id}</Mono></>} />
      {message && <div className="mb-6 max-w-3xl"><Notice tone={message.tone}>{message.text}</Notice></div>}

      <form action={save} key={p.name + JSON.stringify(p.settings)} className="flex max-w-3xl flex-col gap-6">
        <SettingsGroup title="General" description="How this project appears in the dashboard.">
          <Field id="name" name="name" label="Project name" defaultValue={p.name} required maxLength={100} />
        </SettingsGroup>

        <SettingsGroup title="Delivery" description="How FireWebhook retries and how long it keeps history. Changes apply to the next attempts.">
          <Field
            id="max_attempts" name="max_attempts" type="number" min={1} max={12} required
            label="Attempts per delivery" defaultValue={p.settings.max_attempts}
            hint="How many times to try before giving up, including the first try. The waits between tries grow from 5 seconds to 24 hours."
          />
          <Field
            id="timeout_seconds" name="timeout_seconds" type="number" min={1} max={30} required
            label="Timeout, in seconds" defaultValue={p.settings.timeout_seconds}
            hint="How long to wait for your endpoint to answer before counting the attempt as failed."
          />
          <Field
            id="retention_days" name="retention_days" type="number" min={1} max={90} required
            label="Keep history for, in days" defaultValue={p.settings.retention_days}
            hint="Older events, deliveries and attempts are deleted automatically. Deliveries still in progress are always kept."
          />
        </SettingsGroup>

        <div className="flex justify-end">
          <Button type="submit" variant="primary" busy={busy}>Save settings</Button>
        </div>
      </form>
    </>
  );
}

function SettingsGroup({ title, description, children }: { title: string; description: string; children: React.ReactNode }) {
  return (
    <Card className="grid gap-6 p-6 md:grid-cols-[14rem_1fr]">
      <div>
        <h2 className="font-semibold text-ink">{title}</h2>
        <p className="mt-1 text-sm text-ink-soft">{description}</p>
      </div>
      <div className="flex flex-col gap-5">{children}</div>
    </Card>
  );
}
