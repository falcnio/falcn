import type { components } from "./api-types";
import { gatewayBase, gatewayHeaders } from "./gateway";

// Server-side public-API client (ADR 0041): RSC fetches hit the Go
// gateway directly; browser islands use the bounded /backend proxy.
// No DB access, no web-only fields, no key in the browser —
// an optional server-only API key stays in LOCHIN_API_KEY (never
// NEXT_PUBLIC_*).
export type CollectionDetail = components["schemas"]["CollectionDetail"];
export type CollectionPage = components["schemas"]["CollectionPage"];
export type ItemDetail = components["schemas"]["ItemDetail"];
export type ItemPage = components["schemas"]["ItemPage"];
export type ItemSummary = components["schemas"]["ItemSummary"];
export type CollectionAttributes = components["schemas"]["CollectionAttributes"];
export type Coverage = components["schemas"]["Coverage"];
export type MediaHotlink = components["schemas"]["MediaHotlink"];
export type MediaResolveResult = components["schemas"]["MediaResolveResult"];
export type HistoryPage = components["schemas"]["HistoryPage"];
export type NameDetail = components["schemas"]["NameDetail"];
export type NamePage = components["schemas"]["NamePage"];

export type ApiResult<T> =
  | { ok: true; data: T }
  | { ok: false; status: number }; // 404 = not found; 503/0 = unavailable

async function getJSON<T>(path: string, tags: string[], body?: unknown): Promise<ApiResult<T>> {
  const headers = gatewayHeaders();
  if (body !== undefined) headers.set("Content-Type", "application/json");
  try {
    const res = await fetch(`${gatewayBase()}${path}`, {
      headers,
      method: body === undefined ? "GET" : "POST",
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: AbortSignal.timeout(10_000),
      redirect: "error",
      ...(body === undefined ? { next: { tags, revalidate: 60 } } : { cache: "no-store" as const }),
    });
    if (res.status === 404) return { ok: false, status: 404 };
    if (!res.ok) return { ok: false, status: res.status };
    return { ok: true, data: (await res.json()) as T };
  } catch {
    return { ok: false, status: 0 };
  }
}

export function getCollections(limit = 200, cursor?: string): Promise<ApiResult<CollectionPage>> {
  const query = new URLSearchParams({ limit: String(limit) });
  if (cursor) query.set("cursor", cursor);
  return getJSON<CollectionPage>(`/v1/collections?${query}`, ["collections"]);
}

export function getCollection(id: string): Promise<ApiResult<CollectionDetail>> {
  return getJSON<CollectionDetail>(
    `/v1/collections/${encodeURIComponent(id)}`,
    [`collection:${id}`],
  );
}

export function getCollectionAttributes(
  id: string,
): Promise<ApiResult<CollectionAttributes>> {
  return getJSON<CollectionAttributes>(
    `/v1/collections/${encodeURIComponent(id)}/attributes`,
    [`collection:${id}:attributes`],
  );
}

export type ItemFilters = {
  model?: string[];
  pattern?: string[];
  backdrop?: string[];
  listed?: boolean;
};

export function parseListParam(raw: string | string[] | undefined): string[] {
  if (!raw) return [];
  const value = Array.isArray(raw) ? raw.join(",") : raw;
  return value
    .split(",")
    .map((v) => v.trim())
    .filter((v) => v.length > 0);
}

export function itemsQuery(collectionId: string, filters: ItemFilters, limit = 100): string {
  const q = new URLSearchParams({ collection: collectionId, limit: String(limit) });
  if (filters.model?.length) q.set("model", filters.model.join(","));
  if (filters.pattern?.length) q.set("pattern", filters.pattern.join(","));
  if (filters.backdrop?.length) q.set("backdrop", filters.backdrop.join(","));
  if (filters.listed !== undefined) q.set("listed", String(filters.listed));
  return q.toString();
}

export function getItems(
  collectionId: string,
  filters: ItemFilters,
  limit = 100,
): Promise<ApiResult<ItemPage>> {
  return getJSON<ItemPage>(`/v1/items?${itemsQuery(collectionId, filters, limit)}`, [
    `collection:${collectionId}:items`,
  ]);
}

export function getItem(slug: string): Promise<ApiResult<ItemDetail>> {
  return getJSON<ItemDetail>(`/v1/items/${encodeURIComponent(slug)}`, [`item:${slug}`]);
}

export function getCoverage(): Promise<ApiResult<Coverage>> {
  return getJSON<Coverage>("/v1/coverage", ["coverage"]);
}

export function resolveMedia(slugs: string[]): Promise<ApiResult<MediaResolveResult>> {
  return getJSON<MediaResolveResult>("/v1/media:resolve", [], { slugs });
}

export function getItemHistory(slug: string): Promise<ApiResult<HistoryPage>> {
  return getJSON<HistoryPage>(`/v1/items/${encodeURIComponent(slug)}/history?limit=20`, [
    `item:${slug}`,
  ]);
}

export function getNames(
  kind: "username" | "number",
  opts: { state?: string; limit?: number; cursor?: string } = {},
): Promise<ApiResult<NamePage>> {
  const path = kind === "username" ? "/v1/usernames" : "/v1/numbers";
  const q = new URLSearchParams({ limit: String(opts.limit ?? 50) });
  if (opts.state) q.set("state", opts.state);
  if (opts.cursor) q.set("cursor", opts.cursor);
  return getJSON<NamePage>(`${path}?${q}`, [`names:${kind}`]);
}

export function getName(kind: "username" | "number", value: string): Promise<ApiResult<NameDetail>> {
  const path = kind === "username" ? "/v1/usernames" : "/v1/numbers";
  return getJSON<NameDetail>(`${path}/${encodeURIComponent(value)}`, [`name:${kind}:${value}`]);
}
