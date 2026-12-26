"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useState } from "react";
import { accountApi } from "@/lib/api/client";
import { SignOutButton } from "./sign-out";

const SECTIONS = [
  { href: "deliveries", label: "Deliveries" },
  { href: "events", label: "Events" },
  { href: "endpoints", label: "Endpoints" },
  { href: "keys", label: "API keys" },
  { href: "settings", label: "Settings" },
];

export function Sidebar({ projectId }: { projectId: string }) {
  const pathname = usePathname();
  const [name, setName] = useState<string>();
  const [open, setOpen] = useState(false);

  useEffect(() => {
    let live = true;
    accountApi()
      .GET("/v1/projects/{project_id}", { params: { path: { project_id: projectId } } })
      .then(({ data }) => live && setName(data?.name));
    return () => {
      live = false;
    };
  }, [projectId]);

  return (
    <aside className="border-b border-rule bg-sheet md:sticky md:top-0 md:h-dvh md:border-r md:border-b-0">
      <div className="flex items-center justify-between px-5 py-4 md:block md:py-6">
        <div>
          <Link href="/projects" className="text-sm font-semibold text-dispatch">
            FireWebhook
          </Link>
          <p className="mt-1 truncate text-[15px] font-medium text-ink" title={name}>
            {name ?? "\u00a0"}
          </p>
          <Link href="/projects" className="text-xs text-ink-faint hover:text-dispatch">
            Switch project
          </Link>
        </div>
        <button
          type="button"
          className="rounded-[3px] border border-rule-strong px-3 py-1.5 text-sm md:hidden"
          aria-expanded={open}
          aria-controls="project-nav"
          onClick={() => setOpen((o) => !o)}
        >
          Menu
        </button>
      </div>
      <nav id="project-nav" aria-label="Project" className={`${open ? "block" : "hidden"} px-3 pb-4 md:block`}>
        <ul className="flex flex-col">
          {SECTIONS.map((s) => {
            const href = `/p/${projectId}/${s.href}`;
            const active = pathname === href || pathname.startsWith(href + "/");
            return (
              <li key={s.href}>
                <Link
                  href={href}
                  onClick={() => setOpen(false)}
                  aria-current={active ? "page" : undefined}
                  className={`block border-l-2 px-3 py-2 text-[15px] ${
                    active ? "border-dispatch font-medium text-ink" : "border-transparent text-ink-soft hover:text-ink"
                  }`}
                >
                  {s.label}
                </Link>
              </li>
            );
          })}
        </ul>
        <div className="mt-6 pl-[calc(0.75rem+2px)]">
          <SignOutButton variant="quiet" />
        </div>
      </nav>
    </aside>
  );
}
