"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import {
  ArrowLeftRight,
  Check,
  ChevronsUpDown,
  KeyRound,
  LayoutDashboard,
  Menu,
  Plus,
  Radio,
  Send,
  Settings,
  X,
  type LucideIcon,
} from "lucide-react";
import { accountApi, type Project } from "@/lib/api/client";
import { SignOutButton } from "./sign-out";
import { LogoMark } from "./ui";

const SECTIONS: { href: string; label: string; icon: LucideIcon }[] = [
  { href: "overview", label: "Overview", icon: LayoutDashboard },
  { href: "deliveries", label: "Deliveries", icon: ArrowLeftRight },
  { href: "events", label: "Events", icon: Send },
  { href: "endpoints", label: "Endpoints", icon: Radio },
  { href: "keys", label: "API keys", icon: KeyRound },
  { href: "settings", label: "Settings", icon: Settings },
];

export function Sidebar({ projectId }: { projectId: string }) {
  const pathname = usePathname();
  const [projects, setProjects] = useState<Project[]>();
  const [email, setEmail] = useState<string>();
  const [open, setOpen] = useState(false);

  useEffect(() => {
    let live = true;
    const api = accountApi();
    api.GET("/v1/projects", { params: { query: { limit: 100 } } }).then(({ data }) => live && setProjects(data?.data));
    api.GET("/v1/auth/me").then(({ data }) => live && setEmail(data?.email));
    return () => {
      live = false;
    };
  }, [projectId]);

  const current = projects?.find((p) => p.id === projectId);

  return (
    <aside className="bg-nav text-nav-text md:sticky md:top-0 md:flex md:h-dvh md:flex-col">
      <div className="flex items-center justify-between gap-3 px-4 py-4 md:px-4 md:pt-5 md:pb-4">
        <Link href="/projects" className="flex items-center gap-2.5">
          <LogoMark />
          <span className="text-[15px] font-semibold tracking-[-0.01em] text-white">FireWebhook</span>
        </Link>
        <button
          type="button"
          className="flex size-9 items-center justify-center rounded-lg border border-nav-line text-nav-text md:hidden"
          aria-expanded={open}
          aria-controls="project-nav"
          aria-label={open ? "Close menu" : "Open menu"}
          onClick={() => setOpen((o) => !o)}
        >
          {open ? <X className="size-4" /> : <Menu className="size-4" />}
        </button>
      </div>

      <div id="project-nav" className={`${open ? "flex" : "hidden"} flex-1 flex-col px-3 pb-4 md:flex md:min-h-0`}>
        <ProjectSwitcher projects={projects} current={current} />

        <nav aria-label="Project" className="mt-5">
          <p className="px-3 pb-2 text-[11px] font-medium tracking-[0.08em] text-nav-muted uppercase">Project</p>
          <ul className="flex flex-col gap-0.5">
            {SECTIONS.map((s) => {
              const href = `/p/${projectId}/${s.href}`;
              const active = pathname === href || pathname.startsWith(href + "/");
              const Icon = s.icon;
              return (
                <li key={s.href}>
                  <Link
                    href={href}
                    onClick={() => setOpen(false)}
                    aria-current={active ? "page" : undefined}
                    className={`relative flex items-center gap-3 rounded-lg px-3 py-2 text-[14px] transition-colors ${
                      active ? "bg-nav-raised font-medium text-white" : "text-nav-text/80 hover:bg-nav-raised/60 hover:text-white"
                    }`}
                  >
                    {active && <span aria-hidden className="absolute top-1.5 bottom-1.5 left-0 w-[3px] rounded-full bg-brand" />}
                    <Icon aria-hidden className={`size-4 ${active ? "text-brand-glow" : "text-nav-muted"}`} />
                    {s.label}
                  </Link>
                </li>
              );
            })}
          </ul>
        </nav>

        <div className="mt-5 flex items-center gap-3 border-t border-nav-line pt-4 md:mt-auto">
          <span aria-hidden className="flex size-8 shrink-0 items-center justify-center rounded-full bg-nav-raised text-xs font-semibold text-white uppercase">
            {email?.[0] ?? ""}
          </span>
          <span className="min-w-0 flex-1 truncate text-[13px] text-nav-text" title={email}>
            {email ?? "\u00a0"}
          </span>
          <SignOutButton variant="nav" />
        </div>
      </div>
    </aside>
  );
}

function ProjectSwitcher({ projects, current }: { projects?: Project[]; current?: Project }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);

  // Close on outside click and on Escape.
  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => ref.current && !ref.current.contains(e.target as Node) && setOpen(false);
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  return (
    <div ref={ref} className="relative">
      <button
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        className="flex w-full items-center gap-3 rounded-lg border border-nav-line bg-nav-raised/50 px-2.5 py-2 text-left transition-colors hover:bg-nav-raised"
      >
        <ProjectAvatar name={current?.name} />
        <span className="min-w-0 flex-1">
          <span className="block text-[11px] text-nav-muted">Project</span>
          <span className="block truncate text-[14px] font-medium text-white" title={current?.name}>
            {current?.name ?? "\u00a0"}
          </span>
        </span>
        <ChevronsUpDown aria-hidden className="size-4 text-nav-muted" />
      </button>

      {open && (
        <div role="menu" className="absolute inset-x-0 top-full z-20 mt-1.5 overflow-hidden rounded-xl border border-nav-line bg-nav-raised p-1 shadow-raised">
          <ul className="max-h-64 overflow-y-auto">
            {projects?.map((p) => (
              <li key={p.id}>
                <Link
                  role="menuitem"
                  href={`/p/${p.id}/overview`}
                  onClick={() => setOpen(false)}
                  className="flex items-center gap-2.5 rounded-lg px-2 py-1.5 text-[14px] text-nav-text hover:bg-nav-line hover:text-white"
                >
                  <ProjectAvatar name={p.name} small />
                  <span className="min-w-0 flex-1 truncate">{p.name}</span>
                  {p.id === current?.id && <Check aria-hidden className="size-4 text-brand-glow" />}
                </Link>
              </li>
            ))}
          </ul>
          <div className="mt-1 border-t border-nav-line pt-1">
            <Link
              role="menuitem"
              href="/projects"
              onClick={() => setOpen(false)}
              className="flex items-center gap-2.5 rounded-lg px-2 py-1.5 text-[14px] text-nav-text hover:bg-nav-line hover:text-white"
            >
              <Plus aria-hidden className="size-4 text-nav-muted" />
              All projects
            </Link>
          </div>
        </div>
      )}
    </div>
  );
}

export function ProjectAvatar({ name, small = false }: { name?: string; small?: boolean }) {
  return (
    <span
      aria-hidden
      className={`flex shrink-0 items-center justify-center rounded-md bg-gradient-to-br from-brand to-brand-glow font-semibold text-white uppercase ${
        small ? "size-5 text-[10px]" : "size-8 text-[13px]"
      }`}
    >
      {name?.[0] ?? ""}
    </span>
  );
}
