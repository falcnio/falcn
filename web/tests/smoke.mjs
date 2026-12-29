// Small offline MVP smoke. Run after npm run build; --serve keeps the
// synthetic preview open for a browser check. No real sources or database.
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { spawn } from "node:child_process";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../", import.meta.url));
const key = "synthetic-mvp-smoke-key";
const at = "2026-12-12T12:00:00Z";
const port = Number(process.env.MVP_SMOKE_PORT ?? 3100);
const base = `http://127.0.0.1:${port}`;
const keep = process.argv.includes("--serve");
const collections = Array.from({ length: 151 }, (_, i) => ({
  id: `gift-${i + 1}`, gift_id: String(i + 1), title: i === 0 ? "Fixture Bloom" : `Sample Collection ${i + 1}`,
  slug_prefix: i === 0 ? "FixtureBloom" : null, issued: null, total: null, ton_collection: null,
  listed_count: i === 0 ? 205 : 0, floors: i === 0 ? [{ market: "telegram", price: { currency: "STARS", amount: "140000" } }] : [],
}));
const items = Array.from({ length: 205 }, (_, i) => ({ slug: `FixtureBloom-${i + 1}`, id: i + 1,
  num: i + 1, gift_id: "1", model: i % 2 ? "Model B" : "Model A", pattern: "Stars", backdrop: "Blue" }));
const attribute = (name) => ({ name, rarity: { permille: 100, tier: null } });
let failCursor = false;
let child;
let output = "";
let authenticatedRequests = 0;

function stop() { child?.kill(); fixture.close(); }
const fixture = createServer(async (req, res) => {
  const url = new URL(req.url, "http://fixture");
  const send = (body, status = 200) => { res.writeHead(status, { "Content-Type": "application/json" }); res.end(JSON.stringify(body)); };
  if (url.pathname === "/__stop" && req.method === "POST") { send({ stopped: true }); setTimeout(stop, 30); return; }
  if (url.pathname === "/__fail-cursor" && req.method === "POST") { failCursor = true; send({ ready: true }); return; }
  if (url.pathname === "/poster.svg") { res.writeHead(200, { "Content-Type": "image/svg+xml" }); res.end('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 200"><rect width="200" height="200" rx="28" fill="#cbdcff"/><rect x="55" y="75" width="90" height="80" rx="9" fill="#5575dd"/><path d="M100 75V155M55 100H145" stroke="#fff" stroke-width="8"/></svg>'); return; }
  if (req.headers["x-api-key"] !== key) { send({ detail: "API key required" }, 401); return; }
  authenticatedRequests++;
  const media = { status: "hotlink", poster_url: `http://127.0.0.1:${fixture.address().port}/poster.svg`, lottie_url: "", credit: "Synthetic fixture" };
  if (url.pathname === "/v1/collections") return send({ collections, next_cursor: null });
  if (url.pathname.endsWith("/attributes")) return send({ collection_id: "gift-1", attributes: ["Model A", "Model B"].map((name) => ({
    ...attribute(name), kind: "model", item_count: name === "Model A" ? 103 : 102, listed_count: 100, floors: collections[0].floors,
  })) });
  if (url.pathname === "/v1/collections/gift-1") return send(collections[0]);
  if (url.pathname === "/v1/items") {
    if (url.searchParams.has("cursor") && failCursor) { failCursor = false; return send({ detail: "Synthetic retry" }, 503); }
    const selected = items.filter((item) => !url.searchParams.has("model") || item.model === url.searchParams.get("model"));
    const offset = Number(url.searchParams.get("cursor") ?? 0);
    const limit = Number(url.searchParams.get("limit") ?? 100);
    return send({ items: selected.slice(offset, offset + limit), next_cursor: offset + limit < selected.length ? String(offset + limit) : null });
  }
  if (url.pathname === "/v1/media:resolve") {
    let text = ""; for await (const chunk of req) text += chunk;
    const { slugs } = JSON.parse(text);
    return send({ requested: slugs.length, found: slugs.length, entries: slugs.map((slug) => ({ slug, media })) });
  }
  if (url.pathname.endsWith("/history")) return send({ slug: "FixtureBloom-1", next_cursor: null, events: [{ seq: 1,
    event_id: "1".repeat(64), event_type: "item.minted", event_time: at, ingested_at: at, source: "telegram", finality: "final", payload: {} }] });
  if (url.pathname.startsWith("/v1/items/") && url.pathname.endsWith("/media")) return send(media);
  if (url.pathname.startsWith("/v1/items/")) return send({ ...items[0], asset_type: "gift", collection: collections[0],
    attributes: { model: attribute("Model A"), pattern: attribute("Stars"), backdrop: attribute("Blue") },
    owner: { kind: "hidden", wallet: null }, state: "in_telegram", nft_address: null, flags: {}, media,
    listings: [{ market: "telegram", price: { currency: "GRAM", amount: "1234.123456789" }, listed_at: at, price_changed_at: at }],
    offer_min_stars: null, seq: 1, checked_at: at, updated_at: at });
  if (url.pathname === "/v1/coverage") return send({ as_of: at, totals: { collections: 151, issued: null, known: null, coverage_ratio: null, gap_count: null }, collections: [] });
  if (url.pathname === "/v1/fx") return send({ ticks: [{ currency: "GRAM", usd_micro_per_major_unit: "12000000", observed_at: at, source: "fixture", usd_stale: false }], generated_at: at });
  if (url.pathname === "/v1/status") return send({ status: "ok", mode: "foundation", version: "smoke", as_of: at, features: { coverage: true, live_ingestion: false, search: true, media_mirroring: false } });
  if (url.pathname === "/health/live") return send({ status: "ok" });
  if (url.pathname === "/health/ready") return send({ status: "ready" });
  if (url.pathname === "/v1/schema") return send({ openapi: "3.1.0", info: { title: "Falcn API", version: "smoke" }, paths: {
    "/v1/collections": { get: { summary: "List collections" } },
    "/v1/items:search": { post: { summary: "Search items" } },
    "/v1/items:batchGet": { post: { summary: "Batch get items" } },
    "/v1/fx": { get: { summary: "Latest FX ticks" } },
    "/v1/status": { get: { summary: "Service status" } },
  } });
  const fixtureName = (kind, value) => ({ kind, value, state: "for_sale", nft_address: null, owner_wallet: "EQfixturewallet", price: { currency: "GRAM", amount: "100" }, auction_ends_at: null, seq: 1, updated_at: at });
  if (url.pathname === "/v1/usernames") return send({ names: [fixtureName("username", "fixtureuser")], next_cursor: null });
  if (url.pathname.startsWith("/v1/usernames/")) return send(fixtureName("username", url.pathname.slice("/v1/usernames/".length)));
  if (url.pathname === "/v1/numbers") return send({ names: [fixtureName("number", "88800001314")], next_cursor: null });
  if (url.pathname.startsWith("/v1/numbers/")) return send(fixtureName("number", url.pathname.slice("/v1/numbers/".length)));
  if (url.pathname === "/v1/items:search" && req.method === "POST") {
    let text = ""; for await (const chunk of req) text += chunk;
    const body = text ? JSON.parse(text) : {};
    const limit = body.page?.limit ?? 60;
    return send({ items: items.slice(0, limit), total: items.length, facets: [{ field: "model", values: [{ value: "Model A", count: 103, floors: [] }] }], next_cursor: null });
  }
  if (url.pathname === "/v1/items:batchGet" && req.method === "POST") {
    let text = ""; for await (const chunk of req) text += chunk;
    const { slugs } = JSON.parse(text);
    const detailFor = (item) => ({ ...item, asset_type: "gift", collection: collections[0],
      attributes: { model: attribute(item.model), pattern: attribute(item.pattern), backdrop: attribute(item.backdrop) },
      owner: { kind: "hidden", wallet: null }, state: "in_telegram", nft_address: null, flags: {}, media,
      listings: [], offer_min_stars: null, seq: 1, checked_at: at, updated_at: at });
    const entries = slugs.map((slug) => { const found = items.find((i) => i.slug === slug); return { slug, item: found ? detailFor(found) : null }; });
    return send({ requested: slugs.length, found: entries.filter((e) => e.item).length, entries });
  }
  if (url.pathname.startsWith("/v1/items/") && url.pathname.endsWith("/media")) return send(media);
  send({ detail: "Not found" }, 404);
});

await new Promise((resolve) => fixture.listen(0, "127.0.0.1", resolve));
const api = `http://127.0.0.1:${fixture.address().port}`;
child = spawn(process.execPath, ["node_modules/next/dist/bin/next", "start", "-H", "127.0.0.1", "-p", String(port)], {
  cwd: root, env: { ...process.env, LOCHIN_API_URL: api, LOCHIN_API_KEY: key }, stdio: ["ignore", "pipe", "pipe"],
});
for (const stream of [child.stdout, child.stderr]) stream.on("data", (data) => { output = (output + data).slice(-6000); });
process.on("SIGINT", stop);
process.on("SIGTERM", stop);

try {
  let ready = false;
  for (let i = 0; i < 100; i++) {
    try { if ((await fetch(base, { signal: AbortSignal.timeout(2000) })).ok) { ready = true; break; } } catch {}
    if (child.exitCode !== null) break;
    await new Promise((resolve) => setTimeout(resolve, 200));
  }
  assert(ready, output);
  const home = await (await fetch(base)).text();
  assert(home.includes("Sample Collection 151"), "catalog beyond first 50");
  assert(!home.includes(key), "SSR key must not reach HTML");
  const search = await (await fetch(`${base}/?q=Fixture`)).text();
  assert(search.includes("Fixture Bloom") && !search.includes("Sample Collection 151"), "collection search");
  const collection = await (await fetch(`${base}/collections/gift-1`)).text();
  assert(collection.includes("poster.svg") && collection.includes("Load more"), "gallery and cursor button");
  const filtered = await (await fetch(`${base}/collections/gift-1?model=Model%20A`)).text();
  assert(filtered.includes("FixtureBloom-1") && !filtered.includes('href="/items/FixtureBloom-2"'), "model filter");
  const item = await (await fetch(`${base}/items/FixtureBloom-1`)).text();
  assert(item.includes("1,234.123456789 GRAM") && item.includes("Item observed"), "exact decimal money and activity");
  const next = await fetch(`${base}/backend/v1/items?collection=gift-1&limit=100&cursor=100`);
  assert.equal(next.status, 200, "authenticated browser pagination");
  assert.equal((await next.json()).items.length, 100);
  const posters = await fetch(`${base}/backend/v1/media:resolve`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ slugs: ["FixtureBloom-101"] }) });
  assert.equal(posters.status, 200, "authenticated media batch");
  assert.equal((await fetch(`${base}/backend/metrics`)).status, 404, "proxy is bounded");
  assert.equal((await fetch(`${base}/backend/v1/media:resolve`, { method: "POST", body: "x".repeat(65537) })).status, 413, "bounded request body");
  const searchPage = await (await fetch(`${base}/search`)).text();
  assert(searchPage.includes("FixtureBloom-1") && searchPage.includes("exact total"), "search page (items:search + facets)");
  const statusPage = await (await fetch(`${base}/status`)).text();
  assert(statusPage.includes("foundation") && statusPage.includes("$12"), "status page (status/fx/coverage)");
  const developersPage = await (await fetch(`${base}/developers`)).text();
  assert(developersPage.includes("/v1/items:search"), "developers page (OpenAPI schema)");
  const lookupPage = await (await fetch(`${base}/lookup?slugs=FixtureBloom-1,Nope-9`)).text();
  assert(lookupPage.includes("FixtureBloom-1") && lookupPage.includes("Nope-9"), "lookup page (batchGet found/missing)");
  const comparePage = await (await fetch(`${base}/compare?slugs=FixtureBloom-1,FixtureBloom-2`)).text();
  assert(comparePage.includes("FixtureBloom-2"), "compare page (batchGet up to 4)");
  const usernameDetail = await (await fetch(`${base}/usernames/fixtureuser`)).text();
  assert(usernameDetail.includes("@fixtureuser"), "username detail page");
  const numberDetail = await (await fetch(`${base}/numbers/88800001314`)).text();
  assert(numberDetail.includes("+888 0000 1314"), "number detail page");
  const proxiedSearch = await fetch(`${base}/backend/v1/items:search`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ page: { limit: 2 } }) });
  assert.equal(proxiedSearch.status, 200, "proxied items:search");
  const proxiedBatch = await fetch(`${base}/backend/v1/items:batchGet`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ slugs: ["FixtureBloom-1"] }) });
  assert.equal(proxiedBatch.status, 200, "proxied items:batchGet");
  assert.equal((await proxiedBatch.json()).found, 1);
  assert.equal((await fetch(`${base}/backend/v1/collections?limit=5`)).status, 200, "proxied collections (client select)");
  assert.equal((await fetch(`${base}/backend/v1/fx`)).status, 200, "proxied fx");
  assert.equal((await fetch(`${base}/backend/v1/schema`)).status, 200, "proxied schema");
  assert.equal((await fetch(`${base}/backend/v1/items/FixtureBloom-1/media`)).status, 200, "proxied item media");
  assert.equal((await fetch(`${base}/backend/v1/items/FixtureBloom-1/history`)).status, 200, "proxied item history");
  assert(authenticatedRequests > 0);
  console.log("PASS: catalog search, filters, posters, activity, exact money, keyed pagination/media, proxy bounds, search/status/developers/lookup/compare/name-detail pages");
  if (keep) console.log(`SYNTHETIC PREVIEW ${base} ; fixture controls ${api}`);
} catch (error) { console.error(error); stop(); process.exitCode = 1; }
finally { if (!keep) stop(); }
