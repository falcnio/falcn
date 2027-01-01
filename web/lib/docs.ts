// Content of the public API documentation (app/(public)/docs). Written from the
// gateway code and api/openapi.json, with response examples trimmed from real
// replies on 2026-12-31. Update it when a route or its limits change. Keep the
// words plain and the sentences short.

/** The public address. Keys are made on the website's account page. */
export const API_BASE = "https://lochin.trqsh.uz/api";

export type Access = "open" | "site" | "key" | "web";
export type Row = [name: string, meaning: string];
export type Endpoint = {
  method: "GET" | "POST";
  path: string;
  title: string;
  summary: string;
  access: Access;
  /** A real example that a signed-in reader can open. */
  tryPath?: string;
  params?: Row[];
  returns?: Row[];
  body?: string;
  response?: string;
  notes?: string[];
};
export type Group = { id: string; title: string; intro: string; endpoints: Endpoint[] };

const paging: Row[] = [["limit", "How many to return. 1–200. Normally 50."], ["cursor", "For the next page: send back next_cursor."]];
const nextCursor: Row = ["next_cursor", "Use it to get the next page. null means no more."];
const nameFields: Row[] = [
  ["kind, value", "username or number, and the name itself."],
  ["state", "for_sale or owned."],
  ["owner_wallet", "The owner's TON wallet. null if unknown."],
  ["price", "Sale price. null if not for sale."],
  ["nft_address", "The name's address on TON."],
  ["updated_at", "When this was last read."],
];

export const groups: Group[] = [
  {
    id: "collections",
    title: "Collections",
    intro: "A collection is one kind of gift, such as Sakura Flower.",
    endpoints: [
      {
        method: "GET", path: "/v1/collections", access: "site", title: "Find collections",
        summary: "A list of collections. You can search by name.",
        tryPath: "v1/collections?q=sakura",
        params: [["q", "Part of a name. Up to 256 characters."], ["listed", "true: only collections with gifts on sale."], ...paging],
        returns: [["id", "Falcn's id for the collection."], ["gift_id", "Telegram's number for this gift."], ["slug_prefix", "The start of every gift link, such as SakuraFlower."], ["title", "The name. null if we do not have it."], ["issued, total", "Made so far, and the most that can be made."], ["listed_count", "How many gifts are on sale."], ["floors", "The lowest price in each currency."], nextCursor],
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
        method: "GET", path: "/v1/collections:grid", access: "site", title: "All collections at once",
        summary: "Every collection, with how many traits each has.",
        tryPath: "v1/collections:grid",
        params: [["listed", "true or false. No other input is allowed."]],
        returns: [["models, patterns, backdrops", "How many different ones we have seen."], ["original", "The plain gift it upgrades from, with its Stars price. null if not collected."]],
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
      {
        method: "GET", path: "/v1/collections/{id}", access: "key", title: "One collection",
        summary: "The same facts for a single collection.",
        params: [["id", "The id, slug prefix or gift_id."]],
      },
      {
        method: "GET", path: "/v1/collections/{id}/original", access: "site", title: "The plain gift behind a collection",
        summary: "The unupgraded Telegram gift.",
        tryPath: "v1/collections/gift-5167939598143193218/original",
        returns: [["original", "Sticker id, file type, Stars price and when it was seen. null if not collected."]],
      },
      {
        method: "GET", path: "/v1/collections/{id}/attributes", access: "key", title: "Models, patterns and backdrops",
        summary: "Every trait in a collection, with rarity and lowest price.",
        params: [["kind", "model, pattern or backdrop. Leave out for all."]],
        returns: [["kind, name", "Which trait it is."], ["rarity.permille", "Out of 1000. 11 means 1.1%."], ["rarity.tier", "uncommon, rare, epic or legendary, when used instead."], ["colors", "Backdrop colours."], ["item_count, listed_count", "Gifts with this trait, and how many are on sale."], ["telegram_listed_count", "How many are on sale on Telegram."], ["floors", "Lowest price for this trait."], ["media", "Models and patterns: tgs_url, json_url and image_url of the art. Left out until we have copied it."]],
        response: `{
  "collection_id": "gift-5167939598143193218",
  "attributes": [{
    "kind": "model", "name": "Aetheris",
    "rarity": { "permille": 11, "tier": null },
    "item_count": 61, "listed_count": 61, "telegram_listed_count": 61,
    "floors": [{ "market": "telegram", "price": { "currency": "STARS", "amount": "1714" } }]
  }]
}`,
      },
      {
        method: "GET", path: "/v1/media/gifts", access: "key", title: "Plain gifts and their animations",
        summary: "The ordinary Telegram gifts, before they become collectibles.",
        returns: [["gift_id, title, stars", "Which gift it is and its price in Stars."], ["limited, sold_out", "Whether it was limited, and is gone."], ["media", "tgs_url, json_url and image_url. Add them to the API address."], ["observed_at", "When Telegram was last asked."]],
      },
      {
        method: "GET", path: "/v1/media/traits/{gift_id}/{kind}/{name}/{format}", access: "open", title: "A model's or pattern's art",
        summary: "The artwork file itself. No key needed.",
        params: [["gift_id", "The collection's number."], ["kind", "model or pattern."], ["name", "Its exact name."], ["format", "tgs, json or image."]],
        returns: [["file", "The animation or still picture."]],
        notes: ["Plain gifts work the same way: /v1/media/gifts/{gift_id}/{format}."],
      },
    ],
  },
  {
    id: "gifts",
    title: "Gifts",
    intro: "One gift is one item, with its own number, such as Sakura Flower #5.",
    endpoints: [
      {
        method: "GET", path: "/v1/items", access: "site", title: "List gifts",
        summary: "Gifts in number order. You can filter them.",
        tryPath: "v1/items?collection=SakuraFlower&listed=true&offers=true&limit=3",
        params: [["collection", "id, slug prefix or gift_id."], ["model, pattern, backdrop", "Exact names. Use commas for several."], ["listed", "true: only gifts on sale. false: only the rest."], ["market", "telegram, getgems or fragment."], ["offers", "true: also return prices."], ["owner_wallet", "Only on-chain gifts owned by this TON address."], ...paging],
        returns: [["slug", "The gift's link name. Case matters."], ["num", "Its number in the collection."], ["model, pattern, backdrop", "Its three traits."], ["offers", "Only with offers=true: market, price, a second price, time seen, is_stale and the USD reference for GRAM."], nextCursor],
        notes: ["An input we do not know gives an error."],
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
        method: "GET", path: "/v1/items/{slug}", access: "key", title: "Everything about one gift",
        summary: "Traits, owner type, state, listings and pictures.",
        params: [["slug", "Such as SakuraFlower-5."]],
        returns: [["collection", "The collection it belongs to."], ["attributes", "Model, pattern and backdrop, with rarity."], ["owner", "kind (hidden, ton_wallet, telegram_peer) and wallet. A wallet only for TON owners; for a gift on sale it is the seller. A gift with an NFT can still be held in Telegram: then state is in_telegram and there is no wallet. May add label (the wallet’s public name), is_contract and checked_at (when owners were last compared with the chain)."], ["state", "in_telegram, hosted, on_chain, market_escrow, burned or unknown."], ["nft_address", "Address on TON, if it is an NFT."], ["listings", "Market, native prices, listed_at, is_stale and USD equivalents for GRAM."], ["checked_at, updated_at", "When we last looked, and last changed it."]],
        response: `{
  "asset_type": "gift", "slug": "SakuraFlower-5", "num": 5,
  "collection": { "title": "Sakura Flower", "issued": 88383 },
  "attributes": {
    "model": { "name": "Allamanda", "rarity": { "permille": 11, "tier": null } },
    "backdrop": { "name": "Strawberry", "colors": { "center": "#dd8e6f", "edge": "#b75a60" } }
  },
  "owner": { "kind": "ton_wallet", "wallet": "0:5d5aa7b0…1f3c", "is_contract": false, "checked_at": "2026-12-31T12:00:00Z" },
  "state": "on_chain",
  "nft_address": "0:7f086e42…e40992",
  "listings": [{ "market": "telegram", "price": { "currency": "GRAM", "amount": "…" }, "is_stale": true }]
}`,
      },
      {
        method: "GET", path: "/v1/items/{slug}/history", access: "site", title: "What happened to a gift",
        summary: "Events we recorded, oldest first.",
        tryPath: "v1/items/SakuraFlower-5/history",
        params: [["limit", "1–200. Normally 50."], ["cursor", "Send back next_cursor."]],
        returns: [["event_type", "item.minted (first seen), listing.created, listing.price_changed or listing.removed."], ["event_time", "When we saw it."], ["source", "telegram or ton."], ["finality", "pending or final."], ["payload", "Extra details. Its shape can change. Amounts are in the smallest unit."]],
        notes: ["History starts when we first saw the gift, not when it was made.", "Past transfers read for /ownership also appear here, with basis history in the payload, in the order we recorded them."],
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
        method: "GET", path: "/v1/items/{slug}/ownership", access: "key", title: "Every owner of an on-chain gift",
        summary: "When the gift was made on TON and every change of holder since, from the blockchain.",
        params: [["slug", "Such as SakuraFlower-5."]],
        returns: [["holder", "Who holds the NFT now. kind can be wallet, sale, auction or telegram."], ["seller", "Who listed it, while a marketplace's contract holds it."], ["minted_at", "When the NFT was made."], ["changes", "Newest first: kind (mint, transfer, listed, unlisted, sold), at, from, to, tx_hash and, when Fragment showed one, price."], ["complete", "false when some changes may be missing."], ["observed_at, stored", "When the blockchain was read. stored: true when it could not be read just now."]],
        notes: ["Only for gifts with an nft_address. Others give an error.", "The first request for a gift reads the blockchain, so it can be slow or answer 429. Try again after Retry-After."],
        response: `{
  "slug": "SakuraFlower-5",
  "nft_address": "0:7f086e42…e40992",
  "holder": { "address": "0:5d5aa7b0…1f3c", "kind": "wallet", "name": "example.ton" },
  "minted_at": "2026-06-29T10:36:40Z",
  "changes": [
    { "kind": "transfer", "at": "2026-08-26T16:08:12Z", "from": { "address": "0:d5a2…" }, "to": { "address": "0:5d5a…" }, "tx_hash": "…", "trace_id": "…" },
    { "kind": "mint", "at": "2026-06-29T10:36:40Z", "to": { "address": "0:d5a2…" }, "tx_hash": "…", "trace_id": "…" }
  ],
  "complete": true,
  "source": "toncenter.com",
  "observed_at": "2027-01-01T12:00:00Z"
}`,
      },
      {
        method: "GET", path: "/v1/items/{slug}/media", access: "site", title: "A gift's picture",
        summary: "Links to its image and animation.",
        tryPath: "v1/items/SakuraFlower-5/media",
        returns: [["poster_url", "Still image."], ["lottie_url", "Animation."], ["credit", "Who to credit."]],
        notes: ["These are links only. Falcn does not host or check the files."],
        response: `{
  "status": "hotlink",
  "poster_url": "https://nft.fragment.com/gift/sakuraflower-5.webp",
  "lottie_url": "https://nft.fragment.com/gift/sakuraflower-5.lottie.json",
  "credit": "Gift artwork © Telegram and issuers"
}`,
      },
      {
        method: "POST", path: "/v1/items:prices", access: "key", title: "Refresh gift prices",
        summary: "Read the latest recorded offers for up to 500 gifts in one request.",
        params: [["slugs", "Exact gift slugs. Case matters."]],
        returns: [["items", "One entry per known slug. An empty offers array means no active listing."], ["price_usd, price_2_usd", "Exact USD decimals for the corresponding GRAM amounts, when a current rate is available."], ["usd_rate", "The rate used, its source and observation time."]],
        body: `{ "slugs": ["SakuraFlower-5", "SakuraFlower-9"] }`,
      },
      {
        method: "POST", path: "/v1/items:batchGet", access: "site", title: "Many gifts in one call",
        summary: "Full facts for up to 500 gifts.",
        params: [["slugs", "A list of 1–500 gift slugs."]],
        returns: [["requested, found", "How many you asked for, and how many we have."], ["entries", "One per slug, in your order. item is null if unknown."]],
        body: `{ "slugs": ["SakuraFlower-5", "SakuraFlower-9"] }`,
      },
      {
        method: "POST", path: "/v1/media:resolve", access: "site", title: "Many pictures in one call",
        summary: "Picture links for up to 500 gifts.",
        params: [["slugs", "A list of 1–500 gift slugs."]],
        returns: [["entries", "slug and media. media is null if unknown."]],
        body: `{ "slugs": ["SakuraFlower-5"] }`,
      },
      {
        method: "POST", path: "/v1/items:refreshTelegram", access: "web", title: "Check Telegram now",
        summary: "Looks at Telegram's resale page this moment.",
        params: [["collection", "Required."], ["limit", "Required. 1–50."], ["model, pattern, backdrop", "Optional lists, up to 32 names each."]],
        returns: [["items", "Gifts with their Telegram price."], ["observed_at", "When Telegram was asked."], ["has_more", "There are more pages we did not read."]],
        notes: ["Only the first page. A missing gift has not always been delisted."],
        body: `{ "collection": "gift-5167939598143193218", "model": ["Allamanda"], "limit": 24 }`,
      },
    ],
  },
  {
    id: "search",
    title: "Search",
    intro: "Search all gifts at once. Sort by price or number.",
    endpoints: [
      {
        method: "POST", path: "/v1/items:search", access: "site", title: "Search gifts",
        summary: "Filter, sort and count across every gift we have.",
        params: [["where", "Your conditions. See “How to search”."], ["sort", "One sort: num, listing.price.stars or listing.price.gram."], ["page", "limit (1–200) and cursor."], ["offers", "Set true to include prices with each gift."], ["facets", "Optional counts per model, pattern, backdrop, market or collection."]],
        returns: [["items", "Matching gifts with optional offers."], ["total", "The exact number of matches."], ["facets", "Counts and lowest prices, if you asked."], nextCursor],
        notes: ["A market and a currency in the same “and” must be met by one listing, and price sorting uses only those listings.", "GRAM includes listings that show a GRAM price second. Stars counts only a listing’s main price.", "USD sorting uses the projection recorded at listing time. Displayed USD equivalents use the current rate."],
        body: `{
  "where": { "and": [
    { "collection": { "in": ["gift-5167939598143193218"] } },
    { "listed": { "eq": true } }
  ] },
  "offers": true,
  "sort": [{ "field": "listing.price.stars", "dir": "asc" }],
  "page": { "limit": 2 }
}`,
        response: `{
  "items": [{ "slug": "SakuraFlower-7161", "num": 7161, "model": "Hellebore" }],
  "total": 6450,
  "facets": [],
  "next_cursor": "WyI5OTkiLDUxNjc5…"
}`,
      },
    ],
  },
  {
    id: "names",
    title: "Usernames and +888 numbers",
    intro: "Collectible names are NFTs on TON. Other usernames are not.",
    endpoints: [
      {
        method: "GET", path: "/v1/usernames", access: "key", title: "List usernames",
        summary: "Collectible usernames, in name order.",
        params: [["state", "for_sale or owned."], ...paging],
        returns: [["names", "A list of names. See the next entry for the fields."], nextCursor],
      },
      {
        method: "GET", path: "/v1/usernames/{username}", access: "key", title: "Who owns a username",
        summary: "State, owner wallet and price.",
        params: [["username", "With or without @."]],
        returns: nameFields,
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
        method: "GET", path: "/v1/usernames/{username}/purchase", access: "key", title: "What it was bought for",
        summary: "The last purchase date and price, from Telegram.",
        returns: [["purchased_at", "When it was bought."], ["price", "Paid, in GRAM."], ["fiat", "About the same in dollars, when Telegram says."], ["observed_at", "When we asked."]],
        notes: ["20 lookups a minute for everyone together. Saved for up to 6 hours."],
        response: `{
  "kind": "username", "value": "news",
  "purchased_at": "2022-11-18T10:16:56Z",
  "price": { "currency": "GRAM", "amount": "994000.000000000" },
  "fiat": { "currency": "USD", "amount": "698477.310000" }
}`,
      },
      {
        method: "GET", path: "/v1/numbers", access: "key", title: "List +888 numbers",
        summary: "The same as usernames, for numbers.",
        params: [["state", "for_sale or owned."], ...paging],
      },
      {
        method: "GET", path: "/v1/numbers/{number}", access: "key", title: "Who owns a number",
        summary: "State, owner wallet and price.",
        params: [["number", "Such as 88800000000."]],
        returns: nameFields,
      },
      {
        method: "GET", path: "/v1/numbers/{number}/purchase", access: "key", title: "What a number was bought for",
        summary: "Date and price, from Telegram.",
      },
      {
        method: "GET", path: "/v1/usernames/{username}/fragment", access: "key", title: "Bids, owners and offers",
        summary: "One name as Fragment shows it, with the TON wallets.",
        params: [["username", "4–32 letters, numbers or _."]],
        returns: [["status", "Its state on Fragment."], ["highest_bid, minimum_bid, bid_step", "For an auction."], ["bids[], ownership[], offers[]", "Price, time and wallet of each."], ["more_bids", "Older bids exist on Fragment."]],
        notes: ["Histories keep every entry we have seen. Fragment shows only the newest 10 at a time.", "20 reads a minute. Saved."],
        response: `{
  "username": "voidx0",
  "status": "auction",
  "highest_bid": { "currency": "GRAM", "amount": "10.000000000" },
  "minimum_bid": { "currency": "GRAM", "amount": "11.000000000" },
  "bids": [{
    "price": { "currency": "GRAM", "amount": "10.000000000" },
    "at": "2026-12-31T15:47:32Z",
    "wallet": { "address": "EQ…" }
  }],
  "more_bids": false
}`,
      },
      {
        method: "GET", path: "/v1/numbers:search", access: "key", title: "Numbers on auction, for sale or sold",
        summary: "Search a number, or list a market state.",
        params: [["q", "A whole number, or with a status part of one."], ["status", "auction, for_sale or sold. A list needs one."]],
        returns: [["results[].number", "The number."], ["results[].status", "Its state on Fragment."], ["results[].price", "Minimum bid, asking price or sale price."]],
        notes: ["Fragment's first page only.", "Shares the 20 reads a minute with usernames."],
      },
      {
        method: "GET", path: "/v1/numbers/{number}/fragment", access: "key", title: "A number's bids and owners",
        summary: "One number as Fragment shows it, with the TON wallets.",
        params: [["number", "Such as 88801920168."]],
        returns: [["status", "Its state on Fragment."], ["bids[], ownership[]", "Price, time and wallet of each."]],
      },
      {
        method: "GET", path: "/v1/numbers:stored", access: "key", title: "Every number we have kept",
        summary: "Numbers read from Fragment, from our own database.",
        params: [["status", "auction, for_sale or sold. Optional."], ["after", "next from the previous page."], ["limit", "1–500, 100 by default."]],
        returns: [["results[].number", "The number."], ["results[].seen_at", "When it was last seen."], ["next", "Present when there is more."]],
      },
      {
        method: "GET", path: "/v1/usernames:stored", access: "key", title: "Every name we have kept",
        summary: "Usernames read from Fragment, from our own database.",
        params: [["status", "available, auction, for_sale, sold, taken or unavailable. Optional."], ["after", "next from the previous page."], ["limit", "1–500, 100 by default."]],
        returns: [["results[].username", "The name."], ["results[].status", "Its state when last seen."], ["results[].seen_at", "When that was."], ["next", "Present when there is more."]],
        notes: ["An entry is as it was last seen. An auction may have ended since."],
        response: `{
  "results": [{ "username": "voidx0", "status": "auction", "price": { "currency": "GRAM", "amount": "11.000000000" }, "seen_at": "2027-01-01T05:30:00Z" }]
}`,
      },
      {
        method: "GET", path: "/v1/usernames:search", access: "key", title: "Auctions, sales and any name's state",
        summary: "Search a name, or list what is on auction, for sale or sold.",
        params: [["q", "4–32 letters, numbers or _. Leave it out to list."], ["status", "available, auction, for_sale, sold, taken or unavailable. A list needs auction, for_sale or sold."]],
        returns: [["results[].username", "The name."], ["results[].status", "Its state on Fragment."], ["results[].price", "Minimum bid, asking price or sale price."], ["results[].ends_at", "When an auction or sale offer ends."], ["results[].sold_at", "When it sold."], ["source", "fragment.com."]],
        notes: ["A list holds Fragment's first page only, at most 500 names.", "20 reads a minute. Saved for 1 minute."],
        response: `{
  "query": "voidx0",
  "results": [{
    "username": "voidx0",
    "status": "auction",
    "price": { "currency": "GRAM", "amount": "11.000000000" },
    "ends_at": "2027-01-07T15:47:32Z"
  }],
  "source": "fragment.com",
  "observed_at": "2027-01-01T05:30:00Z"
}`,
      },
      {
        method: "GET", path: "/v1/usernames:unowned", access: "key", title: "Is a username free?",
        summary: "For a name you type: it and similar names that are not NFTs.",
        params: [["q", "Required. 4–32 letters, numbers or _."]],
        returns: [["results[].username", "The name."], ["results[].status", "available, taken or unavailable."], ["results[].minimum_bid", "The lowest bid, for available names."], ["source", "fragment.com."]],
        notes: ["There is no list of all free names. You have to search.", "20 searches a minute. Saved for 10 minutes."],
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
    intro: "How much we have, and whether the service is well.",
    endpoints: [
      {
        method: "GET", path: "/v1/coverage", access: "key", title: "How complete is the data",
        summary: "For each collection: how many gifts we have.",
        returns: [["issued", "Gifts that exist."], ["known", "Gifts we have."], ["coverage_ratio", "known ÷ issued. 0.1 means 10%."], ["gap_count", "How many we are missing."]],
        response: `{
  "totals": { "collections": 152, "issued": null, "known": null },
  "collections": [{ "id": "gift-5167939598143193218", "issued": 88383, "known": 9464, "coverage_ratio": 0.107 }]
}`,
      },
      {
        method: "GET", path: "/v1/fx", access: "key", title: "Exchange rates",
        summary: "USD reference rates for GRAM and USDT. Stars appear when available.",
        tryPath: "v1/fx",
        params: [["currency", "GRAM, USDT, STARS or TON. Use GRAM,USDT for both prices."]],
        returns: [["ticks", "Use usd_per_major_unit for the full decimal rate. usd_micro_per_major_unit is rounded to millionths of a dollar."], ["usd_stale", "The rate is more than 5 minutes old."]],
        notes: ["USDT uses Kraken’s USD midpoint. GRAM uses the lower of Kraken’s direct USD midpoint and Binance’s GRAM/USDT midpoint converted with Kraken’s USDT rate. An absent rate is unavailable. The public /api/rates snapshot refreshes once a second."],
        response: `{
  "ticks": [
    { "currency": "GRAM", "usd_micro_per_major_unit": "679707", "usd_per_major_unit": "0.6797072175", "source": "median:binance-gramusdt-kraken-usdtusd+kraken-tonusd", "observed_at": "2026-12-31T17:49:20Z", "usd_stale": false },
    { "currency": "USDT", "usd_micro_per_major_unit": "998835", "usd_per_major_unit": "0.998835", "source": "kraken-usdtusd", "observed_at": "2026-12-31T17:49:20Z", "usd_stale": false }
  ],
  "generated_at": "2026-12-31T17:49:21Z"
}`,
      },
      {
        method: "GET", path: "/v1/status", access: "key", title: "Service status",
        summary: "Is it running, and what is switched on.",
        notes: ["live_ingestion always says false for now."],
      },
      {
        method: "GET", path: "/v1/schema", access: "open", title: "The machine-readable description",
        summary: "An OpenAPI 3.1 file for code tools.",
        tryPath: "v1/schema",
      },
      {
        method: "GET", path: "/health/live", access: "open", title: "Is it alive",
        summary: "Answers ok if the program runs.",
      },
      {
        method: "GET", path: "/health/ready", access: "open", title: "Is it ready",
        summary: "Answers ready when data can be read.",
      },
    ],
  },
];

export const tasks: { title: string; text: string; tryPath?: string; code?: string; link?: [href: string, label: string] }[] = [
  { title: "Find a collection", text: "Search by name.", tryPath: "v1/collections?q=sakura" },
  { title: "See gifts on sale, with prices", text: "Change the collection name to the one you want.", tryPath: "v1/items?collection=SakuraFlower&listed=true&offers=true&limit=5" },
  {
    title: "Find the cheapest gifts", text: "Search by price, then ask for the prices. Paste this in your browser console on this site.",
    code: `const post = (path, body) => fetch("/backend/v1/" + path, {
  method: "POST",
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify(body),
}).then((r) => r.json());

const found = await post("items:search", {
  where: { collection: { in: ["gift-5167939598143193218"] } },
  sort: [{ field: "listing.price.stars", dir: "asc" }],
  page: { limit: 5 },
});
const full = await post("items:batchGet", { slugs: found.items.map((i) => i.slug) });
full.entries.forEach((e) => console.log(e.slug, e.item.listings.map((l) => l.price)));`,
  },
  { title: "See a gift's history", text: "Change the slug in the link.", tryPath: "v1/items/SakuraFlower-5/history" },
  { title: "Get a gift's picture", text: "You get links to the image and animation.", tryPath: "v1/items/SakuraFlower-5/media" },
  { title: "Check a username or number", text: "Use the website. The API for this needs a key.", link: ["/usernames", "Open usernames"] },
];

export const words: Row[] = [
  ["Gift", "A collectible Telegram gift. Each one has a number."],
  ["Collection", "All gifts of one kind."],
  ["Model, pattern, backdrop", "The three looks of a gift. Rarer looks usually cost more."],
  ["Slug", "A gift's link name, such as SakuraFlower-5."],
  ["Listing", "A gift put up for sale."],
  ["Floor", "The lowest price on sale right now, as far as we have seen."],
  ["Stars", "Telegram's in-app currency."],
  ["GRAM", "The TON coin."],
  ["Wallet", "An address that holds coins and NFTs on TON."],
  ["NFT", "A record on the TON blockchain that someone owns."],
];

export const data: [title: string, detail: string, source: string][] = [
  ["Collections", "152 entries: supply, lowest prices and every model, pattern and backdrop.", "Telegram and TON"],
  ["Gifts", "About 920,000 of roughly 12.2 million made (about 7%).", "Telegram and TON"],
  ["Prices", "About 919,000 gifts on sale. Telegram in Stars or GRAM. Getgems and Fragment in GRAM.", "Telegram and TON"],
  ["History", "What we saw happen to each gift, since we first saw it.", "Falcn"],
  ["Usernames", "About 768,000 with owner wallets. 17,697 had a sale price.", "TON"],
  ["+888 numbers", "136,566 with owner wallets. 260 had a sale price.", "TON"],
  ["Last purchase", "When a name was bought, and for how much.", "Telegram"],
  ["Free usernames", "Available, taken or unavailable, with the lowest bid.", "Fragment"],
  ["Pictures", "Links to artwork. We do not copy the files, and give no right to reuse them.", "Fragment"],
];

export const never = [
  "Who sent or received a gift, or its message",
  "A person's Telegram identity (only public wallet addresses)",
  "Who bid in an auction",
  "Price guesses or value estimates",
];

export const errors: [code: string, means: string, todo: string][] = [
  ["400", "Something in your request is wrong.", "Read the detail text and fix it."],
  ["401", "Your key is missing or wrong.", "Check the X-API-Key header, or make a new key."],
  ["403", "Your key may not use this address.", "Use it on the website instead."],
  ["404", "We do not have it. It may still exist.", "Check the spelling and capital letters."],
  ["429", "Too fast, or today's quota is used up.", "Wait the seconds in Retry-After."],
  ["503", "We could not read the data just now.", "Try again in a few seconds."],
];

export const limits: Row[] = [
  ["Not everything is here", "We find gifts mostly through sale lists. A gift never listed is probably missing."],
  ["It is saved, not live", "Check checked_at, updated_at and is_stale to see how old a value is."],
  ["Sold gifts can linger", "A gift sold on Getgems or Fragment may still show as on sale."],
  ["“listed_at” is when we saw it", "It is not when the seller listed the gift."],
  ["Price sort uses one currency", "A second price shows on the gift itself, but is not used to sort or filter."],
  ["No dollar rates yet", "The exchange-rate list is empty."],
];
