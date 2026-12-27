import { revalidateTag } from "next/cache";
import { NextResponse } from "next/server";

// On-demand ISR webhook (ADR 0041): the projector/gateway will call
// this when a slug or collection changes so pages revalidate by tag
// instead of waiting out the 60 s window. Shared-secret header only;
// the secret is server-side env, never NEXT_PUBLIC_*.
export async function POST(req: Request) {
  const secret = process.env.REVALIDATE_SECRET;
  if (!secret) {
    return NextResponse.json({ error: "not_configured" }, { status: 503 });
  }
  if (req.headers.get("x-revalidate-secret") !== secret) {
    return NextResponse.json({ error: "unauthorized" }, { status: 401 });
  }
  let body: { slug?: string; collection?: string };
  try {
    body = (await req.json()) as typeof body;
  } catch {
    return NextResponse.json({ error: "invalid_json" }, { status: 400 });
  }
  const tags: string[] = [];
  if (body.slug) tags.push(`item:${body.slug}`);
  if (body.collection) {
    tags.push(`collection:${body.collection}`, `collection:${body.collection}:items`);
  }
  if (!tags.length) {
    return NextResponse.json({ error: "nothing_to_revalidate" }, { status: 400 });
  }
  for (const tag of tags) revalidateTag(tag, "max");
  return NextResponse.json({ revalidated: tags });
}
