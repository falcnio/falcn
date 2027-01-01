import { NextRequest } from "next/server";
import { gatewayBase, gatewayHeaders } from "@/lib/gateway";
import { getSession } from "@/auth";

export const dynamic = "force-dynamic";

type Context = { params: Promise<{ path: string[] }> };

const SLUG = /^[A-Za-z][A-Za-z0-9]*-[0-9]+$/;
const SAFE_SEGMENT = /^[A-Za-z0-9._:-]+$/;

// Bounded browser proxy. Only read endpoints the web UI needs are
// forwarded (plan §11 API-first, ADR 0041 key-in-server-only): item
// pages, collection originals, batch search/lookup, single-item media/history, FX and the
// public schema document. Everything else — including /metrics —
// stays 404 here and must be reached on a private network.
function allowed(method: string, segments: string[]): boolean {
  const path = segments.join("/");
  if (method === "GET") {
    if (
      path === "v1/items" ||
      path === "v1/collections" ||
      path === "v1/collections:grid" ||
      /^v1\/collections\/[A-Za-z0-9-]+$/.test(path) ||
      /^v1\/collections\/[A-Za-z0-9-]+\/original$/.test(path) ||
      path === "v1/fx" ||
      path === "v1/schema"
    ) {
      return true;
    }
    if (
      segments.length === 4 &&
      segments[0] === "v1" &&
      segments[1] === "items" &&
      SLUG.test(segments[2]) &&
      (segments[3] === "media" || segments[3] === "history")
    ) {
      return true;
    }
    return false;
  }
  if (method === "POST") {
    return (
      path === "v1/media:resolve" ||
      path === "v1/items:refreshTelegram" ||
      path === "v1/items:search" ||
      path === "v1/items:prices" ||
      path === "v1/items:batchGet"
    );
  }
  return false;
}

async function forward(request: NextRequest, context: Context): Promise<Response> {
  const segments = (await context.params).path;
  if (!segments.every((s) => SAFE_SEGMENT.test(s)) || !allowed(request.method, segments)) {
    return Response.json({ detail: "Not found." }, { status: 404 });
  }
  if (!(await getSession())?.user) {
    return Response.json({ detail: "Sign in with GitHub to access the workspace.", code: "UNAUTHENTICATED" }, {
      status: 401, headers: { "Cache-Control": "private, no-store", Vary: "Cookie" },
    });
  }
  const path = segments.join("/");
  if (path === "v1/items:refreshTelegram" &&
      (request.headers.get("sec-fetch-site") === "cross-site" || !request.headers.get("content-type")?.startsWith("application/json"))) {
    return Response.json({ detail: "Expected a same-site JSON request." }, { status: 400 });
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
      signal: AbortSignal.any([request.signal, AbortSignal.timeout(path === "v1/items:search" ? 22_000 : path.includes("media") ? 4_000 : 16_000)]),
      redirect: "error",
    });
    const outgoing = new Headers({ "Cache-Control": "private, no-store", Vary: "Cookie" });
    for (const name of ["content-type", "falcn-index-seq", "falcn-index-lag-ms", "retry-after"]) {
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
