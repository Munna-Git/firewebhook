import { NextResponse, type NextRequest } from "next/server";
import { clearSessionCookie, isSameOrigin, jsonError } from "@/lib/session";

export async function POST(req: NextRequest) {
  if (!isSameOrigin(req)) return jsonError(403, "forbidden", "Cross-site request refused.");
  const res = new NextResponse(null, { status: 204 });
  clearSessionCookie(res);
  return res;
}
