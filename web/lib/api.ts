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
export type TelegramPage = components["schemas"]["TelegramRefreshPage"];
export type CollectionAttributes = components["schemas"]["CollectionAttributes"];
export type CollectionGrid = components["schemas"]["CollectionGrid"];
export type CollectionCard = components["schemas"]["CollectionCard"];
export type Coverage = components["schemas"]["Coverage"];
export type MediaHotlink = components["schemas"]["MediaHotlink"];
export type MediaResolveResult = components["schemas"]["MediaResolveResult"];
export type HistoryPage = components["schemas"]["HistoryPage"];
export type NameDetail = components["schemas"]["NameDetail"];
export type NamePage = components["schemas"]["NamePage"];
export type NamePurchase = components["schemas"]["NamePurchase"];
export type UnownedUsernames = components["schemas"]["UnownedUsernames"];
export type UnownedName = UnownedUsernames["results"][number];
export type UsernameSearch = components["schemas"]["UsernameSearch"];
// Fragment's answers name either a username or a +888 number.
type Named = { username?: string; number?: string };
export type FragmentName = Omit<UsernameSearch["results"][number], "username"> & Named;
export type NameSearch = Omit<UsernameSearch, "results"> & { results: FragmentName[] };
export type FragmentPage = Omit<components["schemas"]["FragmentUsername"], "username"> & Named;
export type FragmentEntry = components["schemas"]["FragmentEntry"];
export type FragmentWallet = components["schemas"]["FragmentWallet"];
export type FragmentGift = components["schemas"]["FragmentGift"];
export type ChainOwnership = components["schemas"]["ChainOwnership"];
export type ChainChange = components["schemas"]["ChainChange"];
export type ChainAccount = components["schemas"]["ChainAccount"];
export type SearchRequest = components["schemas"]["SearchRequest"];
export type SearchResult = components["schemas"]["SearchResult"];
export type BatchGetResult = components["schemas"]["BatchGetResult"];
export type FxResponse = components["schemas"]["FxResponse"];
export type Status = components["schemas"]["Status"];
export type Liveness = components["schemas"]["Liveness"];
export type Readiness = components["schemas"]["Readiness"];

export type ApiResult<T> =
  | { ok: true; data: T }
  | { ok: false; status: number }; // 404 = not found; 503/0 = unavailable

// The gateway item/listing payloads carry §13.5 freshness fields that the
// v0 OpenAPI schemas do not yet declare (is_stale/freshness on details;
// see services/api-gateway/items.go). Model them locally as an
// intersection so the UI can show stale flags honestly without editing
// the generated api-types file. Absent fields stay absent: the UI then
// renders no freshness claim instead of inventing one.
export type FreshnessField = {
  state: "fresh" | "delayed" | "stale" | "unavailable" | string;
  source?: string;
  age_ms?: number | null;
};
export type ListingDetailExt = components["schemas"]["ListingDetail"] & {
  freshness?: FreshnessField;
  is_stale?: boolean;
};
export type ItemDetailExt = Omit<ItemDetail, "listings"> & {
  listings: ListingDetailExt[];
  freshness?: FreshnessField;
  is_stale?: boolean;
};

async function getJSON<T>(path: string, tags: string[], body?: unknown): Promise<ApiResult<T>> {
  const headers = gatewayHeaders();
  if (body !== undefined) headers.set("Content-Type", "application/json");
  try {
    const res = await fetch(`${gatewayBase()}${path}`, {
      headers,
      method: body === undefined ? "GET" : "POST",
      body: body === undefined ? undefined : JSON.stringify(body),
      // Match the route's budget. Optional media/health never holds up
      // a primary data read; expensive search remains independently streamed.
      signal: AbortSignal.timeout(path.endsWith("/ownership") ? 21_000 : path.includes("media") ? 4_000 : path === "/v1/items:search" ? 22_000 : path.startsWith("/v1/collections?") || path.startsWith("/v1/items?") ? 16_000 : 7_000),
      redirect: "error",
      ...(body === undefined && !path.startsWith("/health/") && !path.startsWith("/v1/items") && !path.startsWith("/v1/collections") && !path.startsWith("/v1/usernames:search") && !path.startsWith("/v1/numbers:search") && !path.endsWith("/fragment") && path !== "/v1/status" && path !== "/v1/fx" ? { next: { tags, revalidate: 60 } } : { cache: "no-store" as const }),
    });
    if (res.status === 404) return { ok: false, status: 404 };
    if (!res.ok) return { ok: false, status: res.status };
    return { ok: true, data: (await res.json()) as T };
  } catch {
    return { ok: false, status: 0 };
  }
}

export function getCollections(limit = 200, cursor?: string, term = "", listed = false): Promise<ApiResult<CollectionPage>> {
  const query = new URLSearchParams({ limit: String(limit) });
  if (cursor) query.set("cursor", cursor);
  if (term) query.set("q", term);
  if (listed) query.set("listed", "true");
  return getJSON<CollectionPage>(`/v1/collections?${query}`, ["collections"]);
}

export function getCollectionGrid(listed: boolean): Promise<ApiResult<CollectionGrid>> {
  return getJSON<CollectionGrid>(`/v1/collections:grid${listed ? "?listed=true" : ""}`, ["collections"]);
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
  market?: string[];
  listed?: boolean;
  offers?: boolean;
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
  if (filters.market?.length) q.set("market", filters.market.join(","));
  if (filters.listed !== undefined) q.set("listed", String(filters.listed));
  if (filters.offers) q.set("offers", "true");
  return q.toString();
}

export function getItems(
  collectionId: string,
  filters: ItemFilters,
  limit = 100,
  cursor?: string,
): Promise<ApiResult<ItemPage>> {
  const qs = itemsQuery(collectionId, filters, limit);
  const path = cursor ? `/v1/items?${qs}&cursor=${encodeURIComponent(cursor)}` : `/v1/items?${qs}`;
  return getJSON<ItemPage>(path, [`collection:${collectionId}:items`]);
}

export function itemSummaryFromDetail(detail: ItemDetail): ItemSummary {
  return {
    slug: detail.slug,
    id: detail.id,
    num: detail.num,
    gift_id: detail.collection.gift_id,
    model: detail.attributes.model.name,
    pattern: detail.attributes.pattern.name,
    backdrop: detail.attributes.backdrop.name,
  };
}

export function getItem(slug: string): Promise<ApiResult<ItemDetailExt>> {
  return getJSON<ItemDetailExt>(`/v1/items/${encodeURIComponent(slug)}`, [`item:${slug}`]);
}

export function getItemMedia(slug: string): Promise<ApiResult<MediaHotlink>> {
  return getJSON<MediaHotlink>(`/v1/items/${encodeURIComponent(slug)}/media`, [
    `item:${slug}:media`,
  ]);
}

export function getCoverage(): Promise<ApiResult<Coverage>> {
  return getJSON<Coverage>("/v1/coverage", ["coverage"]);
}

export function resolveMedia(slugs: string[]): Promise<ApiResult<MediaResolveResult>> {
  return getJSON<MediaResolveResult>("/v1/media:resolve", [], { slugs });
}

export function getItemHistory(
  slug: string,
  cursor?: string,
  limit = 20,
): Promise<ApiResult<HistoryPage>> {
  const q = new URLSearchParams({ limit: String(limit) });
  if (cursor) q.set("cursor", cursor);
  return getJSON<HistoryPage>(`/v1/items/${encodeURIComponent(slug)}/history?${q}`, [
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

// Read on demand from Telegram; a 404 means it has nothing to show.
export function getNamePurchase(kind: "username" | "number", value: string): Promise<ApiResult<NamePurchase>> {
  const path = kind === "username" ? "/v1/usernames" : "/v1/numbers";
  return getJSON<NamePurchase>(`${path}/${encodeURIComponent(value)}/purchase`, [`purchase:${kind}:${value}`]);
}

// Names that are not NFTs exist only as answers to a search.
export function getUnownedUsernames(q: string): Promise<ApiResult<UnownedUsernames>> {
  return getJSON<UnownedUsernames>(`/v1/usernames:unowned?q=${encodeURIComponent(q)}`, [`unowned:${q}`]);
}

// Names in any state, as Fragment shows them: a search, or without q the names
// on auction, for sale or sold.
export function searchNames(kind: "username" | "number", q: string, status?: string): Promise<ApiResult<NameSearch>> {
  const params = new URLSearchParams();
  if (q) params.set("q", q);
  if (status) params.set("status", status);
  return getJSON<NameSearch>(`/v1/${kind}s:search?${params}`, []);
}

// One name's Fragment page: prices, bids, owners and offers with wallets.
export function getNamePage(kind: "username" | "number", value: string): Promise<ApiResult<FragmentPage>> {
  return getJSON<FragmentPage>(`/v1/${kind}s/${encodeURIComponent(value)}/fragment`, []);
}

// An on-chain gift's Fragment page: who holds the NFT and how it got there.
export function getItemFragment(slug: string): Promise<ApiResult<FragmentGift>> {
  return getJSON<FragmentGift>(`/v1/items/${encodeURIComponent(slug)}/fragment`, []);
}

// An on-chain gift's whole history from the TON blockchain.
export function getItemOwnership(slug: string): Promise<ApiResult<ChainOwnership>> {
  return getJSON<ChainOwnership>(`/v1/items/${encodeURIComponent(slug)}/ownership`, []);
}

// --- Search, batch lookup, FX and meta (previously unexposed in the UI) ---

export type SearchSortField =
  | "num"
  | "listing.price.stars"
  | "listing.price.gram"
  | "listing.price.usd";

export type SearchParams = {
  collection?: string[];
  model?: string[];
  pattern?: string[];
  backdrop?: string[];
  market?: string[];
  listed?: boolean;
  currency?: "STARS" | "GRAM";
  numMin?: number;
  numMax?: number;
  sortField?: SearchSortField;
  sortDir?: "asc" | "desc";
  cursor?: string;
  limit?: number;
  // 0 omits facet requests entirely (degraded retry path: facet scans
  // are the most expensive part of a search under DB load).
  facetsLimit?: number;
};

function inClause(field: string, values: string[]): Record<string, unknown> {
  return values.length === 1 ? { [field]: { eq: values[0] } } : { [field]: { in: values } };
}

export function buildSearchRequest(p: SearchParams): SearchRequest {
  const and: Record<string, unknown>[] = [];
  if (p.collection?.length) and.push(inClause("collection", p.collection));
  if (p.model?.length) and.push(inClause("model", p.model));
  if (p.pattern?.length) and.push(inClause("pattern", p.pattern));
  if (p.backdrop?.length) and.push(inClause("backdrop", p.backdrop));
  if (p.market?.length) and.push(inClause("market", p.market));
  if (p.listed !== undefined) and.push({ listed: { eq: p.listed } });
  if (p.currency) and.push({ "listing.currency": { eq: p.currency } });
  if (p.numMin !== undefined && p.numMax !== undefined) {
    and.push({ num: { between: [p.numMin, p.numMax] } });
  } else if (p.numMin !== undefined) {
    and.push({ num: { gte: p.numMin } });
  } else if (p.numMax !== undefined) {
    and.push({ num: { lte: p.numMax } });
  }
  const body: Record<string, unknown> = {
    offers: true,
    page: { limit: p.limit ?? 60, ...(p.cursor ? { cursor: p.cursor } : {}) },
  };
  if (p.facetsLimit !== 0) {
    const facetLimit = p.facetsLimit ?? 25;
    body.facets = [
      { field: "collection", limit: facetLimit },
      { field: "model", limit: facetLimit },
      { field: "pattern", limit: facetLimit },
      { field: "backdrop", limit: facetLimit },
      { field: "market", limit: facetLimit },
    ];
  }
  if (and.length) body.where = and.length === 1 ? and[0] : { and };
  if (p.sortField) body.sort = [{ field: p.sortField, dir: p.sortDir ?? "asc" }];
  return body as SearchRequest;
}

export function searchItems(p: SearchParams): Promise<ApiResult<SearchResult>> {
  return getJSON<SearchResult>("/v1/items:search", [], buildSearchRequest(p));
}

export function batchGetItems(slugs: string[]): Promise<ApiResult<BatchGetResult>> {
  // The API accepts up to 500 slugs; the UI caps earlier (see /lookup).
  return getJSON<BatchGetResult>("/v1/items:batchGet", [], { slugs: slugs.slice(0, 500) });
}

export function getFx(): Promise<ApiResult<FxResponse>> {
  return getJSON<FxResponse>("/v1/fx", ["fx"]);
}

export function getStatus(): Promise<ApiResult<Status>> {
  return getJSON<Status>("/v1/status", ["status"]);
}

export function getLiveness(): Promise<ApiResult<Liveness>> {
  return getJSON<Liveness>("/health/live", ["liveness"]);
}

export function getReadiness(): Promise<ApiResult<Readiness>> {
  return getJSON<Readiness>("/health/ready", ["readiness"]);
}

export type OpenAPIDocument = {
  openapi?: string;
  info?: { title?: string; version?: string; description?: string };
  paths?: Record<
    string,
    Record<string, { summary?: string; description?: string; operationId?: string } | undefined>
  >;
};

// Raw schema for the developer page. Fetched server-side from the same
// gateway document the API serves (single source of truth, no copy in
// the web bundle). Returns null when unavailable so the page can say so.
export async function getOpenAPISchema(): Promise<OpenAPIDocument | null> {
  try {
    const res = await fetch(`${gatewayBase()}/v1/schema`, {
      headers: gatewayHeaders(),
      signal: AbortSignal.timeout(10_000),
      redirect: "error",
      next: { tags: ["schema"], revalidate: 300 },
    });
    if (!res.ok) return null;
    return (await res.json()) as OpenAPIDocument;
  } catch {
    return null;
  }
}

export const collectionPageSize = 24;

export function collectionFilters(params: Pick<URLSearchParams, "get">) {
  const telegram = params.get("market") === "telegram";
  const listed = params.get("listed");
  return {
    model: parseListParam(params.get("model") ?? undefined),
    pattern: parseListParam(params.get("pattern") ?? undefined),
    backdrop: parseListParam(params.get("backdrop") ?? undefined),
    listed: telegram || listed === "true" ? true : listed === "false" ? false : undefined,
    market: telegram ? ["telegram"] : undefined,
    offers: true,
  };
}
