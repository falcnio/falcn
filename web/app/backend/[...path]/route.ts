import { NextRequest } from "next/server";
import { gatewayBase, gatewayHeaders } from "@/lib/gateway";

export const dynamic = "force-dynamic";

type Context = { params: Promise<{ path: string[] }> };

async function forward(request: NextRequest, context: Context): Promise<Response> {
  const path = (await context.params).path.join("/");
  if (!((request.method === "GET" && path === "v1/items") ||
        (request.method === "POST" && path === "v1/media:resolve"))) {
    return Response.json({ detail: "Not found." }, { status: 404 });
  }

  const headers = gatewayHeaders();
  let body: Uint8Array | undefined;
  if (request.method === "POST") {
    const reader = request.body?.getReader();
    const chunks: Uint8Array[] = [];
    let length = 0;
    while (reader) {
      const chunk = await reader.read();
      if (chunk.done) break;
      length += chunk.value.length;
      if (length > 65_536) {
        await reader.cancel();
        return Response.json({ detail: "Request too large." }, { status: 413 });
      }
      chunks.push(chunk.value);
    }
    body = new Uint8Array(length);
    let offset = 0;
    for (const chunk of chunks) {
      body.set(chunk, offset);
      offset += chunk.length;
    }
    headers.set("Content-Type", "application/json");
  }

  try {
    const upstream = await fetch(`${gatewayBase()}/${path}${request.nextUrl.search}`, {
      method: request.method,
      headers,
      body: body as BodyInit | undefined,
      cache: "no-store",
      signal: AbortSignal.any([request.signal, AbortSignal.timeout(10_000)]),
      redirect: "error",
    });
    const outgoing = new Headers({ "Cache-Control": "no-store" });
    for (const name of ["content-type", "lochin-index-seq", "lochin-index-lag-ms", "retry-after"]) {
      const value = upstream.headers.get(name);
      if (value) outgoing.set(name, value);
    }
    return new Response(upstream.body, { status: upstream.status, headers: outgoing });
  } catch {
    return Response.json({ detail: "Data is unavailable. Please try again." }, { status: 503 });
  }
}

export const GET = forward;
export const POST = forward;
