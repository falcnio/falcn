// Content of the public API documentation (app/(public)/docs). Written from the
// gateway code and api/openapi.json, with response examples trimmed from real
// replies on 2026-12-31. Update it when a route or its limits change.

export type Access = "open" | "site" | "key";
export type Endpoint = {
  method: "GET" | "POST";
  path: string;
  summary: string;
  access: Access;
  params?: [name: string, detail: string][];
  body?: string;
  response?: string;
  notes?: string[];
};
export type Group = { id: string; title: string; intro: string; endpoints: Endpoint[] };

const paging: [string, string][] = [["limit", "1–200, default 50"], ["cursor", "Pass back next_cursor to get the following page"]];

export const groups: Group[] = [
  {
    id: "collections",
    title: "Collections",
    intro: "Gift collections, their supply, floor prices and traits.",
    endpoints: [
      {
        method: "GET", path: "/v1/collections", access: "site", summary: "Collections, a page at a time.",
        params: [["q", "Part of a title, slug prefix or id (up to 256 characters)"], ["listed", "true to keep only collections with listings"], ...paging],
        response: `{
  "collections": [{
    "id": "gift-5167939598143193218",
    "gift_id": "5167939598143193218",
    "slug_prefix": "SakuraFlower",
    "title": "Sakura Flower",
    "issued": 88383,
    "total": 93115,
    "listed_count": 9464,
    "floors": [
      { "market": "telegram", "price": { "currency": "STARS", "amount": "950" } },
      { "market": "telegram", "price": { "currency": "GRAM", "amount": "17.289000000" } }
    ]
  }],
  "next_cursor": "WzUxNjgwNDM4NzU2NTQxNzI3NzMsMV0"
}`,
      },
      {
        method: "GET", path: "/v1/collections:grid", access: "site", summary: "Every collection at once, with counts of models, patterns and backdrops.",
        params: [["listed", "true or false (no other parameter is accepted)"]],
        response: `{
  "collections": [{
    "id": "gift-5167939598143193218",
    "title": "Sakura Flower",
    "issued": 88383,
    "models": 100, "patterns": 256, "backdrops": 80,
    "original": null
  }]
}`,
      },
      { method: "GET", path: "/v1/collections/{id}", access: "key", summary: "One collection. {id} may be the id, slug prefix or gift_id." },
      { method: "GET", path: "/v1/collections/{id}/original", access: "site", summary: "The base Telegram gift a collection upgrades from. original is null until it has been collected." },
      {
        method: "GET", path: "/v1/collections/{id}/attributes", access: "key", summary: "Every model, pattern and backdrop with rarity, counts and floors.",
        params: [["kind", "model, pattern or backdrop (default: all)"]],
        response: `{
  "collection_id": "gift-5167939598143193218",
  "attributes": [{
    "kind": "model", "name": "Aetheris",
    "rarity": { "permille": 11, "tier": null },
    "item_count": 61, "listed_count": 61,
    "floors": [{ "market": "telegram", "price": { "currency": "STARS", "amount": "1714" } }]
  }]
}`,
      },
    ],
  },
  {
    id: "gifts",
    title: "Gifts",
    intro: "Individual gifts: traits, state, listings, history and artwork links.",
    endpoints: [
      {
        method: "GET", path: "/v1/items", access: "site", summary: "Gifts in number order, with simple filters.",
        params: [["collection", "id, slug prefix or gift_id"], ["model, pattern, backdrop", "Exact names, comma-separated"], ["listed", "true or false"], ["market", "telegram, getgems, fragment (comma-separated)"], ["offers", "true adds each gift's current prices"], ...paging],
        notes: ["Unknown parameters are rejected with 400."],
        response: `{
  "items": [{
    "slug": "SakuraFlower-5", "id": 436013, "num": 5,
    "gift_id": "5167939598143193218",
    "model": "Allamanda", "pattern": "Shuriken", "backdrop": "Strawberry"
  }],
  "next_cursor": "WzUxNjc5Mzk1OTgxNDMxOTMyMTgsOV0"
}`,
      },
      {
        method: "GET", path: "/v1/items/{slug}", access: "key", summary: "Everything about one gift. The slug is case-sensitive, such as SakuraFlower-5.",
        response: `{
  "asset_type": "gift", "slug": "SakuraFlower-5", "num": 5,
  "collection": { "title": "Sakura Flower", "issued": 88383 },
  "attributes": {
    "model": { "name": "Allamanda", "rarity": { "permille": 11, "tier": null } },
    "backdrop": { "name": "Strawberry", "colors": { "center": "#dd8e6f", "edge": "#b75a60" } }
  },
  "owner": { "kind": "hidden", "wallet": null },
  "state": "on_chain",
  "nft_address": "0:7f086e42…e40992",
  "listings": [{ "market": "telegram", "price": { "currency": "GRAM", "amount": "…" }, "is_stale": true }]
}`,
      },
      {
        method: "GET", path: "/v1/items/{slug}/history", access: "site", summary: "Recorded events for a gift, oldest first.",
        params: [["limit", "1–200, default 50"], ["cursor", "Event sequence number to continue after"]],
        notes: ["History starts when Falcn first saw the gift, not when it was made.", "Amounts inside payload are whole minor units (nano-GRAM, Stars)."],
        response: `{
  "slug": "SakuraFlower-5",
  "events": [{
    "seq": 2194562,
    "event_type": "item.minted",
    "event_time": "2026-12-28T07:56:46Z",
    "source": "telegram", "finality": "final",
    "payload": { "num": 5, "origin": "upgrade", "custody": "on_chain" }
  }],
  "next_cursor": "2221030"
}`,
      },
      {
        method: "GET", path: "/v1/items/{slug}/media", access: "site", summary: "Links to the gift's picture and animation.",
        notes: ["Links only; the files are not checked or served by Falcn."],
        response: `{
  "status": "hotlink",
  "poster_url": "https://nft.fragment.com/gift/sakuraflower-5.webp",
  "lottie_url": "https://nft.fragment.com/gift/sakuraflower-5.lottie.json",
  "credit": "Gift artwork © Telegram and issuers"
}`,
      },
      {
        method: "POST", path: "/v1/items:batchGet", access: "site", summary: "Up to 500 gifts by slug, in the order asked.",
        body: `{ "slugs": ["SakuraFlower-5", "SakuraFlower-9"] }`,
        notes: ["Known issue: listings here carry no freshness, no second price, and always say is_stale: false. Use /v1/items/{slug} when age matters."],
      },
      { method: "POST", path: "/v1/media:resolve", access: "site", summary: "Picture links for up to 500 slugs.", body: `{ "slugs": ["SakuraFlower-5"] }` },
      {
        method: "POST", path: "/v1/items:refreshTelegram", access: "site", summary: "Checks Telegram's first resale page for a collection right now.",
        body: `{ "collection": "gift-5167939598143193218", "model": ["Allamanda"], "limit": 24 }`,
        notes: ["First page only; a gift missing from it has not necessarily been delisted.", "limit is 1–50; at most 32 names per trait."],
      },
    ],
  },
  {
    id: "search",
    title: "Search",
    intro: "Filter and sort across every indexed gift, with an exact total.",
    endpoints: [
      {
        method: "POST", path: "/v1/items:search", access: "site", summary: "Filtered, sorted search with exact total and optional facet counts.",
        body: `{
  "where": { "and": [
    { "collection": { "in": ["gift-5167939598143193218"] } },
    { "listed": { "eq": true } }
  ] },
  "sort": [{ "field": "listing.price.stars", "dir": "asc" }],
  "page": { "limit": 2 }
}`,
        response: `{
  "items": [{ "slug": "SakuraFlower-7161", "num": 7161, "model": "Hellebore" }],
  "total": 6450,
  "facets": [],
  "next_cursor": "WyI5OTkiLDUxNjc5…"
}`,
        notes: ["Results carry no prices; ask /v1/items with offers=true or the gift itself.", "Unknown fields are rejected with 400."],
      },
    ],
  },
  {
    id: "names",
    title: "Usernames and +888 numbers",
    intro: "Collectible names on the TON blockchain, and usernames that are not NFTs.",
    endpoints: [
      {
        method: "GET", path: "/v1/usernames", access: "key", summary: "Collectible usernames in name order. /v1/numbers is the same for +888 numbers.",
        params: [["state", "for_sale or owned (auction, available and assigned are accepted but empty today)"], ...paging],
      },
      {
        method: "GET", path: "/v1/usernames/{username}", access: "key", summary: "One username: state, owner wallet and sale price. Numbers: /v1/numbers/{number}.",
        response: `{
  "kind": "username", "value": "news",
  "state": "owned",
  "nft_address": "0:af449987…ef9d",
  "owner_wallet": "-1:9ec6e288…7238",
  "price": null,
  "updated_at": "2026-12-27T18:57:38Z"
}`,
      },
      {
        method: "GET", path: "/v1/usernames/{username}/purchase", access: "key", summary: "When and for how much it was last bought, asked from Telegram. Also for numbers.",
        notes: ["Cached up to 6 hours; 20 lookups a minute across everyone."],
        response: `{
  "kind": "username", "value": "news",
  "purchased_at": "2022-11-18T10:16:56Z",
  "price": { "currency": "GRAM", "amount": "994000.000000000" },
  "fiat": { "currency": "USD", "amount": "698477.310000" }
}`,
      },
      {
        method: "GET", path: "/v1/usernames:unowned", access: "key", summary: "For a searched name: it and similar names that are not NFTs, from Fragment's public search.",
        params: [["q", "4–32 letters, digits or underscores (required)"]],
        notes: ["There is no list of all such names; results exist only for a search.", "Cached 10 minutes; 20 searches a minute across everyone."],
        response: `{
  "query": "durov",
  "results": [{ "username": "durov", "status": "taken" }],
  "source": "fragment.com",
  "observed_at": "2026-12-31T06:31:35Z"
}`,
      },
    ],
  },
  {
    id: "service",
    title: "Coverage, rates and service",
    intro: "What the index knows, and whether it is working.",
    endpoints: [
      {
        method: "GET", path: "/v1/coverage", access: "key", summary: "How many issued gifts are indexed, per collection.",
        response: `{
  "totals": { "collections": 152, "issued": null, "known": null },
  "collections": [{ "id": "gift-5167939598143193218", "issued": 88383, "known": 9464, "coverage_ratio": 0.107 }]
}`,
      },
      {
        method: "GET", path: "/v1/fx", access: "site", summary: "Latest stored exchange rate for GRAM and Stars.",
        params: [["currency", "GRAM, STARS or TON"]],
        notes: ["No rate source is connected yet, so ticks is empty and dollar sorting returns nothing."],
        response: `{ "ticks": [], "generated_at": "2026-12-31T06:31:31Z" }`,
      },
      { method: "GET", path: "/v1/status", access: "key", summary: "Service status and feature flags.", notes: ["live_ingestion always reads false today."] },
      { method: "GET", path: "/v1/schema", access: "open", summary: "The OpenAPI 3.1 document." },
      { method: "GET", path: "/health/live", access: "open", summary: "The process is running." },
      { method: "GET", path: "/health/ready", access: "open", summary: "The data is ready to serve." },
    ],
  },
];

export const data: [title: string, detail: string, source: string][] = [
  ["Gift collections", "152 catalog entries: title, supply, floor prices, models, patterns and backdrops with rarity and backdrop colours.", "Telegram and TON"],
  ["Individual gifts", "About 920,000 of roughly 12.2 million issued (about 7%): number, traits, state, NFT address and current listings.", "Telegram and TON"],
  ["Prices and listings", "About 919,000 active listings: Telegram resale in Stars or GRAM, Getgems and Fragment in GRAM.", "Telegram and TON"],
  ["Activity", "First sighting, new listings, price changes and removals, from the moment Falcn saw each gift.", "Falcn's event log"],
  ["Usernames", "About 768,000 collectible usernames with owner wallet; 17,697 had a sale price.", "TON"],
  ["+888 numbers", "136,566 anonymous numbers with owner wallet; 260 had a sale price.", "TON"],
  ["Last purchase", "Date and price a username or number was bought, looked up when asked.", "Telegram"],
  ["Names that are not NFTs", "Available, taken or unavailable, with the minimum bid, for a name you search.", "Fragment"],
  ["Pictures", "Links to artwork on Fragment. Falcn does not copy or serve the files, and grants no right to reuse them.", "Fragment"],
];

export const never = [
  "Who sent or received a gift, or the message with it",
  "A Telegram owner's identity (only public wallet addresses)",
  "Who bid in an auction",
  "Price predictions or value estimates",
];

export const limits = [
  ["Not the whole market", "Gifts are mostly found through resale lists, so one never listed is probably missing. A 404 does not mean it does not exist."],
  ["Saved, not live", "Most values are what was last observed. Check checked_at, updated_at and is_stale."],
  ["Old listings can linger", "A gift sold on Getgems or Fragment may still show as listed. listed_at is when Falcn first saw it, not when it was listed."],
  ["One price currency", "Price filters, sorts and floors use a listing's main price only; a second currency is shown on the gift itself."],
  ["No dollar rates yet", "The exchange-rate endpoint is empty."],
];
