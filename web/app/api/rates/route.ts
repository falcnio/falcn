import { getFx } from "@/lib/api";

export const dynamic = "force-dynamic";

// Share the same snapshot (including an in-flight read) across visitors.
// Only the public rates are returned, never the server gateway credentials.
let snapshot: ReturnType<typeof getFx> | undefined;
let nextRead = 0;

export async function GET() {
  if (!snapshot || Date.now() >= nextRead) {
    nextRead = Infinity;
    snapshot = getFx().finally(() => { nextRead = Date.now() + 1000; });
  }
  const result = await snapshot;
  const headers = { "Cache-Control": "no-store" };
  return result.ok
    ? Response.json(result.data, { headers })
    : Response.json({ detail: "Exchange rates unavailable." }, { status: 503, headers });
}
