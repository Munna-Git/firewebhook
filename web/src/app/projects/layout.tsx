import { redirect } from "next/navigation";
import { getSessionToken } from "@/lib/session";

export default async function ProjectsLayout({ children }: { children: React.ReactNode }) {
  if (!(await getSessionToken())) redirect("/login?next=/projects");
  return children;
}
