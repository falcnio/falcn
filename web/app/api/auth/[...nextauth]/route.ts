import { handlers } from "@/auth";
import { authConfigured } from "@/lib/auth-settings";

export const dynamic = "force-dynamic";
const unavailable = () => Response.json({ detail: "GitHub sign-in is not configured yet." }, { status: 503, headers: { "Cache-Control": "no-store" } });
export const GET: typeof handlers.GET = async (...args) => authConfigured() ? handlers.GET(...args) : unavailable();
export const POST: typeof handlers.POST = async (...args) => authConfigured() ? handlers.POST(...args) : unavailable();
