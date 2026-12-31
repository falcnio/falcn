import { type NextRequest } from "next/server";
import { gatewayBase } from "@/lib/gateway";

// The public API address. It forwards a caller's own key and never adds the
// server's; the gateway decides what that key may do and how often.
export const dynamic = "force-dynamic";

const SEGMENT = /^[A-Za-z0-9._:-]+$/;
// Art files are open, so pages and players can load them without a key.
// A model's name may hold spaces and apostrophes, so it is encoded, not matched.
const ART = /^media\/(files\/[0-9]+\.[a-z]+|gifts\/[0-9]+\/[a-z]+|traits\/[0-9]+\/(model|pattern)\/[^/]+\/[a-z]+)$/;
const cors = {
  "Access-Control-Allow-Origin": "*",
  "Access-Control-Allow-Headers": "X-API-Key, Authorization, Content-Type",
  "Access-Control-Allow-Methods": "GET, HEAD, POST, OPTIONS",
  "Access-Control-Expose-Headers": "Retry-After, Falcn-Quota-Limit, Falcn-Quota-Remaining, Falcn-Request-Id",
};

function problem(status: number, code: string, detail: string): Response {
  return new Response(JSON.stringify({ status, code, detail }), { status, headers: { ...cors, "Content-Type": "application/problem+json", "Cache-Control": "no-store" } });
}

async function forward(request: NextRequest, context: { params: Promise<{ path: string[] }> }): Promise<Response> {
  const segments = (await context.params).path;
  const art = request.method !== "POST" && ART.test(segments.join("/")) && segments.every((s) => s !== "." && s !== "..");
  if (!art && (segments[0] === "account" || !segments.every((s) => s !== "." && s !== ".." && SEGMENT.test(s)))) {
    return problem(404, "NOT_FOUND", "No such endpoint.");
  }
  const key = request.headers.get("x-api-key") ?? request.headers.get("authorization")?.replace(/^Bearer /i, "") ?? "";
  // Only user keys are accepted here, so the server's own key cannot be used from outside.
  if (!art && !/^falcn_[A-Za-z0-9_-]{20,120}$/.test(key)) {
    return problem(401, "UNAUTHORIZED", "Send your API key in the X-API-Key header. Make one on your account page.");
  }
  const headers = new Headers({ Accept: "application/json" });
  if (!art) headers.set("X-API-Key", key);
  let body: ArrayBuffer | undefined;
  if (request.method === "POST") {
    if (Number(request.headers.get("content-length") ?? 0) > 65_536) return problem(413, "TOO_LARGE", "The request body is too large.");
    body = await request.arrayBuffer();
    if (body.byteLength > 65_536) return problem(413, "TOO_LARGE", "The request body is too large.");
    headers.set("Content-Type", "application/json");
  }
  try {
    const upstream = await fetch(`${gatewayBase()}/v1/${art ? segments.map(encodeURIComponent).join("/") : segments.join("/")}${request.nextUrl.search}`, {
      method: request.method, headers, body, cache: "no-store", redirect: "error",
      signal: AbortSignal.any([request.signal, AbortSignal.timeout(25_000)]),
    });
    const outgoing = new Headers({ ...cors, "Cache-Control": "no-store" });
    for (const name of ["content-type", "retry-after", "falcn-request-id", "falcn-index-seq", "falcn-quota-limit", "falcn-quota-remaining"]) {
      const value = upstream.headers.get(name);
      if (value) outgoing.set(name, value);
    }
    const cache = art && upstream.ok ? upstream.headers.get("cache-control") : null;
    if (cache) outgoing.set("Cache-Control", cache);
    return new Response(upstream.body, { status: upstream.status, headers: outgoing });
  } catch {
    return problem(503, "SOURCE_UNAVAILABLE", "The API could not answer. Try again.");
  }
}

export const GET = forward;
export const HEAD = forward;
export const POST = forward;
export function OPTIONS(): Response {
  return new Response(null, { status: 204, headers: cors });
}
