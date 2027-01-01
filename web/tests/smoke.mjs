// Small offline MVP smoke. Run after npm run build; --serve keeps the
// synthetic preview open for a browser check. No real sources or database.
import assert from "node:assert/strict";
import { randomBytes, randomUUID } from "node:crypto";
import { gzipSync } from "node:zlib";
import { encode } from "next-auth/jwt";
import { createServer } from "node:http";
import { spawn } from "node:child_process";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../", import.meta.url));
const key = "synthetic-mvp-smoke-key";
const at = "2026-12-12T12:00:00Z";
const port = Number(process.env.MVP_SMOKE_PORT ?? 3100);
const base = `http://127.0.0.1:${port}`;
const keep = process.argv.includes("--serve");
const mediaUpstream = (process.env.LOCHIN_MEDIA_UPSTREAM ?? "https://lochin.trqsh.uz/api").replace(/\/$/, "");
let smokeDone = false;
let chainReads = 0;
const mediaCache = new Map();

function fallbackPalette(pathname) {
  if (pathname.includes("5936013938331222567")) return { hex: "#38bdf8", rgb: [0.22, 0.74, 0.97, 1], label: "Plush Pepe" };
  if (pathname.includes("5915521180483191380")) return { hex: "#60a5fa", rgb: [0.38, 0.65, 0.98, 1], label: "Durov's Cap" };
  if (pathname.includes("5868659926187901653")) return { hex: "#f59e0b", rgb: [0.96, 0.62, 0.04, 1], label: "Loot Bag" };
  if (pathname.includes("5868455043362980631")) return { hex: "#34d399", rgb: [0.2, 0.83, 0.6, 1], label: "Heart Locket" };
  if (pathname.includes("5936043693864651359")) return { hex: "#a78bfa", rgb: [0.65, 0.55, 0.98, 1], label: "Swiss Watch" };
  return { hex: "#2ea6ff", rgb: [0.18, 0.65, 1, 1], label: "Falcn Gift" };
}

function fallbackStickerTgs(pathname) {
  const { rgb } = fallbackPalette(pathname);
  const anim = {
    v: "5.7.4", fr: 60, ip: 0, op: 120, w: 512, h: 512, nm: "falcn-preview-gift", ddd: 0, assets: [],
    layers: [
      {
        ddd: 0, ind: 1, ty: 4, nm: "gift-box", sr: 1, ip: 0, op: 120, st: 0, bm: 0,
        ks: {
          o: { a: 0, k: 100 },
          r: { a: 1, k: [{ t: 0, s: [-4], e: [4] }, { t: 60, s: [4], e: [-4] }, { t: 120, s: [-4] }] },
          p: { a: 1, k: [{ t: 0, s: [256, 276, 0], e: [256, 252, 0] }, { t: 60, s: [256, 252, 0], e: [256, 276, 0] }, { t: 120, s: [256, 276, 0] }] },
          a: { a: 0, k: [0, 0, 0] },
          s: { a: 1, k: [{ t: 0, s: [96, 96, 100], e: [104, 104, 100] }, { t: 60, s: [104, 104, 100], e: [96, 96, 100] }, { t: 120, s: [96, 96, 100] }] },
        },
        shapes: [
          { ty: "rc", d: 1, s: { a: 0, k: [220, 190] }, p: { a: 0, k: [0, 25] }, r: { a: 0, k: 28 }, nm: "box" },
          { ty: "fl", c: { a: 0, k: rgb }, o: { a: 0, k: 100 }, r: 1, nm: "box-fill" },
          { ty: "rc", d: 1, s: { a: 0, k: [248, 54] }, p: { a: 0, k: [0, -76] }, r: { a: 0, k: 16 }, nm: "lid" },
          { ty: "fl", c: { a: 0, k: [1, 1, 1, 1] }, o: { a: 0, k: 24 }, r: 1, nm: "lid-sheen" },
          { ty: "rc", d: 1, s: { a: 0, k: [34, 240] }, p: { a: 0, k: [0, 10] }, r: { a: 0, k: 8 }, nm: "ribbon-v" },
          { ty: "fl", c: { a: 0, k: [0.96, 0.98, 1, 1] }, o: { a: 0, k: 92 }, r: 1, nm: "ribbon-fill" },
        ],
      },
      {
        ddd: 0, ind: 2, ty: 4, nm: "orbit-halo", sr: 1, ip: 0, op: 120, st: 0, bm: 0,
        ks: {
          o: { a: 1, k: [{ t: 0, s: [35], e: [75] }, { t: 60, s: [75], e: [35] }, { t: 120, s: [35] }] },
          r: { a: 1, k: [{ t: 0, s: [0], e: [360] }, { t: 120, s: [360] }] },
          p: { a: 0, k: [256, 256, 0] }, a: { a: 0, k: [0, 0, 0] }, s: { a: 0, k: [100, 100, 100] },
        },
        shapes: [
          { ty: "el", d: 1, s: { a: 0, k: [370, 370] }, p: { a: 0, k: [0, 0] }, nm: "ring" },
          { ty: "st", c: { a: 0, k: rgb }, o: { a: 0, k: 70 }, w: { a: 0, k: 6 }, lc: 2, lj: 2, nm: "stroke" },
        ],
      },
    ],
  };
  return gzipSync(Buffer.from(JSON.stringify(anim)));
}

function fallbackPosterSvg(pathname) {
  const { hex } = fallbackPalette(pathname);
  return Buffer.from(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256"><defs><radialGradient id="g" cx="50%" cy="42%" r="58%"><stop offset="0%" stop-color="${hex}" stop-opacity=".42"/><stop offset="100%" stop-color="#070b14" stop-opacity="0"/></radialGradient></defs><rect width="256" height="256" rx="44" fill="url(#g)"/><rect x="64" y="102" width="128" height="106" rx="22" fill="${hex}"/><rect x="54" y="76" width="148" height="36" rx="14" fill="${hex}" opacity=".88"/><rect x="116" y="76" width="24" height="132" rx="6" fill="#f4f8ff" opacity=".92"/><path d="M128 78c-22 0-34-14-34-26s11-18 20-18c12 0 14 14 14 44Zm0 0c22 0 34-14 34-26s-11-18-20-18c-12 0-14 14-14 44Z" fill="none" stroke="#f4f8ff" stroke-width="10" stroke-linecap="round" stroke-linejoin="round"/></svg>`);
}

async function resolvePreviewMedia(pathname) {
  const cached = mediaCache.get(pathname);
  if (cached) return cached;
  if (mediaUpstream) {
    try {
      const upstream = await fetch(`${mediaUpstream}${pathname}`, { signal: AbortSignal.timeout(6000) });
      if (upstream.ok) {
        const type = upstream.headers.get("content-type") ?? (pathname.endsWith("/tgs") ? "application/x-tgsticker" : "image/webp");
        const body = Buffer.from(await upstream.arrayBuffer());
        const entry = { type, body };
        mediaCache.set(pathname, entry);
        return entry;
      }
    } catch { /* Fall back to local synthetic vector animation when offline. */ }
  }
  const entry = pathname.endsWith("/tgs")
    ? { type: "application/x-tgsticker", body: fallbackStickerTgs(pathname) }
    : { type: "image/svg+xml", body: fallbackPosterSvg(pathname) };
  mediaCache.set(pathname, entry);
  return entry;
}
const secret = randomBytes(48).toString("base64url");
const legacyCookie = `authjs.session-token=${await encode({ token: { sub: randomUUID(), name: "fixturecollector" }, secret, salt: "authjs.session-token", maxAge: 3600 })}`;
let sessionCookie;
const invalidCookie = `authjs.session-token=${await encode({ token: { sub: "123", name: "fixturecollector" }, secret: "other-synthetic-secret", salt: "authjs.session-token", maxAge: 3600 })}`;
const expiredCookie = `authjs.session-token=${await encode({ token: { sub: "123", name: "fixturecollector" }, secret, salt: "authjs.session-token", maxAge: -3600 })}`;
const authenticatedFetch = (url, options = {}) => { const headers = new Headers(options.headers); headers.set("Cookie", sessionCookie); return fetch(url, { ...options, headers }); };
const collections = Array.from({ length: 151 }, (_, i) => ({
  id: `gift-${i + 1}`, gift_id: String(i + 1), title: i === 0 ? "Fixture Bloom" : `Sample Collection ${i + 1}`,
  slug_prefix: i === 0 ? "FixtureBloom" : null, issued: null, total: null, ton_collection: null,
  listed_count: i === 0 ? 205 : 0, floors: i === 0 ? [{ market: "telegram", price: { currency: "STARS", amount: "140000" } }] : [],
}));
const items = Array.from({ length: 205 }, (_, i) => ({ slug: `FixtureBloom-${i + 1}`, id: i + 1,
  num: i + 1, gift_id: "1", model: i % 2 ? "Model B" : "Model A", pattern: "Stars", backdrop: "Blue" }));
const gramRate = { currency: "GRAM", usd_micro_per_major_unit: "679707", usd_per_major_unit: "0.67970725", observed_at: at, source: "median:binance-gramusdt-kraken-usdtusd+kraken-tonusd", usd_stale: false };
const offer = { market: "telegram", price: { currency: "GRAM", amount: "1234.123456789" }, price_usd: "838.84266097454502025", usd_rate: gramRate, observed_at: at, is_stale: false };
const attribute = (name) => ({ name, rarity: { permille: 100, tier: null } });
let failCursor = false;
let child;
let output = "";
let authenticatedRequests = 0;
const userKeyRequests = [];
const artRequests = [];
const accountOwners = [];
let degraded = false;

function stop() { child?.kill(); fixture.close(); }
const fixture = createServer(async (req, res) => {
  const url = new URL(req.url, "http://fixture");
  const send = (body, status = 200) => { res.writeHead(status, { "Content-Type": "application/json" }); res.end(JSON.stringify(body)); };
  // Test-harness-only session for an interactive synthetic browser preview.
  // Not part of the Next app and never present in its Docker image.
  if (url.pathname === "/__preview-login" && keep) {
    res.writeHead(302, { "Set-Cookie": `${sessionCookie}; Path=/; HttpOnly; SameSite=Lax; Max-Age=3600`, Location: `${base}/collections` }); res.end(); return;
  }
  if (url.pathname === "/__stop" && req.method === "POST") { send({ stopped: true }); setTimeout(stop, 30); return; }
  if (url.pathname === "/__fail-cursor" && req.method === "POST") { failCursor = true; send({ ready: true }); return; }
  if (url.pathname === "/poster.svg") { res.writeHead(200, { "Content-Type": "image/svg+xml" }); res.end('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 200"><rect width="200" height="200" rx="28" fill="#cbdcff"/><rect x="55" y="75" width="90" height="80" rx="9" fill="#5575dd"/><path d="M100 75V155M55 100H145" stroke="#fff" stroke-width="8"/></svg>'); return; }
  // Art is open: no key is added for it.
  if (url.pathname.startsWith("/v1/media/") && url.pathname !== "/v1/media:resolve") {
    artRequests.push([req.url, req.headers["x-api-key"] ?? null]);
    if (keep && smokeDone) {
      const mediaEntry = await resolvePreviewMedia(url.pathname);
      res.writeHead(200, { "Content-Type": mediaEntry.type, "Cache-Control": "no-cache" });
      res.end(mediaEntry.body);
      return;
    }
    if (url.pathname.endsWith("/image")) {
      res.writeHead(200, { "Content-Type": "image/svg+xml", "Cache-Control": "no-cache" });
      res.end(fallbackPosterSvg(url.pathname));
      return;
    }
    res.writeHead(200, { "Content-Type": "application/x-tgsticker", "Cache-Control": "public, max-age=86400" }); res.end("art"); return;
  }
  // A user's own key arrives only through the public address.
  if (String(req.headers["x-api-key"] ?? "").startsWith("falcn_")) { userKeyRequests.push(req.url); send({ items: [], next_cursor: null }); return; }
  if (url.pathname === "/v1/account/keys" && req.headers["x-api-key"] === key) {
    accountOwners.push(req.headers["falcn-owner"]);
    send({ keys: [{ id: "k1", name: "Fixture bot", prefix: "falcn_abcd", created_at: at }], limits: { per_second: 2, burst: 10, per_day: 5000, lookups_per_hour: 30 }, used_today: 12 });
    return;
  }
  if (req.headers["x-api-key"] !== key) { send({ detail: "API key required" }, 401); return; }
  authenticatedRequests++;
  const media = { status: "hotlink", poster_url: `http://127.0.0.1:${fixture.address().port}/poster.svg`, lottie_url: "", credit: "Synthetic fixture" };
  const original = {document_id: "6000000000000000001", mime_type: "application/x-tgsticker", stars: "250", observed_at: at};
  if (url.pathname === "/v1/collections/gift-1/original") {
    return send({gift_id: "1", title: collections[0].title, slug_prefix: collections[0].slug_prefix, original});
  }
  if (url.pathname === "/v1/collections:grid") {
    const rows = collections.filter(c => url.searchParams.get("listed") !== "true" || c.listed_count > 0);
    return send({ collections: rows.map(c => ({
      ...c, models: 2, patterns: 1, backdrops: 1, original,
    })) });
  }
  if (url.pathname === "/v1/collections") {
    const offset = Number(url.searchParams.get("cursor") ?? 0);
    const limit = Number(url.searchParams.get("limit") ?? 50);
    const term = url.searchParams.get("q")?.toLowerCase() ?? "";
    const matches = collections.filter(c => c.title.toLowerCase().includes(term) && (url.searchParams.get("listed") !== "true" || c.listed_count > 0));
    return send({ collections: matches.slice(offset, offset + limit), next_cursor: offset + limit < matches.length ? String(offset + limit) : null });
  }
  if (url.pathname.endsWith("/attributes")) return send({ collection_id: "gift-1", attributes: ["Model A", "Model B"].map((name) => ({
    ...attribute(name), kind: "model", item_count: name === "Model A" ? 103 : 102, listed_count: 100, telegram_listed_count: 100, floors: collections[0].floors,
  })) });
  if (url.pathname === "/v1/collections/1") return send(collections[0]);
  if (url.pathname === "/v1/collections/gift-1") return send(collections[0]);
  if (url.pathname === "/v1/items") {
    if (url.searchParams.has("cursor") && failCursor) { failCursor = false; return send({ detail: "Synthetic retry" }, 503); }
    const selected = items.filter((item) => !url.searchParams.has("model") || item.model === url.searchParams.get("model"));
    const offset = Number(url.searchParams.get("cursor") ?? 0);
    const limit = Number(url.searchParams.get("limit") ?? 100);
    return send({ items: selected.slice(offset, offset + limit), next_cursor: offset + limit < selected.length ? String(offset + limit) : null });
  }
  if (url.pathname === "/v1/items:refreshTelegram") {
    let text = ""; for await (const chunk of req) text += chunk;
    const { collection, model, pattern, backdrop, limit } = JSON.parse(text);
    const matches = items.filter(item => collection === "gift-1" &&
      (!model.length || model.includes(item.model)) && (!pattern.length || pattern.includes(item.pattern)) &&
      (!backdrop.length || backdrop.includes(item.backdrop)));
    return send({ items: matches.slice(0, limit).map(item => ({ ...item,
      offers: [{ market: "telegram", price: { amount: "1234.123456789", currency: "GRAM" }, observed_at: at, is_stale: false }] })),
      has_more: matches.length > limit, observed_at: at });
  }
  if (url.pathname === "/v1/media:resolve") {
    let text = ""; for await (const chunk of req) text += chunk;
    const { slugs } = JSON.parse(text);
    return send({ requested: slugs.length, found: slugs.length, entries: slugs.map((slug) => ({ slug, media })) });
  }
  if (url.pathname === "/v1/items/FixtureBloom-2/ownership") {
    const contract = { address: "0:" + "c".repeat(64), kind: "sale" };
    const seller = { address: "0:" + "a".repeat(64), kind: "wallet", name: "fixtureholder.ton" };
    const move = { tx_hash: "d".repeat(64), trace_id: "e".repeat(64) };
    return send({ slug: "FixtureBloom-2", nft_address: "0:" + "1".repeat(64), holder: contract, seller, minted_at: "2026-06-29T10:36:40Z", changes: [
      { ...move, kind: "listed", at: "2026-11-28T11:07:22Z", from: seller, to: contract, price: { amount: "12.5", currency: "GRAM" } },
      { ...move, tx_hash: "f".repeat(64), kind: "mint", at: "2026-06-29T10:36:40Z", to: seller },
    ], complete: false, source: "toncenter.com", observed_at: at });
  }
  if (url.pathname === "/v1/items/FixtureBloom-3/ownership") return send({ detail: "Unavailable" }, 503);
  if (url.pathname === "/v1/items/FixtureBloom-2/fragment" || url.pathname === "/v1/items/FixtureBloom-3/fragment") {
    chainReads++;
    const holder = { address: "EQBsfrfaZbp2AZsMTXjrO5h7SxegzOkMfYkiHq8hEmspNtxl", name: "fixtureholder.ton" };
    return send({ slug: "FixtureBloom-2", owner: holder, minted_at: "2026-06-29T10:36:40Z", ownership: [
      { at: "2026-11-28T11:07:22Z", transferred: true, wallet: holder }, { at: "2026-06-29T10:36:40Z", minted: true, wallet: holder },
    ], more_ownership: true, source: "fragment.com", observed_at: at });
  }
  if (url.pathname.endsWith("/history")) return send({ slug: "FixtureBloom-1", next_cursor: null, events: [{ seq: 1,
    event_id: "1".repeat(64), event_type: "item.minted", event_time: at, ingested_at: at, source: "telegram", finality: "final", payload: {} },
    // A past transfer read from the chain belongs to the ownership table only.
    { seq: 2, event_id: "2".repeat(64), event_type: "item.owner_changed", event_time: at, ingested_at: at, source: "ton", finality: "final", payload: { basis: "history" } }] });
  if (url.pathname.startsWith("/v1/items/") && url.pathname.endsWith("/media")) return send(media);
  if (url.pathname.startsWith("/v1/items/")) return send({ ...items[url.pathname === "/v1/items/FixtureBloom-2" ? 1 : 0], asset_type: "gift", collection: collections[0],
    attributes: { model: attribute("Model A"), pattern: attribute("Stars"), backdrop: attribute("Blue") },
    owner: { kind: "hidden", wallet: null }, state: "in_telegram", nft_address: /\/FixtureBloom-[23]$/.test(url.pathname) ? "0:" + "1".repeat(64) : null, flags: {}, media,
    listings: [{ ...offer, price_2: { amount: "5000", currency: "STARS" }, listed_at: at, price_changed_at: at }],
    offer_min_stars: null, seq: 1, checked_at: at, updated_at: at,
    // A third gift, on chain, whose chain history cannot be read.
    ...(url.pathname === "/v1/items/FixtureBloom-3" ? { slug: "FixtureBloom-3" } : {}) });
  if (url.pathname === "/v1/coverage") {
    const unknown = { issued: null, known: null, coverage_ratio: null, gap_count: null };
    return send({ as_of: at, totals: { collections: collections.length, ...unknown }, collections: collections.map(({ id }) => ({ id, ...unknown, last_full_reconcile_at: null })) });
  }
  if (degraded && url.pathname === "/v1/fx") return send({ ticks: [], generated_at: at });
  if (degraded && url.pathname === "/health/ready") return send({ detail: "Unavailable" }, 503);
  if (url.pathname === "/v1/fx") return send({ ticks: [
    gramRate,
    { currency: "USDT", usd_micro_per_major_unit: "998835", usd_per_major_unit: "0.998835", observed_at: at, source: "kraken-usdtusd", usd_stale: false },
  ], generated_at: at });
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
  if (url.pathname === "/v1/usernames/fixtureuser/purchase") return send({ kind: "username", value: "fixtureuser", purchased_at: "2026-01-18T00:00:00Z", price: { currency: "GRAM", amount: "10.000000000" }, fiat: { currency: "USD", amount: "7.040000" }, observed_at: at });
  if (url.pathname === "/v1/usernames/voidx0/fragment" || url.pathname === "/v1/usernames/fixtureuser/fragment") {
    const gram = (amount) => ({ currency: "GRAM", amount });
    const wallet = { address: "EQBsfrfaZbp2AZsMTXjrO5h7SxegzOkMfYkiHq8hEmspNtxl" };
    return send({ username: url.pathname.split("/")[3], status: "auction", highest_bid: gram("10.000000000"), bid_step: gram("1.000000000"), minimum_bid: gram("11.000000000"),
      ends_at: "2027-01-07T15:47:32Z", bids: [{ price: gram("10.000000000"), at: "2026-12-31T15:47:32Z", wallet }], more_bids: true,
      ownership: [{ transferred: true, at: "2026-12-03T14:49:32Z", wallet: { ...wallet, name: "dope.ton" } }], more_ownership: false, offers: [], more_offers: false,
      source: "fragment.com", observed_at: at });
  }
  if (url.pathname.startsWith("/v1/usernames/") && url.pathname.endsWith("/fragment")) return send({}, 404);
  if (url.pathname === "/v1/usernames:search") {
    const gram = (amount) => ({ currency: "GRAM", amount });
    const status = url.searchParams.get("status");
    const names = [
      { username: "voidx0", status: "auction", price: gram("11.000000000"), ends_at: "2027-01-07T15:47:32Z" },
      { username: "fixtureuser", status: "for_sale", price: gram("4000.000000000"), ends_at: "2027-01-02T10:08:54Z" },
      { username: "soldsample", status: "sold", price: gram("7.010473778"), sold_at: "2023-02-18T01:20:15Z" },
      { username: "freesample", status: "available", price: gram("228.000000000") },
    ];
    return send({ query: url.searchParams.get("q") ?? "", source: "fragment.com", observed_at: at, results: status ? names.filter((name) => name.status === status) : names });
  }
  if (url.pathname === "/v1/usernames:unowned") return send({ query: url.searchParams.get("q"), source: "fragment.com", observed_at: at, results: [
    { username: url.searchParams.get("q"), status: "available", minimum_bid: { currency: "GRAM", amount: "228.000000000" } },
    { username: "heldsample", status: "taken" }, { username: "lockedsample", status: "unavailable" },
  ] });
  if (url.pathname === "/v1/usernames/freesample" || url.pathname === "/v1/usernames/voidx0") return send({}, 404);
  if (url.pathname.startsWith("/v1/usernames/")) return send(fixtureName("username", url.pathname.slice("/v1/usernames/".length)));
  if (url.pathname === "/v1/numbers:search") {
    const gram = (amount) => ({ currency: "GRAM", amount });
    const status = url.searchParams.get("status");
    const numbers = [
      { number: "88801920168", status: "auction", price: gram("12603.000000000"), ends_at: "2027-03-04T15:44:06Z", resale: true },
      { number: "8888666", status: "sold", price: gram("666666.000000000"), sold_at: "2026-08-25T10:17:44Z" },
    ];
    return send({ query: url.searchParams.get("q") ?? "", source: "fragment.com", observed_at: at, results: status ? numbers.filter((entry) => entry.status === status) : numbers });
  }
  if (url.pathname === "/v1/numbers/88801920168/fragment") {
    return send({ number: "88801920168", status: "auction", highest_bid: { currency: "GRAM", amount: "3550.000000000" }, ends_at: "2027-03-04T15:44:06Z",
      bids: [{ price: { currency: "GRAM", amount: "3550.000000000" }, at: "2026-12-28T21:32:00Z", wallet: { address: "EQBsfrfaZbp2AZsMTXjrO5h7SxegzOkMfYkiHq8hEmspNtxl" } }], more_bids: false,
      ownership: [{ transferred: true, at: "2026-04-04T11:25:00Z", wallet: { address: "EQBsfrfaZbp2AZsMTXjrO5h7SxegzOkMfYkiHq8hEmspNtxl", name: "aquaman.ton" } }], more_ownership: true, offers: [], more_offers: false,
      source: "fragment.com", observed_at: at });
  }
  if (url.pathname.startsWith("/v1/numbers/") && url.pathname.endsWith("/fragment")) return send({}, 404);
  if (url.pathname === "/v1/numbers/88801920168") return send({}, 404);
  if (url.pathname === "/v1/numbers") return send({ names: [fixtureName("number", "88800001314")], next_cursor: null });
  if (url.pathname.startsWith("/v1/numbers/")) return send(fixtureName("number", url.pathname.slice("/v1/numbers/".length)));
  if (url.pathname === "/v1/items:search" && req.method === "POST") {
    let text = ""; for await (const chunk of req) text += chunk;
    const body = text ? JSON.parse(text) : {};
    const limit = body.page?.limit ?? 60;
    return send({ items: items.slice(0, limit).map(item => body.offers ? { ...item, offers: [offer] } : item), total: items.length, facets: [{ field: "model", values: [{ value: "Model A", count: 103, floors: [] }] }, { field: "collection", values: [{ value: "gift-1", count: 205, floors: [] }] }], next_cursor: null });
  }
  if (url.pathname === "/v1/items:prices" && req.method === "POST") {
    let text = ""; for await (const chunk of req) text += chunk;
    const { slugs } = JSON.parse(text);
    return send({ items: slugs.map(slug => ({ slug, offers: [offer] })) });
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
// Exercise Auth.js's real OAuth callback with only the two GitHub responses mocked.
const mockGitHub = `data:text/javascript,${encodeURIComponent(`
  const originalFetch = globalThis.fetch;
  globalThis.fetch = (input, ...options) => {
    const url = String(input);
    if (url === "https://github.com/login/oauth/access_token") {
      return Response.json({ access_token: "fixture-token", token_type: "bearer" });
    }
    if (url === "https://api.github.com/user") {
      return Response.json({ id: 123, login: "fixturecollector", email: "private@example.test" });
    }
    return originalFetch(input, ...options);
  };
`)}`;
child = spawn(process.execPath, ["--import", mockGitHub, "node_modules/next/dist/bin/next", "start", "-H", "127.0.0.1", "-p", String(port)], {
  cwd: root, env: { ...process.env, LOCHIN_API_URL: api, LOCHIN_API_KEY: key, LOCHIN_SYNTHETIC_PREVIEW: "1", AUTH_SECRET: secret, AUTH_GITHUB_ID: "synthetic-github-id", AUTH_GITHUB_SECRET: "synthetic-github-secret", AUTH_URL: base }, stdio: ["ignore", "pipe", "pipe"],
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
  const landingRequests = authenticatedRequests;
  const started = performance.now();
  const home = await (await fetch(base)).text();
  const landingMs = performance.now() - started;
  assert(home.includes("FALCN") && home.includes("Explore gifts") && home.includes("/api/v1/media/traits/5936013938331222567/model/") && !home.includes("api.changes.tg"), "landing art from our API");
  assert(home.includes("radar-stage") && home.includes("radar-orbit") && !home.includes('class="story"'), "radar-orbit landing page");
  assert.equal(authenticatedRequests, landingRequests, "landing has zero gateway dependencies");
  for (const path of ["/collections", "/items/FixtureBloom-1", "/search", "/lookup", "/compare", "/usernames", "/numbers", "/developers", "/account"]) {
    const response = await fetch(`${base}${path}`, { redirect: "manual" });
    assert.equal(response.status, 307, `anonymous ${path} requires login`);
    assert(new URL(response.headers.get("location"), base).pathname === "/login");
  }
  const beforeAnonymous = authenticatedRequests;
  assert.equal((await fetch(`${base}/backend/v1/items?collection=gift-1`)).status, 401, "anonymous proxy denies data");
  assert.equal((await fetch(`${base}/backend/v1/items:refreshTelegram`, { method: "POST" })).status, 401, "anonymous refresh denied");
  assert.equal((await fetch(`${base}/backend/v1/items:search`, { method: "POST", body: "{}" })).status, 401, "anonymous POST proxy denied");
  assert.equal(authenticatedRequests, beforeAnonymous, "anonymous proxy never reaches gateway");
  for (const cookie of [invalidCookie, expiredCookie]) {
    assert.equal((await fetch(`${base}/backend/v1/items`, { headers: { Cookie: cookie } })).status, 401, "invalid and expired sessions fail closed");
  }
  const login = await (await fetch(`${base}/login?next=%2Fitems%2FFixtureBloom-1`)).text();
  assert(login.includes("Continue with GitHub"), "configured GitHub login button");
  assert(login.includes("/falcn-mark.svg") && login.includes("this gift"), "featured model and destination-aware sign-in");
  const docsLogin = await (await fetch(base + "/login?next=%2Fdevelopers")).text();
  assert(docsLogin.includes("API reference"), "docs sign-in destination");
  assert(!login.includes("/api/v1/media/"), "local login art");
  assert(!login.includes(secret) && !login.includes(key), "no server credentials in login HTML");
  const csrf = await fetch(`${base}/api/auth/csrf`);
  const { csrfToken } = await csrf.json();
  const csrfCookie = csrf.headers.getSetCookie().map((cookie) => cookie.split(";")[0]).join("; ");
  const startSignIn = await fetch(`${base}/api/auth/signin/github`, {
    method: "POST", redirect: "manual",
    headers: { "Content-Type": "application/x-www-form-urlencoded", "X-Auth-Return-Redirect": "1", Cookie: csrfCookie },
    body: new URLSearchParams({ csrfToken, callbackUrl: `${base}/collections` }),
  });
  const authorize = new URL((await startSignIn.json()).url);
  assert.equal(authorize.hostname, "github.com");
  assert.equal(authorize.searchParams.get("scope"), "read:user", "no repository or private-email scope");
  assert.equal(authorize.searchParams.get("code_challenge_method"), "S256", "PKCE enabled");
  assert(authorize.searchParams.get("state"), "OAuth state enabled");
  assert(startSignIn.headers.getSetCookie().some((cookie) => cookie.includes("pkce.code_verifier") && cookie.includes("HttpOnly")), "HttpOnly PKCE cookie");
  const legacy = await fetch(`${base}/account`, { headers: { Cookie: legacyCookie }, redirect: "manual" });
  assert.equal(legacy.status, 307);
  const loginUrl = new URL(legacy.headers.get("location"), base);
  assert.equal(loginUrl.pathname, "/login");
  assert.equal(loginUrl.searchParams.get("next"), "/account");
  assert.equal(accountOwners.length, 0, "a legacy UUID never reaches the gateway");
  const callback = new URL("/api/auth/callback/github", base);
  callback.searchParams.set("code", "fixture-code");
  callback.searchParams.set("state", authorize.searchParams.get("state"));
  const cookies = startSignIn.headers.getSetCookie().map(cookie => cookie.split(";")[0]).join("; ");
  const signedIn = await fetch(callback, { headers: { Cookie: cookies }, redirect: "manual" });
  sessionCookie = signedIn.headers.getSetCookie().find(cookie => cookie.startsWith("authjs.session-token="))?.split(";")[0];
  assert(sessionCookie, "GitHub callback issued a session");
  const loggedInLogin = await authenticatedFetch(`${base}/login?next=https%3A%2F%2Fevil.example`, { redirect: "manual" });
  assert.equal(loggedInLogin.status, 307);
  assert.equal(new URL(loggedInLogin.headers.get("location"), base).pathname, "/collections", "unsafe post-login destination rejected");
  const catalog = await (await authenticatedFetch(`${base}/collections`)).text();
  assert(catalog.includes("Sample Collection 50") && catalog.includes("Sample Collection 151"), "complete catalog in the first response");
  assert(catalog.includes("250") && catalog.includes("/api/v1/media/gifts/1/image"), "observed price with original art");
  assert(catalog.includes("Models") && catalog.includes("Patterns") && catalog.includes("Backdrops") && catalog.includes("Supply unavailable"), "corner counts");
  const listedCatalog = await (await authenticatedFetch(`${base}/collections?listed=true`)).text();
  assert(listedCatalog.includes("Fixture Bloom") && !listedCatalog.includes("Sample Collection 151"), "listed collections");
  assert(!home.includes(key), "SSR key must not reach HTML");
  const search = await (await authenticatedFetch(`${base}/collections?q=Fixture`)).text();
  assert(search.includes("Fixture Bloom") && !search.includes('href="/collections/gift-151"'), "collection search");
  assert((await (await authenticatedFetch(`${base}/collections?q=Collection%20151`)).text()).includes("Sample Collection 151"), "search beyond first page");
  const collection = await (await authenticatedFetch(`${base}/collections/gift-1`)).text();
  assert(collection.includes("FixtureBloom-1") && collection.includes("Load more"), "gallery and cursor button");
  const filtered = await (await authenticatedFetch(`${base}/collections/gift-1?model=Model%20A`)).text();
  assert(filtered.includes("FixtureBloom-1") && !filtered.includes('href="/items/FixtureBloom-2"'), "model filter");
  const refresh = await authenticatedFetch(`${base}/backend/v1/items:refreshTelegram`, {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ collection: "gift-1", model: ["Model B"], pattern: ["Stars"], backdrop: ["Blue"], limit: 24 }),
  });
  assert.equal(refresh.status, 200);
  const checked = await refresh.json();
  assert.equal(checked.items.length, 24);
  assert(checked.items.every(item => item.model === "Model B" && item.offers[0].price.amount === "1234.123456789"));
  const item = await (await authenticatedFetch(`${base}/items/FixtureBloom-1`)).text();
  assert(item.includes("$838.84266097454502025") && item.includes("$838.84") && item.includes("5,000 STARS"), "reference conversion and both listing prices");
  assert(item.includes("1,234.123456789 GRAM") && item.includes("Item observed"), "exact decimal money and activity");
  assert(item.includes("has not been seen on the TON blockchain") && chainReads === 0, "a gift not seen on chain is never read");
  const chained = await (await authenticatedFetch(`${base}/items/FixtureBloom-2`)).text();
  assert(chained.includes("Held by") && chained.includes("Ownership history") && chained.includes("Listed on a marketplace") && chained.includes("Listed by") && chained.includes("fixtureholder.ton") && chained.includes("Minted") && chained.includes("12.5 GRAM") && chained.includes("Some changes may be missing") && chained.includes("fragment.com/gift/fixturebloom-2"), "on-chain holder and history from the chain");
  assert(!chained.includes("Ownership observation"), "past transfers are not repeated as activity");
  const fallback = await (await authenticatedFetch(`${base}/items/FixtureBloom-3`)).text();
  assert(fallback.includes("Read from Fragment") && fallback.includes("Ownership history") && fallback.includes("Older ones may not be listed"), "Fragment stands in when the chain cannot be read");
  const next = await authenticatedFetch(`${base}/backend/v1/items?collection=gift-1&limit=100&cursor=100`);
  assert.equal(next.status, 200, "authenticated browser pagination");
  assert.equal((await next.json()).items.length, 100);
  const posters = await authenticatedFetch(`${base}/backend/v1/media:resolve`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ slugs: ["FixtureBloom-101"] }) });
  assert.equal(posters.status, 200, "authenticated media batch");
  assert.equal((await authenticatedFetch(`${base}/backend/metrics`)).status, 404, "proxy is bounded");
  const originalPath = `${base}/backend/v1/collections/gift-1/original`;
  assert.equal((await fetch(originalPath)).status, 401, "original gifts require a signed-in session");
  const originalResponse = await authenticatedFetch(originalPath);
  assert.equal(originalResponse.status, 200);
  assert.equal((await originalResponse.json()).original.document_id, "6000000000000000001");
  assert.equal((await authenticatedFetch(`${base}/backend/v1/collections:grid`)).status, 200);
  assert.equal((await authenticatedFetch(`${base}/backend/v1/collections/gift-1/unlisted`)).status, 404);
  assert.equal((await authenticatedFetch(`${base}/backend/v1/media:resolve`, { method: "POST", body: "x".repeat(65537) })).status, 413, "bounded request body");
  const searchPage = await (await authenticatedFetch(`${base}/search`)).text();
  assert(searchPage.includes("$838.84"), "search includes converted offers");
  const publicRates = await fetch(`${base}/api/rates`);
  assert.equal(publicRates.status, 200);
  const ratesBody = await publicRates.text();
  assert(!ratesBody.includes(key) && JSON.parse(ratesBody).ticks[0].usd_per_major_unit === "0.67970725", "public rates retain exact digits without credentials");
  const prices = await authenticatedFetch(`${base}/backend/v1/items:prices`, { method: "POST", body: JSON.stringify({ slugs: ["FixtureBloom-1"] }) });
  assert.equal((await prices.json()).items[0].offers[0].price_usd, offer.price_usd);
  assert(searchPage.includes("FixtureBloom-1") && searchPage.includes("exact total"), "search page (items:search + facets)");
  const searchHTML = async (query) => (await authenticatedFetch(`${base}/search?${query}`)).text();
  assert(/Fixture Bloom(<!-- -->)? <span class="count">205</.test(await searchHTML("counts=true")), "collection counts are named");
  const backwards = await searchHTML("num_min=500&num_max=10");
  assert(backwards.includes('aria-label="Remove From #10"') && backwards.includes('aria-label="Remove To #500"'), "a reversed number range is read in order");
  assert((await searchHTML("collection=gift-1,gift-2")).includes("2 collections"), "two chosen collections are counted");
  assert((await searchHTML("cursor=abc&back=-")).includes("Previous page"), "a passed page can be returned to");
  assert((await searchHTML("cursor=abc")).includes("First page"), "a page with no history offers the first page");
  const statusPage = await (await fetch(`${base}/status`)).text();
  assert(statusPage.includes("Telegram’s catalog") && statusPage.includes("model and pattern stickers") && !statusPage.includes("GiftChanges"), "media sources on status");
  assert(statusPage.includes("foundation") && statusPage.includes("$0.67970725") && statusPage.includes("$0.998835"), "exact GRAM and USDT rates");
  assert(statusPage.includes("Binance and Kraken") && statusPage.includes("Kraken · USDT/USD"), "FX source labels");
  assert(statusPage.includes("API operational") && statusPage.includes("unknown issued supply"), "API health and incomplete coverage");
  degraded = true;
  const degradedPage = await (await fetch(`${base}/status`)).text();
  degraded = false;
  assert(degradedPage.includes("API degraded") && degradedPage.includes("Not ready"), "failed readiness changes the summary");
  assert(degradedPage.includes("USD rates are unavailable") && !degradedPage.includes("$0.679707"), "empty FX response replaces old rate");
  const developersPage = await (await fetch(`${base}/docs`)).text();
  assert(developersPage.includes("/v1/items:search") && developersPage.includes("Make a key") && developersPage.includes("Common tasks") && developersPage.includes("You get back"), "public documentation page");
  const lookupPage = await (await authenticatedFetch(`${base}/lookup?slugs=FixtureBloom-1,Nope-9`)).text();
  assert(lookupPage.includes("FixtureBloom-1") && lookupPage.includes("Nope-9"), "lookup page (batchGet found/missing)");
  const comparePage = await (await authenticatedFetch(`${base}/compare?slugs=FixtureBloom-1,FixtureBloom-2`)).text();
  assert(comparePage.includes("FixtureBloom-2"), "compare page (batchGet up to 4)");
  const usernameDetail = await (await authenticatedFetch(`${base}/usernames/fixtureuser`)).text();
  assert(usernameDetail.includes("@fixtureuser"), "username detail page");
  assert(usernameDetail.includes("collectible username card"), "username card colours");
  const accountPage = await (await authenticatedFetch(`${base}/account`)).text();
  for (const html of [home, login, developersPage, statusPage, catalog, accountPage]) {
    assert.equal(html.match(/href="\/status"/g)?.length, 1, "one status link per page");
    assert.match(html, /<footer[^>]*>(?:(?!<\/footer>)[\s\S])*?href="\/status"/, "status link belongs to footer");
  }
  assert.equal(accountPage.match(/<img [^>]*src="https:\/\/avatars\.githubusercontent\.com\/u\/123\?v=4"/g)?.length, 2, "header and account avatars");
  assert(accountPage.includes("Fixture bot") && accountPage.includes("falcn_abcd") && accountPage.includes("Create key"), "account page");
  assert.deepEqual([...new Set(accountOwners)], ["github:123"], "the owner comes from the session");
  const publicCall = (path, headers) => fetch(`${base}/api/v1/${path}`, { headers });
  const userKey = "falcn_" + "a".repeat(43);
  const artwork = await publicCall("media/traits/1/model/Durov%E2%80%99s%20Cap/tgs", { "X-API-Key": key });
  assert.equal(artwork.status, 200, "art needs no key");
  assert.equal(artwork.headers.get("cache-control"), "public, max-age=86400");
  assert.deepEqual(artRequests.at(-1), ["/v1/media/traits/1/model/Durov%E2%80%99s%20Cap/tgs", null], "no key is passed on for art");
  assert.equal((await publicCall("media/gifts")).status, 401, "the art list needs a key");
  assert.equal((await publicCall("items?limit=1")).status, 401, "public API needs a key");
  assert.equal((await publicCall("items?limit=1", { "X-API-Key": key })).status, 401, "the server key is refused from outside");
  assert.equal((await publicCall("account/keys", { "X-API-Key": userKey })).status, 404, "account routes are not public");
  assert.equal(userKeyRequests.length, 0);
  const allowed = await publicCall("items?limit=1", { "X-API-Key": userKey });
  assert.equal(allowed.status, 200);
  assert.equal(allowed.headers.get("access-control-allow-origin"), "*");
  assert.deepEqual(userKeyRequests, ["/v1/items?limit=1"]);
  const unowned = await (await authenticatedFetch(`${base}/usernames?state=unowned&q=freesample`)).text();
  assert(unowned.includes("@freesample") && unowned.includes("228 GRAM") && unowned.includes("Taken") && unowned.includes("Unavailable"), "not owned search");
  const unrecorded = await (await authenticatedFetch(`${base}/usernames?q=voidx0`)).text();
  assert(unrecorded.includes("On auction") && unrecorded.includes("@voidx0") && /aria-current="true"[^>]*>All</.test(unrecorded) && unrecorded.includes('value="voidx0"'), "a search shows Fragment's state and stays on its tab");
  assert(["auction", "sold", "unowned"].every((state) => unrecorded.includes(`q=voidx0&amp;state=${state}`)), "tabs keep the search");
  const auctions = await (await authenticatedFetch(`${base}/usernames?state=auction`)).text();
  assert(auctions.includes("@voidx0") && !auctions.includes("@soldsample"), "auction list");
  const sold = await (await authenticatedFetch(`${base}/usernames?state=sold`)).text();
  assert(sold.includes("@soldsample") && sold.includes("7.010473778 GRAM"), "sold list keeps the exact price");
  const lot = await (await authenticatedFetch(`${base}/usernames/voidx0`)).text();
  assert(lot.includes("Auction ends"), "an auctioned name we hold no record of has a page");
  const indexed = await (await authenticatedFetch(`${base}/usernames/fixtureuser`)).text();
  assert(indexed.includes("On Fragment now"), "an NFT page shows what Fragment says");
  assert(lot.includes("Bid history") && lot.includes("Ownership history") && lot.includes("dope.ton") && lot.includes("UQBsfrfaZbp2AZsMTXjrO5h7SxegzOkMfYkiHq8hEmspNoGg"), "bids and owners with their wallets, as Fragment writes them");
  // The page streams behind a loading state, so a redirect would travel in the
  // body. `lookup=1` is what the search box once sent to open an exact match.
  const kept = await (await authenticatedFetch(`${base}/usernames?lookup=1&q=fixtureuser`)).text();
  assert(kept.includes("Results for @fixtureuser") && !kept.includes("NEXT_REDIRECT"), "a search lists an exact match in place");
  const unownedDetail = await (await authenticatedFetch(`${base}/usernames/freesample`)).text();
  assert(unownedDetail.includes("Can be auctioned on Fragment") && unownedDetail.includes("228 GRAM"), "not owned detail");
  assert(usernameDetail.includes("Bought for") && usernameDetail.includes("10 GRAM") && usernameDetail.includes("$7.04") && usernameDetail.includes("18 Jan 2026"), "purchase rows");
  const onAuction = await (await authenticatedFetch(`${base}/numbers?state=auction`)).text();
  assert(onAuction.includes("+888 0192 0168") && !onAuction.includes("+888 8 666"), "numbers on auction");
  const soldNumbers = await (await authenticatedFetch(`${base}/numbers?state=sold&q=8666`)).text();
  assert(soldNumbers.includes("+888 8 666") && soldNumbers.includes("666,666 GRAM"), "sold numbers, searched by part");
  const numberLot = await (await authenticatedFetch(`${base}/numbers/88801920168`)).text();
  assert(numberLot.includes("Bid history") && numberLot.includes("aquaman.ton") && numberLot.includes("fragment.com/number/88801920168"), "a number's bids and owners");
  const numberDetail = await (await authenticatedFetch(`${base}/numbers/88800001314`)).text();
  assert(numberDetail.includes("+888 0000 1314"), "number detail page");
  for (const [html, title] of [
    [catalog, "Collections"], [collection, "Fixture Bloom"], [item, "FixtureBloom-1"],
    [searchPage, "Search gifts"], [statusPage, "System status"], [developersPage, "API documentation"],
    [lookupPage, "Batch lookup"], [comparePage, "Compare gifts"],
    [usernameDetail, "@fixtureuser"], [numberDetail, "+888 0000 1314"],
  ]) {
    assert(html.includes(`<title>${title} · Falcn</title>`), `browser title for ${title}`);
  }
  const proxiedSearch = await authenticatedFetch(`${base}/backend/v1/items:search`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ page: { limit: 2 } }) });
  assert.equal(proxiedSearch.status, 200, "proxied items:search");
  const proxiedBatch = await authenticatedFetch(`${base}/backend/v1/items:batchGet`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ slugs: ["FixtureBloom-1"] }) });
  assert.equal(proxiedBatch.status, 200, "proxied items:batchGet");
  assert.equal((await proxiedBatch.json()).found, 1);
  assert.equal((await authenticatedFetch(`${base}/backend/v1/collections?limit=5`)).status, 200, "proxied collections (client select)");
  assert.equal((await authenticatedFetch(`${base}/backend/v1/fx`)).status, 200, "proxied fx");
  assert.equal((await authenticatedFetch(`${base}/backend/v1/schema`)).status, 200, "proxied schema");
  assert.equal((await authenticatedFetch(`${base}/backend/v1/items/FixtureBloom-1/media`)).status, 200, "proxied item media");
  assert.equal((await authenticatedFetch(`${base}/backend/v1/items/FixtureBloom-1/history`)).status, 200, "proxied item history");
  const session = await (await authenticatedFetch(`${base}/api/auth/session`)).json();
  assert.equal(session.user.name, "fixturecollector");
  assert.equal(session.user.id, "123");
  assert(!JSON.stringify(session).includes("fixture-token"));
  assert(!("email" in session.user) && !("access_token" in session), "minimal public session");
  const signOut = await fetch(`${base}/api/auth/signout`, {
    method: "POST", redirect: "manual",
    headers: { "Content-Type": "application/x-www-form-urlencoded", "X-Auth-Return-Redirect": "1", Cookie: `${sessionCookie}; ${csrfCookie}` },
    body: new URLSearchParams({ csrfToken, callbackUrl: base }),
  });
  assert(signOut.headers.getSetCookie().some((cookie) => cookie.startsWith("authjs.session-token=;") && cookie.includes("Max-Age=0")), "sign-out expires the web cookie");
  assert(authenticatedRequests > 0);
  console.log(`MEASURED: local static landing completed in ${landingMs.toFixed(1)} ms; zero gateway requests (synthetic workstation, not a production SLO)`);
  console.log("PASS: static landing, GitHub session gates, anonymous/invalid/expired-session denial, safe redirects, catalog cursors, filters, activity, exact money, keyed media, proxy bounds and workspace pages");
  smokeDone = true;
  if (keep) console.log(`SYNTHETIC PREVIEW ${base} ; fixture controls ${api} ; media upstream ${mediaUpstream}`);
} catch (error) { console.error(error); console.error(output); stop(); process.exitCode = 1; }
finally { if (!keep) stop(); }
