import type { NextRequest } from "next/server";
import { authenticate } from "@/lib/auth-route";

export async function POST(req: NextRequest) {
  return authenticate(req, "/v1/auth/signup");
}
