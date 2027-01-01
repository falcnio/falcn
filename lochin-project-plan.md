# Lochin — Telegram NFT Data Platform

**Project plan and system design · v0.2 (draft for technical review)**

| | |
|---|---|
| Brand | **Lochin** — Uzbek for "falcon": speed and keen sight (pronounced "lo-chin"). The product name never contains the word "Telegram" (§16, §22). Domain, handle and trademark checks are pending (§22). |
| Date | 2026-12-03 |
| Approved scope amendment | 2026-12-05: one dedicated Telegram account/session for current Phase 0 planning; additional accounts are not an exit prerequisite. See [ADR 0025](docs/decisions/0025-single-account-telegram-budget.md). |
| Scope | All Telegram collectibles: **collectible gifts**, **usernames**, **anonymous +888 numbers** |
| Core deliverables | Public and partner **API** · **filter and search engine** · **Memory** (full history and daily snapshots) · **media and animation service** · web app, Mini App, bot |
| Audience | Engineering, product, partner technical leads |
| Evidence legend | ✅ confirmed in primary documentation or a cited source · ⚠️ assumption or estimate that must be validated in Phase 0 |

---

## Contents

0. [TL;DR](#0-tldr)
1. [Vision and goals](#1-vision-and-goals)
2. [Context and landscape](#2-context-and-landscape)
3. [Scope and domain overview](#3-scope-and-domain-overview)
4. [Requirements](#4-requirements)
5. [Architecture](#5-architecture)
6. [Data sources and ingestion](#6-data-sources-and-ingestion)
7. [Canonical data model](#7-canonical-data-model)
8. [Memory: history and daily snapshots](#8-memory-history-and-daily-snapshots)
9. [Filter and search system](#9-filter-and-search-system)
10. [Media and animation service](#10-media-and-animation-service)
11. [Public API](#11-public-api)
12. [Partner integration](#12-partner-integration)
13. [Freshness and real-time delivery](#13-freshness-and-real-time-delivery)
14. [Performance engineering](#14-performance-engineering)
15. [Infrastructure and deployment](#15-infrastructure-and-deployment)
16. [Security, privacy and compliance](#16-security-privacy-and-compliance)
17. [Observability and data quality](#17-observability-and-data-quality)
18. [Testing and benchmarking](#18-testing-and-benchmarking)
19. [Product surfaces](#19-product-surfaces)
20. [Roadmap and milestones](#20-roadmap-and-milestones)
21. [Risk register](#21-risk-register)
22. [Decisions and open questions](#22-decisions-and-open-questions)
- [Appendix A. API examples](#appendix-a-api-examples)
- [Appendix B. Redis key schema](#appendix-b-redis-key-schema)
- [Appendix C. Telegram schema watchlist](#appendix-c-telegram-schema-watchlist)
- [Appendix D. Repository layout](#appendix-d-repository-layout)
- [Appendix E. Glossary](#appendix-e-glossary)
- [Appendix F. References](#appendix-f-references)

---

## 0. TL;DR

**What we build.** Lochin is an API-first data platform for every Telegram NFT. It indexes collectible gifts, usernames and +888 numbers from Telegram's official API, the TON blockchain, marketplaces and partners. It remembers every change forever and snapshots the whole universe every day. It lets anyone filter by any combination of attributes in milliseconds. It serves each item's **animation and media through the same API**. And it shares all of this with other marketplaces (MRKT-style) through pull, push, streaming, bulk snapshots and two-way ingest.

**Why now.** On 2026-11-13 the market had 125 upgraded gift collections, 7,940 models and 12.07 million items, traded across eight venues with about 1.91 million sales in 30 days (≈ 40.8 M Gram, ≈ $44.8 M). Two venues carry 78.2% of volume. On 2026-11-26 Telegram moved peer-to-peer gift sales and offers onto TON smart contracts and cut its fee from 10% to 2%. The data is fragmented, voluminous and changing fast — the right moment for a neutral, complete, fast data layer. (Sources in Appendix F.)

**Five design bets.**

1. **Chain-first, Telegram-complemented.** TON events are the real-time backbone; Telegram's official API fills in what the chain cannot see (off-chain custody, attribute catalogs, Telegram-market listings, auctions).
2. **Event-sourced Memory.** Every observed change is an immutable event. Current state, analytics, search indexes and partner feeds are projections that can be rebuilt. A full snapshot is published every day.
3. **A purpose-built filter engine.** Dictionary-encoded attributes plus Roaring bitmaps in memory, with first-class *facet floors* (cheapest listing per attribute value), behind an interface that lets us start on Typesense and swap in our own engine when benchmarks demand it.
4. **Media as data.** Animations are versioned, content-addressed, CDN-delivered assets exposed in the API, and refreshed automatically when upstream art changes.
5. **A partner plane.** Changefeed, webhooks, streaming, bulk snapshots and a two-way *ingest* API, so marketplaces can both consume Lochin and contribute their own listings and sales without anyone scraping anyone.

**Targets for v1.**

| Area | Target ⚠️ |
|---|---|
| Completeness | 100% of issued gift supply known, published per collection at `/v1/coverage` |
| Filter query (uncached, full universe, ≤ 5 facets) | p50 ≤ 15 ms · p95 ≤ 60 ms · p99 ≤ 150 ms (server side) |
| Chain event → API | p95 ≤ 5 s |
| Telegram-market listing change → API | p95 ≤ 15 s (top collections ≤ 5 s) |
| New item → animation ready | p95 ≤ 10 s for listed items |
| Daily snapshot | published by 00:30 UTC, checksummed, 100% success |
| API availability | 99.95% monthly |

**Plan.** Four phases, about 12 weeks to a production-grade v1; a public MVP in about 3 weeks (§20).

**Top risks.** Telegram access constraints and terms (§16), no official API at the largest venues, media licensing, and Telegram's flood-wait ceilings. Mitigations: chain-first design, partner ingest instead of scraping, compliance by design, and an adaptive scheduler (§21).

---

## 1. Vision and goals

### 1.1 Vision

Build the **fastest, most complete and most convenient data layer for Telegram NFTs**: one canonical, continuously verified dataset that marketplaces, analytics tools, bots and collectors can query, filter, subscribe to and mirror — through one API.

### 1.2 Goals

| ID | Goal | "Done" looks like |
|---|---|---|
| G1 | **Completeness** | Every issued gift, username and +888 number is known to the index. Coverage is published per collection and held at 100% of issued supply; any gap is explained (burned, hidden) or is an open incident. |
| G2 | **Speed** | Filtered queries over the whole universe answer in tens of milliseconds; chain events reach the API in seconds. |
| G3 | **API-first** | Everything the web app shows is available through the public API. The web app is just another client. |
| G4 | **Memory** | No state change is ever lost. Every day is snapshotted. Any read can be asked "as of" a past time. |
| G5 | **Filters** | Any combination of attributes, ranges, venues and ownership flags, with live facet counts and **floor prices per facet value**. |
| G6 | **Animation** | Every item's animation and static media are served via API in modern formats, versioned and automatically refreshed when upstream art changes. |
| G7 | **Interoperability** | Marketplaces like MRKT can consume all data (pull, push, stream, bulk) and contribute their own listings and sales (two-way ingest). |
| G8 | **Trust** | Every field carries provenance and freshness. Compliance and privacy are designed in, not bolted on. |

### 1.3 Non-goals (v1)

- No custody, no trade execution, no wallet. Lochin observes and informs; it does not hold assets or move money.
- No machine-learning models trained on Telegram-sourced data. Telegram's API Terms forbid it (§16). Valuation is statistical and rule-based.
- No public "who gifted whom" trail (§16).
- No attempt to replace Telegram's or any venue's own trading interface.

### 1.4 Success metrics

| Metric | Target ⚠️ | Measured by |
|---|---|---|
| Coverage (gift items known ÷ issued) | 100% (hard floor 99.99%) | `/v1/coverage`, nightly audit |
| Sampled mismatch rate vs source of truth | ≤ 0.01% | daily stratified sample (§6.8) |
| Filter query latency (full universe) | p95 ≤ 60 ms | API histograms, synthetic probes |
| Edge-cached read latency | p95 ≤ 20 ms | CDN logs, RUM |
| Chain → API freshness | p95 ≤ 5 s | end-to-end canary events |
| Media-ready latency (listed items) | p95 ≤ 10 s | media pipeline metrics |
| Webhook delivery | 99.9% within 30 s | partner delivery logs |
| Daily snapshot | by 00:30 UTC, 100% success | snapshotter job + manifest verification |
| API availability | 99.95% monthly | SLO dashboard |
| Developer time-to-first-call | < 5 minutes | docs analytics, onboarding tests |
| Partner time-to-first-data | < 1 day | partner onboarding tracker |

---

## 2. Context and landscape

### 2.1 Market snapshot (as of 2026-11-13 unless stated)

| Metric | Value | Source |
|---|---|---|
| Upgraded gift collections | 125 | Sales Tracker via crypto.news ✅ |
| Models | 7,940 | same ✅ |
| Individual items | 12.07 million | same ✅ |
| Sales, 30 days to 2026-11-13 | 1,909,462 · 40.8 M Gram · ≈ $44.8 M · ≈ 21.4 Gram average | same ✅ |
| Venues tracked | 8. Volume share: MRKT 44.1%, Portals 34.1%, Telegram 12.4%, other five 9.4% | same ✅ |
| Busiest day (2026-11-02) | 73,637 sales · 1.53 M Gram | same ✅ |
| Cumulative since Jan 2025 | 15.37 M gift sales · 252.3 M Gram | same ✅ |
| Collectible usernames (30 d, trades ≥ 100 Gram) | 3,740 trades · 4.41 M Gram | same ✅ |
| +888 numbers (30 d) | 1,991 sales · 6.72 M Gram; ≈ 136,500 numbers exist | Sales Tracker; The Block ✅ |
| 2026-11-26 | P2P gift sales and offers settle through TON smart contracts; Telegram fee 10% → 2% (Getgems: 2% since July) | crypto.news, Durov post ✅ |
| Token naming | The TON coin is now called **Gram** (formerly Toncoin) | crypto.news ✅ |
| Telegram API layer | Documentation visible at layer 224 (auctions, offers, crafting, rarity tiers all present) | core.telegram.org ✅ |

### 2.2 Landscape

| Player | What it is | What it tells us |
|---|---|---|
| **see.tg** | Public site for searching gifts, owners and history | Ownership history is the hook. Internals are not inspectable (single-page app); we rely on its public description. |
| **peek.tg** | "Telegram NFT Tracker", now part of the MRKT ecosystem; web, bot and Mini App; aggregates Fragment, GetGems, Tonnel, MRKT and Portals prices | Cross-venue price comparison is table stakes. It sits inside a competing venue, which leaves a neutrality gap. Older channel posts mention a 15-minute refresh cycle. |
| **Sales Tracker** | Independent data provider: completed trades for gifts, usernames and numbers across eight venues; public methodology and weekly reports | Proves demand for neutral data. Counts a sale once even when seen both on a venue and on-chain — we adopt the same rule. We did not find an item-level API with filters and media. |
| **Giftstat, Dune dashboards** | Analytics and price-history dashboards | Aggregates, not a partner-grade item-level API (as far as we found). |
| **Gift Asset (Gift Asset API)** | "Telegram Gifts DataCenter": a unified on-chain and off-chain data layer with a public Swagger API, embeddable widgets and an MCP server for AI agents; also indices and a Stars swap widget; powers partner products such as Gift Charts and TeleGifts | **The closest existing competitor to Lochin's API.** Self-reported scale: about 350,000 monthly users across partner products, 900 M+ market records, 22 API endpoints. We have not inspected its depth, freshness or completeness — Spike F does. |
| **Other trackers and bots** | Gift Charts, Gift Explorer, Swift Gifts, TeleGifts, xGift (a venue with built-in analytics), sGIFT (a tradable gifts index) | A crowded consumer and analytics layer, several of them built on third-party data. Lochin's edge must come from the data layer and the API, not from yet another bot. |
| **MRKT, Portals** | The two largest venues, with their own order books | Likely partners and consumers. Unofficial clients exist but rely on tokens taken from mini-app sessions, so they are not a foundation. |
| **Telegram market** | Built into Telegram (resale in Stars); P2P settlement on TON since 2026-11-26 | Official source via MTProto and on-chain contracts. |
| **Getgems, Fragment, Tonnel** | Getgems is an on-chain marketplace (2% fee on gifts); Fragment is Telegram's venue for usernames and numbers (and sells gifts); Tonnel is another venue | On-chain data is directly indexable. Integration route for Tonnel is TBD. |

### 2.3 Observations that shape the design

1. **Liquidity is fragmented and concentrated.** Eight venues, two of which carry 78.2% of volume. A unified view needs partner cooperation, not only scraping-free public data.
2. **Some venues likely hold gifts off-chain.** Public analytics describe deposit and withdrawal flows, and unofficial clients expose "withdraw" calls. We model a `market_escrow` custody state and treat the beneficial owner as unknown unless a partner shares it (⚠️ verify in Phase 0).
3. **Trading is moving on-chain.** Since 2026-11-26 Telegram's own P2P settlement is on TON, so the chain becomes the richest real-time source. Note that third-party totals include off-chain venue activity and cannot be read as "everything settles on TON".
4. **Unofficial, token-based venue APIs are fragile.** They depend on credentials copied from a user's session. Lochin will not build on them (§6.3, §16).
5. **Telegram polices "gift trail" tracking.** In April 2025 Telegram blocked bots that revealed who gifted what to whom. Privacy-sensitive fields stay out of the public API by default (§16).
6. **The Telegram schema moves fast.** Crafting, hosted gifts, offers, rarity tiers and release auctions all appeared within roughly two years. Schema-drift detection is a first-class feature (§18, Appendix C).
7. **A data-layer competitor already exists.** Gift Asset sells a Telegram-gifts data API to bots, marketplaces and analytics apps. Lochin's intended advantages — provable completeness, Memory and time travel, a media and animation API, freshness metadata, two-way partner ingest — are hypotheses until compared with its public API documentation in Spike F (§20.2).

### 2.4 What we could not verify

- The internal features, endpoints and refresh cadence of see.tg and peek.tg. Both are single-page apps; only their public descriptions and channel posts were available.
- Which share of gifts is currently on-chain versus in Telegram custody, and the exact smart-contract interfaces Telegram introduced on 2026-11-26.
- Telegram's flood-wait ceilings for the gift methods (to be measured in Phase 0, Spike A).
- Whether any venue besides Getgems offers an official, documented public API.
- Licensing terms for mirroring Telegram gift artwork (§10.9, §16).

---

## 3. Scope and domain overview

### 3.1 Asset classes

| Asset | Source of truth | Identity | Supply | Special states |
|---|---|---|---|---|
| **Collectible gift** | Telegram (in-app custody) and TON (when exported) | `slug` = `<Title>-<num>` (e.g. `ExampleGift-1234`); `(gift_id, num)`; NFT address when on-chain | 125 collections, 12.07 M items today; grows through multi-round Stars auctions ✅ | in Telegram, hosted, on-chain, market escrow ⚠️, listed, offer, auction, crafted, burned |
| **Username** | TON "Telegram Usernames" collection `EQCA14o1-VWhS2efqoh_9M1b_A9DtKTuoqfmkn83AbJzwnPi` ✅, plus Fragment | username string; NFT address | open-ended, no common floor | available, auction, for sale, sold, owned, assigned to a profile |
| **+888 number** | TON "Anonymous Telegram Numbers" collection (a second Fragment collection, presumed `EQAOQdwdw8kGftJCSFgOErM1mBjYPe4DBPq8-AhF6vr9si5N` ⚠️ confirm) plus Fragment | number string; NFT address | ≈ 136,500 ✅ | auction, for sale, sold, owned |

The asset registry is extensible: a new asset type means a new adapter, schema module and filter catalog, not a new platform.

### 3.2 Gift lifecycle

```
                 mint (release auction · upgrade · craft)
                               │  slug = <Title>-<num> assigned, never reused
                               ▼
        ┌────────────── IN_TELEGRAM ──────────────┐
        │        owner = Telegram peer            │
        │                                         │ export (send to blockchain)
        │ list / offer on Telegram market         ▼
        │                                     ON_CHAIN ◄──── HOSTED (wallet-owned,
        │ transfer to a venue's account          owner = TON wallet     shown on a Telegram profile)
        ▼                                         │
   MARKET_ESCROW ⚠️                               │ list / offer / auction
   (a venue holds it; the beneficial              ▼
    owner is known only to the venue)       sale or auction contract
        │                                   (Getgems · Fragment · Telegram P2P)
        └──────────────► SOLD ◄───────────────────┘   owner changes, price recorded
                          │
                          └── consumed as a crafting ingredient ──► BURNED (tombstone; slug retained)
```

Any state can carry zero or more listings and offers. A listed gift may also be the subject of a release or Fragment auction.

### 3.3 Gift fields that matter

| Field | Meaning | Source |
|---|---|---|
| `gift_id` | Base gift (collection) id, shared by all upgraded items of that type | Telegram ✅ |
| `slug`, `num` | Public id and sequence number inside the collection | Telegram ✅ |
| `model`, `pattern` (symbol), `backdrop` | The three visual attributes. Model and pattern are sticker documents; backdrop is four colors plus an id | Telegram ✅ |
| `rarity` | Per attribute: exact permille **or** a named tier (uncommon, rare, epic, legendary) | Telegram ✅ |
| `owner_id`, `owner_address`, `owner_name`, `host_id` | Owning Telegram peer, owning TON wallet, display name, and the profile hosting a wallet-owned gift | Telegram ✅ |
| `gift_address` | NFT address on TON when the gift exists on-chain | Telegram ✅ |
| `resell_amount` | Current resale price (Stars and/or Gram) | Telegram ✅ |
| `value_amount` (+ currency, USD) | Telegram's own estimated value | Telegram ✅ |
| `offer_min_stars` | Minimum price Telegram accepts for offers on this gift | Telegram ✅ |
| `crafted`, `burned` | Created by, or consumed in, crafting | Telegram ✅ |
| `theme_available`, `peer_color` | Gift-linked chat theme and message palette | Telegram ✅ |
| `released_by`, `require_premium`, `resale_ton_only` | Issuer and market constraints | Telegram ✅ |
| `availability_issued`, `availability_total` | Upgraded count and total upgradeable | Telegram ✅ |
| `original_details` | Original sender, recipient, date and message before upgrade | Telegram ✅ — **privacy-sensitive; not exposed by default (§16)** |
| `value_info` | Last sale, initial sale, per-type floor, per-type average, listed counts on Telegram and Fragment | Telegram ✅ |

---

## 4. Requirements

Priority key: **P0** = in the MVP, **P1** = in v1, **P2** = after v1.

### 4.1 Functional requirements

| ID | Requirement | Pri |
|---|---|---|
| **Catalog and items** | | |
| FR-01 | Index every collection with its models, patterns, backdrops, rarity (permille or tier) and source media references | P0 |
| FR-02 | Index every gift item by slug: attributes, owner (as publicly visible), custody state, NFT address | P0 |
| FR-03 | Track usernames and +888 numbers: state, price, auction timing, owner wallet | P0 |
| **Market data** | | |
| FR-04 | Normalize listings from the Telegram market, Getgems and Fragment (currency, fees, USD value, freshness, source) | P0 |
| FR-05 | Ingest listings, sales and offers from partner venues through a signed ingest API | P1 |
| FR-06 | Sales feed with de-duplication across venue and chain sightings | P0 |
| FR-07 | Offers (item and collection level), release auctions and Fragment auctions | P1 |
| FR-08 | Floors at any granularity: collection, model, pattern, backdrop and combinations; per venue and overall | P0 |
| **History and Memory** | | |
| FR-09 | Per-item event history: mints, transfers, custody changes, listings, price changes, sales, offers, crafting, burning | P0 |
| FR-10 | Daily full snapshots, daily statistics, signed manifests | P1 |
| FR-11 | Time-travel reads with an `as_of` parameter | P1 |
| **Filtering and search** | | |
| FR-12 | Filter by any combination of fields (AND, OR, NOT, sets, ranges) with sorting and cursor pagination | P0 |
| FR-13 | Facets with counts and floors, using disjunctive faceting | P0 |
| FR-14 | Prefix and fuzzy search over slug, collection, attribute names, owner usernames, usernames and numbers | P0 |
| FR-15 | Saved filters, alerts, live subscriptions to a filter | P1 |
| **Media and animation** | | |
| FR-16 | Static poster and Lottie/TGS animation for every item via the API | P0 |
| FR-17 | Animated WebP, WebM and MP4 in several sizes, content-addressed and CDN-delivered | P1 |
| FR-18 | Automatic refresh when upstream art changes; `media.updated` events | P1 |
| **API and partners** | | |
| FR-19 | Public REST API with OpenAPI spec, API keys and rate limits | P0 |
| FR-20 | WebSocket and SSE streams, webhooks, ordered changefeed, bulk exports | P1 |
| FR-21 | Partner ingest API, partner mapping profiles, per-partner quotas | P1 |
| FR-22 | SDKs (TypeScript, Python, Go), sandbox, status page | P2 |
| **Operations** | | |
| FR-23 | Public coverage and status endpoints | P0 |
| FR-24 | Admin console: source health, backfill control, cache purge, partner management | P1 |

### 4.2 Non-functional requirements

| ID | Category | Requirement | Target ⚠️ |
|---|---|---|---|
| NFR-01 | Latency | Filter search over the full universe, uncached, ≤ 5 facets | p50 ≤ 15 ms · p95 ≤ 60 ms · p99 ≤ 150 ms (server side) |
| NFR-02 | Latency | Item detail, uncached | p95 ≤ 25 ms |
| NFR-03 | Latency | Edge-cached reads | p95 ≤ 20 ms from major regions |
| NFR-04 | Freshness | Per data class | see §13 |
| NFR-05 | Availability | Public API | 99.95% monthly |
| NFR-06 | Throughput | Origin behind CDN; ingest | 500 rps sustained / 5,000 rps burst; 5,000 events/s ingest |
| NFR-07 | Scale | Item universe and growth | 12 M today, designed for 50 M items; 5× event headroom |
| NFR-08 | Durability | Event log, snapshots | RPO ≤ 1 min for the log; published snapshots are versioned and replicated; RTO ≤ 30 min |
| NFR-09 | Completeness | Coverage and accuracy | 100% of issued supply known (hard floor 99.99%); sampled mismatch ≤ 0.01% |
| NFR-10 | Security | Transport, secrets, abuse | TLS 1.3, encrypted session store, per-key quotas, signed webhooks (§16) |
| NFR-11 | Compliance | Telegram terms, privacy, IP | rules in §16 enforced by design and by review |
| NFR-12 | Maintainability | Schema drift, deployments | drift detected within 24 h; zero-downtime deploys |
| NFR-13 | Cost | Visibility | cost per million requests and per rendered asset tracked; budget alerts |

---

## 5. Architecture

### 5.1 Principles

1. **Chain-first, Telegram-complemented.** Public blockchain data is the safest, richest real-time source. Telegram's official API fills what the chain cannot show.
2. **Event-sourced.** Every observation becomes an immutable event. Everything derived (state, indexes, analytics, partner feeds) is a projection that can be rebuilt by replay.
3. **Idempotent everywhere.** Every write is keyed (transaction hash + logical time + message index; venue event id; slug + field + version) so retries and replays are safe.
4. **Compute once, serve many.** Precompute facet floors, daily statistics and derived fields. Hydrate objects once. Cache aggressively with surrogate keys for precise invalidation.
5. **Interfaces before engines.** Index service, source adapter, renderer and snapshot writer are interfaces with swappable implementations.
6. **Degrade gracefully and say so.** Every response carries freshness metadata. Stale data is labeled, never silently served as fresh.
7. **Compliance by design.** Privacy-sensitive fields never enter the public schema. Terms constraints are encoded in architecture (§16), not left to convention.
8. **Observable by default.** Every pipeline stage exposes lag, error rate and throughput.

### 5.2 High-level diagram

```
┌──────────────────────────────────────────────────────────────────────────────────────┐
│ CONSUMERS  web app · Mini App · bot · partner markets · analytics · developers       │
└──────────────────────────────────────────────────────────────────────────────────────┘
        ▲ REST · WebSocket · SSE                    ▲ webhooks · changefeed · bulk · gRPC
┌──────────────────────────────────────────────────────────────────────────────────────┐
│ EDGE  CDN (cache tags) · WAF · DDoS protection · rate limiting                       │
└──────────────────────────────────────────────────────────────────────────────────────┘
        ▲                                           ▲
┌─────────────────────────────────────────┐ ┌──────────────────────────────────────────┐
│ SERVING PLANE                           │ │ PARTNER PLANE                            │
│ API gateway · query service             │ │ changefeed · webhook dispatcher          │
│ index service (hot filter engine)       │ │ bulk exports · ingest API                │
│ realtime hub (WS/SSE, saved filters)    │ │ partner mapping profiles                 │
└─────────────────────────────────────────┘ └──────────────────────────────────────────┘
        ▲ reads                                     ▲ reads and writes
┌──────────────────────────────────────────────────────────────────────────────────────┐
│ STORAGE  Postgres (state) · ClickHouse (history) · Redis (cache, limits)             │
│          object storage (snapshots, raw lake, media)                                 │
└──────────────────────────────────────────────────────────────────────────────────────┘
        ▲ projectors (idempotent)
┌──────────────────────────────────────────────────────────────────────────────────────┐
│ EVENT BACKBONE  Redpanda (Kafka API) · schema registry · replay · tiered storage     │
└──────────────────────────────────────────────────────────────────────────────────────┘
      ▲                ▲                ▲                ▲                ▲
   tg-ingest        ton-ingest       market           partner          media
   (MTProto)        (TON events)     connectors       ingest           pipeline
                                     (Getgems,        (signed push)    (render, CDN)
                                     Fragment)
      │                │                │                │                │
   Telegram API     TON chain        public venue     MRKT, Portals,   upstream art +
   user sessions    indexer or node  APIs             Tonnel, others   object storage
```

### 5.3 Components

| Component | Responsibility | Default tech | Scaling unit | State |
|---|---|---|---|---|
| `tg-ingest` | MTProto session pool: catalog, resale lists, item detail, value info, release auctions, collectible info | Python (Telethon or Pyrofork) at MVP; Go (gotd) later | session pool | session store (encrypted) |
| `ton-ingest` | TON event stream: NFT transfers, sale, auction and offer contracts, telemint collections | Go; TonAPI and Toncenter first, own node later | partition by collection | cursors in Postgres |
| `market-connectors` | Getgems API, Fragment on-chain data, other official venue APIs | Go | per venue | cursors |
| `partner-ingest` | Signed push of listings, sales, offers, cancellations from partners | Go | horizontal | stateless |
| `normalizer` | Validate, canonicalize, de-duplicate, enrich (FX, derived fields) | Go | partition | stateless |
| Event backbone | Durable ordered log with replay | Redpanda (NATS JetStream as alternative) | partitions | 7–14 days hot + tiered storage |
| `projector` | Events → Postgres state, ClickHouse history, index updates | Go | partition | idempotent, checkpointed |
| Index service | Hot in-memory filter and facet engine | Typesense at MVP → Lochin Hot Index (Go or Rust) | shards × replicas | rebuildable from state |
| Query service | Filter planner, cost control, hydration, caching, consistency | Go | stateless | none |
| API gateway | Auth, quotas, routing, WebSocket termination | Envoy plus Go | stateless | Redis |
| Realtime hub | WebSocket and SSE fan-out, saved-filter matcher | Go with NATS or Redis Streams | by topic | ephemeral |
| Partner hub | Changefeed, webhooks, exports, mapping profiles | Go | by partner | Postgres plus queue |
| Media pipeline | Fetch, detect change, render, encode, publish | Go orchestrator, native workers (rlottie or Skia, ffmpeg, libwebp) | autoscaled workers | object storage |
| Snapshotter | Daily and hourly snapshots, manifests, signing | Go with ClickHouse → Parquet | cron | object storage |
| Scheduler | Priority-based refresh planning, flood-wait budgets | Go, leader-elected | one active | Postgres |
| Observability | Metrics, logs, traces, dashboards, alerting | Prometheus, Loki, OpenTelemetry, Grafana | — | — |

### 5.4 Key data flows

**A. Chain event → API (target p95 ≤ 5 s)**

| Step | Budget |
|---|---|
| TON finality → `ton-ingest` receives the transaction | ≤ 2 s |
| Decode, normalize, de-duplicate | ≤ 50 ms |
| Publish to the backbone | ≤ 20 ms |
| Projectors: Postgres state, ClickHouse event, index upsert | ≤ 300 ms |
| Realtime fan-out and webhook enqueue | ≤ 100 ms |
| CDN purge by surrogate key (collection, slug) | ≤ 1 s |

**B. Telegram market change → API (target p95 ≤ 15 s, top collections ≤ 5 s ⚠️).** The scheduler polls each collection's resale list in its default order (most recently repriced first). The poller walks pages until it meets a run of unchanged items, emits `listing.*` events for the differences, and the flow continues as in A from the backbone onward.

**C. Query path.** Client → CDN (hit? done) → gateway (auth, quota) → query service (parse, cost estimate, cache lookup) → index service (filter, facets, sort, top-K) → hydrate from Redis in one batch (no N+1) → serialize → respond. Misses fill the cache with a 1–5 s TTL and surrogate keys so events can purge precisely.

**D. Media path.** New or changed item or component → media job (priority by hotness) → fetch source art → render and encode → write content-addressed objects → bump `media.version` → `media.updated` event → CDN serves immutable URLs (§10).

**E. Partner push.** Partner → `/v1/ingest/*` (HMAC signature, idempotency key) → validation → normalizer → backbone → flow A from the backbone onward. Target ≤ 2 s from receipt to visibility.

**F. Daily snapshot.** At 00:00 UTC the snapshotter records an event-sequence watermark, exports consistent Parquet partitions from ClickHouse and Postgres, writes a manifest with checksums and a Merkle root, signs it, and publishes by 00:30 UTC (§8).

### 5.5 Technology choices and decision gates

| Concern | Default | Why | Alternatives and gate |
|---|---|---|---|
| Service language | Go | Fast iteration, strong concurrency, easy operations | Rust for the index service if Go GC pauses or memory layout hurt p99 |
| Telegram client | Python (Telethon or Pyrofork) at MVP | Fastest path to the needed MTProto calls | Move to Go (gotd) or TDLib when throughput or ops demand it |
| Event backbone | Redpanda | Kafka API without JVM and ZooKeeper; replay and tiered storage | NATS JetStream if operating Kafka-style semantics proves heavy |
| State store | PostgreSQL 16 with PgBouncer | Mature, 12–50 M rows are comfortable on one primary plus replicas | Partitioning later if write amplification appears |
| History and analytics | ClickHouse | Columnar speed, great compression, materialized views for rollups | — |
| Filter engine (MVP) | Typesense behind the Index Service interface | In-memory, faceting, typo tolerance, quick to ship | Meilisearch or OpenSearch if Typesense misses targets |
| Filter engine (target) | Lochin Hot Index: dictionary-encoded columns plus Roaring bitmaps | Purpose-built for multi-facet filters with floors (§9.6) | **Gate:** build it if Typesense p99 > 150 ms at 2,000 rps on 12 M docs, or if facet floors cost too much |
| Cache | Redis (or Dragonfly) | Hot objects, rate limits, pub/sub | — |
| Edge and media delivery | Cloudflare CDN with R2 (or S3 plus CDN) | Cache tags, immutable assets, low egress cost | Any S3-compatible store |
| Wire formats | Protobuf for internal events (schema registry); JSON for the public API; Parquet for snapshots; NDJSON + zstd for exports | Compact, evolvable, partner friendly | — |
| Orchestration | Kubernetes (managed), Terraform, GitOps | Standard, autoscaling for media workers | Nomad or VMs for the MVP if the team is small |

---

## 6. Data sources and ingestion

### 6.1 Source map

| Source | Gives us | Role | Access |
|---|---|---|---|
| **Telegram MTProto** (official) | Catalog, attribute catalogs, resale listings, item detail, value info, release auctions, collectible info | Primary for off-chain state; complementary for chain-backed items | User sessions only ✅; flood limits ⚠️ |
| **TON blockchain** (TonAPI, Toncenter v3, own node later) | Transfers, sale, auction and offer contracts, telemint auctions, NFT metadata | Primary real-time source | API keys now; own infrastructure later |
| **Getgems** | Listings, sales, auctions | Primary for that venue | Public API with key (per community docs) plus on-chain contracts |
| **Fragment** | Username and number auctions and sales; gift listings | Primary via chain data | No official public API known ⚠️ |
| **Partner ingest** | Listings, sales, offers from custodial or off-chain venues | Primary for those venues | Signed push under an agreement |
| **Public pages and CDN** (`t.me/nft/<slug>`, `nft.fragment.com/gift/<slug>.*`) | Owner display, attributes, media | Verification, media origin, emergency fallback | Rate-limited; **not** a crawl path |
| **Fragment public pages** (username and number pages and market lists) | State, prices, bids, owners, offers and their TON wallets | Primary for Fragment's view of a name (§6.6) | Owner-approved 2027-01-01 (ADR 0043). Rate-limited reads, stored and served by our API; no private interface or token |
| **Fragment gift pages** (`fragment.com/gift/<slug>`) | Owner wallet and the newest five ownership changes of an on-chain gift | Fragment's view of a gift's history | Owner-approved 2027-01-01 (ADR 0045). Read only when someone opens that gift, inside the same limit; no bulk reads |
| **FX feeds** | Gram/USD, Stars/USD | Normalization | At least two independent feeds |

### 6.2 Telegram MTProto ingestion (`tg-ingest`)

#### 6.2.1 Method map

| Method | Purpose in Lochin | Notes | Status |
|---|---|---|---|
| `payments.getStarGifts` | Catalog of base gifts: supply (`availability_*`), resale count and minimum price, auction flags | Conditional fetch by `hash` | ⚠️ confirm signature in the current layer |
| `payments.getResaleStarGifts` | Per-collection resale listings; attribute catalog with counters; attribute filters; sort modes | Default order is most recently repriced first. `attributes_hash` avoids resending an unchanged attribute catalog. Offset pagination. Supports a craft-eligibility filter. | ✅ user-only |
| `payments.getUniqueStarGift` | Full detail by slug: owner, NFT address, attributes, resale price, value estimate, offer minimum, crafting flags | One item per call — used for gap filling, verification, hot-item refresh | ✅ user-only |
| `payments.getUniqueStarGiftValueInfo` | Telegram's value estimate, initial and last sale, per-type floor and average, listed counts on Telegram and on Fragment | Per-type fields are identical for every item of a collection, so call once per collection for a free Telegram-side floor | ✅ user-only |
| `payments.getStarGiftAuctionState` | Release-auction state: rounds, bid levels, top bidders, gifts left, last gift number | `version` skips unchanged state; calling it subscribes the session to live updates | ✅ user-only |
| `payments.getStarGiftActiveAuctions` | Active auctions the session has bid on | Not needed for read-only tracking | ✅ |
| `payments.getSavedStarGifts` | Gifts shown on a profile (owner view) | Owner lookups and reconciliation | ⚠️ confirm signature |
| `fragment.getCollectibleInfo` | Purchase date and price of a collectible username or phone number | Works only for collectibles visible to the session | ✅ |
| `upload.getFile` (document) | Source TGS files for model and pattern stickers | Components only — tens of thousands of files, never per item | ✅ standard MTProto |

#### 6.2.2 Session pool manager

- **Dedicated accounts.** Use the one available Lochin-only account with one active ingest/test session for current Phase 0 work. One `api_id` per environment. Additional accounts and multi-session scaling are future options, not prerequisites for the current baseline; accounts are never used for personal chats.
- **Stable identity.** Each session is pinned to a stable egress IP. No IP rotation, no tricks to evade limits.
- **Current request budget.** One shared start-rate cap of 1 request/s across the four profiled read methods, with one request in flight. This is a configured development limit, not a measured safe ceiling. The first flood wait stops the measurement; respect the entire wait before any later operator-reviewed trial. Higher rates require separate evidence.
- **Flood-wait handling.** `FLOOD_WAIT_X` parks the session for X seconds plus jitter. With the current single account, Telegram work waits or serves explicitly delayed/unavailable data; no account switch bypasses the wait. A future pool may reassign work only within approved limits. Metric: `flood_wait_seconds_total` per session and method.
- **Health and quarantine.** On `AUTH_KEY_UNREGISTERED`, `SESSION_REVOKED` or ban-like errors the session is quarantined and an alert fires. Accounts are never mass-recreated automatically.
- **Listener sessions.** The current account must share its approved capacity between polling and any enabled auction subscription; no separate listener account is required. A larger listener pool is deferred.
- **Secrets.** Session strings are encrypted with a KMS-managed key and mounted via a sidecar; workers never see the key.

#### 6.2.3 Polling loops

| Loop | Cadence | Mechanism | Output |
|---|---|---|---|
| Catalog | every 30 s | `getStarGifts` with `hash` | new collections; supply changes (an increase of `issued` triggers mint probing) |
| Attribute catalog | every 5 min per collection (cheap with `attributes_hash`) | `getResaleStarGifts` with `attributes_hash` | `catalog.attributes_changed`; media staleness hints |
| Resale sweep | adaptive: hot 2–5 s, normal 10 s, cold 60 s per collection | pages in default order until a run of 20 unchanged items | `listing.created`, `listing.price_changed` |
| Delisting sweep | every 60 s hot, 10 min others | full list of listed slugs compared with our active set; the difference is removed | `listing.removed` |
| Item refresh | priority queue (§6.10) | `getUniqueStarGift` | `item.owner_changed`, `item.minted`, `item.burned`, field updates |
| Collection value info | every 60 s per collection | `getUniqueStarGiftValueInfo` on any known slug | Telegram-side floor, average, listed counts |
| Release auctions | live subscription plus version polling every 2 s while active | `getStarGiftAuctionState` | `auction.updated`, mint signals |

**Why the resale sweep terminates early.** Because the default order is "most recently repriced first", newly listed or repriced items appear at the top. Once the poller meets a run of items identical to its stored state, everything below is older and unchanged by construction. Removals do not appear in the list, so the delisting sweep and on-chain or ownership signals cover them.

#### 6.2.4 Errors and resilience

- `FLOOD_WAIT`, timeouts, data-center migrations: exponential backoff with jitter, bounded retries, then requeue at lower priority.
- `STARGIFT_SLUG_INVALID`: handled by the completeness engine (§6.9).
- `FILE_REFERENCE_EXPIRED` on downloads: refresh the document reference through the owning object, retry once.
- Unparseable or unexpected payloads: the raw response goes to a quarantine topic, an alert fires, and the pipeline continues with the rest (§18, schema-drift detection).

### 6.3 TON ingestion (`ton-ingest`)

#### 6.3.1 Providers

- **TonAPI**: collection items, NFT history, account NFT history, bulk NFT lookup ✅.
- **Toncenter v3**: NFT transfers with owner, item, collection and time filters; Getgems sale and auction contract queries ✅. Anonymous access is heavily rate-limited, so API keys are required.
- Both are used behind one `ChainSource` interface so either can be primary and the other a fallback. Streaming or webhook features are used where the provider plan offers them ⚠️; otherwise per-collection polling every 2–3 s on the transfers endpoint.

#### 6.3.2 Collection discovery

Telegram's `gift_address` on an item identifies its NFT; its parent collection address is read from the NFT item and stored on `collections.ton_collection`. Telemint collections (usernames, numbers) are configured explicitly (§3.1). New gift collections appear when a release auction mints, so discovery is also triggered by `catalog.collection_added`.

#### 6.3.3 Events decoded

| On-chain observation | Lochin event |
|---|---|
| NFT transfer or ownership notification | `item.owner_changed` (source = chain); `item.custody_changed` on exports |
| Sale contract deployed, cancelled, completed (Getgems and others) | `listing.created`, `listing.removed`, `sale.completed` |
| Auction contract start, bid, end (Getgems; Fragment telemint) | `auction.updated`, `sale.completed` |
| Telegram P2P sale and offer contracts (live since 2026-11-26) | `listing.*`, `offer.*`, `sale.completed` — ABIs and code hashes to be catalogued in Spike B ⚠️ |
| Telemint mint, assign, transfer (usernames, numbers) | `name.state_changed`, `item.owner_changed` |

Every decoded event keeps `(tx_hash, lt, msg_index)`, `finality` (`pending` or `final`) and the raw message in the raw lake.

#### 6.3.4 Backfill and verification

For each collection: page through all items and history via the provider's bulk endpoints, map each NFT to a slug (by `gift_address` where Telegram gave it; otherwise by parsing the NFT metadata name ⚠️ verify the format), and verify a sample against `getUniqueStarGift`. Counts of on-chain items per collection are reconciled with the exported subset known from Telegram.

#### 6.3.5 When to run our own node

Move from providers to a self-hosted node plus indexer when **any** of these holds: provider rate limits affect more than 1% of requests; provider p95 latency exceeds 2 s for two consecutive weeks; we need decoding the providers do not offer; provider incidents exceed two per quarter. Plan: two full nodes plus an indexer (open-source or custom Go on a TON library ⚠️ evaluate), with providers kept as a warm secondary.

#### 6.3.6 Finality

Events are published as `pending` immediately and upgraded to `final` after confirmation. The public API exposes `finality`; the changefeed emits both transitions. All writes are idempotent on `(tx_hash, lt, msg_index)`.

### 6.4 Venues and partners

| Venue | Data we want | Route | Notes |
|---|---|---|---|
| **Telegram market** | listings, offers, sales | MTProto (listings) plus on-chain contracts (sales and offers since 2026-11-26) | Official |
| **Getgems** | listings, sales, auctions | Public API with key plus on-chain sale and auction contracts | 2% fee on gifts ✅ |
| **Fragment** | username and number auctions and sales; gift listings | On-chain telemint contracts; Fragment's public username and number pages (§6.6) and, per opened gift, its gift page (ADR 0045); `getUniqueStarGiftValueInfo` exposes Fragment listed counts ✅ | No official public API known ⚠️ |
| **MRKT** | listings, sales, offers | Partner ingest (preferred) or an official partner API | Largest venue (44.1% of 30-day volume) |
| **Portals** | listings, sales, offers | Same | 34.1% |
| **Tonnel and others** | listings, sales, offers | Same | TBD |

**Policy on unofficial APIs.** Unofficial clients for several venues exist and depend on credentials taken from a user's mini-app session. Lochin does not use them in production: they break without notice, they put user accounts at risk, and they are likely to breach venue terms. Where a venue has no official API, the route is a **partner agreement plus the ingest API** (§12.6). Until then, Lochin still sees that venue's footprint through ownership changes, on-chain activity and Telegram-visible signals.

**Venue integration checklist.** (1) data agreement and permitted uses; (2) schema mapping to the canonical model; (3) idempotency key definition; (4) sandbox events; (5) reconciliation against chain and Telegram; (6) SLA and contact path; (7) privacy rules for owner fields.

### 6.5 Release auctions

New collectible gifts are released through multi-round Stars auctions ✅. Lochin tracks, per auction: start and end, minimum bid, current and total rounds, next round time, gifts left, last gift number, and the bid ladder (positions and amounts). **Bidder identities are never stored or exposed**; only aggregates are. When `last_gift_num` advances, the completeness engine immediately probes the newly issued numbers (`mint origin = auction`). Public endpoints: `/v1/auctions`, `/v1/auctions/{id}` and the `auction.*` events.

### 6.6 Usernames and +888 numbers

- **Sources.** Telemint collections on TON and Fragment auction and sale contracts; `fragment.getCollectibleInfo` for purchase details where visible; the profile's collectible-username flag when a profile is seen.
- **State machine.** `available → auction → owned ⇄ for_sale → sold → owned …`, with `assigned` when a username is active on a profile.
- **Stored.** State, current price or highest bid, auction end, owner wallet, price history, and for gifts-like history the same event model as §7.7.
- **Derived (usernames).** Length, character classes, word-list membership (versioned lists), digit and underscore pattern, "premium" category by length.
- **Derived (numbers).** Prefix, digit groups, repeated digits, sequences, palindromes, digit sum, length.
- **Privacy.** Number owners are shown only as on-chain wallets, never linked to Telegram accounts.
- **Fragment collection** (owner decision 2027-01-01, ADR 0043). Everything Fragment's public username and number pages show is stored and served by our API: state, prices, auction end, bid history, ownership history, offers, and the TON wallet and domain shown with each. Stored entries accumulate, so history grows past the newest ten a page carries. Reads are rate-limited and use no private interface, token or login. Wallets are never linked to Telegram accounts. Stored facts keep the time they were read and are never labelled fresh when Fragment cannot be read.

### 6.7 FX and price normalization

- **Gram/USD.** Median of at least two independent feeds; a feed deviating more than 5% from the median is dropped for that tick. One tick per second in a tick table.
- **Stars/USD.** A versioned rate table, defaulting to Telegram's published Stars rates ⚠️ confirm.
- **Money in storage.** Native amounts as integers (Stars; nano-Gram ⚠️ confirm decimals after the rename); USD stored as integer micro-dollars at event time. Never floats.
- **Live listings.** USD value is recomputed every 10 s or when the rate moves more than 0.1%.
- **Fees.** A venue fee table (Telegram P2P 2% since 2026-11-26; Getgems 2%; others per agreement). Sales store the buyer-paid price, `fee_bps`, and whether the fee is included.

### 6.8 Source precedence, conflicts and provenance

| Field family | Trust order (highest first) | Rule |
|---|---|---|
| Current ownership | final chain event → Telegram `getUniqueStarGift` → partner statement (beneficial owner of escrowed items only) | Within a level the newer `observed_at` wins; chain finality always wins |
| Attributes (model, pattern, backdrop) | Telegram → chain metadata → partner | Immutable after mint except crafting flags and rarity catalog updates |
| Listing price and status | The venue's primary source: Telegram API for the Telegram market; contract for on-chain venues; partner push for custodial venues | A listing unconfirmed for longer than its venue's staleness bound is flagged `stale` |
| Sales | chain event → venue record → partner push | De-duplicate on `(item, buyer, seller, price, ±60 s)` plus tx hash when present |
| Media | Telegram documents → Fragment CDN | Verified by content hash |
| FX | median of feeds | Outlier rejection |

Every projected field keeps `{source, observed_at, confidence}` in a provenance structure (returned with `include=provenance`). Disagreements are written to a `data_conflicts` table with the resolution applied, so they can be reviewed and rules tuned.

### 6.9 Completeness engine

The engine turns "we have everything" into a number.

```
every 30 s, for each collection C in the catalog:
    expected = C.issued                          # availability_issued
    known    = count of items with 1 <= num <= expected
    if known == expected: continue
    gaps = {1..expected} - known_nums(C)
    enqueue(gaps, priority = P2_BACKFILL)        # getUniqueStarGift(slug)
    if C.issued increased since the last pass:
        enqueue(range(old_issued + 1, new_issued), priority = P1_MINT)

on STARGIFT_SLUG_INVALID for (C, n) with n <= expected:
    mark (C, n) = absent_pending; retry after 1 min, 10 min, 1 h
    after 3 failures: open incident COVERAGE_GAP(C, n)
    # supply may lag, or the item may be burned or hidden — a human decides
```

**Backfill order** (to minimise Telegram load): (1) TON bulk for on-chain items; (2) a full sweep of each collection's resale list, which returns complete item objects for every listed gift; (3) gap enumeration with `getUniqueStarGift`; (4) one value-info call per collection.

**KPIs** (published per collection at `/v1/coverage`): `coverage_ratio`, `gap_count`, `oldest_gap_age`, `unverified_age_p95`, `mismatch_rate`, `last_full_reconcile_at`.

**Reconciliation.**
- Daily: a stratified random sample (0.1% of items, at least 20 per collection) is re-fetched with `getUniqueStarGift` and compared field by field.
- Daily: a much smaller sample (0.01%) is compared with the public gift page for owner display.
- Weekly: totals (collections, models, items) are compared with Sales Tracker's published figures.
- Results feed `mismatch_rate` and per-field accuracy dashboards.

Items whose owner is hidden still count as **known**; their `owner.kind` is `hidden`.

#### 6.9.1 Covering every issued gift (added 2027-01-01)

**Goal.** For every collection and every number from 1 to `issued`: the gift's attributes, its owner as Telegram or the chain gives it (wallet, display name or hidden), and when that was checked. Listed gifts are only a part of this.

**How.**

| Step | Read | Gifts per request | Gives |
|---|---|---|---|
| 1. Chain | TON collection enumeration | up to 1,000 | on-chain gifts and their wallets; no Telegram budget used |
| 2. Market | `getResaleStarGifts` | up to 100 | listed gifts with owners |
| 3. Gaps | `getUniqueStarGift` by slug, every missing number | 1 | everything else |

- The backfill alternates listing sweeps with bounded batches of gap reads (`BACKFILL_GAPS=1`), in separate journals. A batch is marked stored only after the database accepted it.
- A collection needs one observed slug before its numbers can be read. A collection with nothing listed is not covered yet.
- When `issued` grows, the new numbers are read at once.

**No profile shortcut (measured 2027-01-01).** The first design read each owner's profile to get many gifts in one request. Of 560 gifts (500 listed, 60 random numbers) Telegram gave a Telegram account id for **none**: 490 had a wallet address and 70 only a display name, and 54 of the 60 random numbers had only a name. A profile cannot be read from a name. Telegram's public gift pages do not link the account either (8 of 9 sampled pages showed a name, 1 an address). So there is no "open the owner's profile" for other people.

**Duration.** About 11.3 million gifts were unknown on 2027-01-01, about 10 million of them not reachable from the chain. One request per gift:

| Requests a second | One account | Two accounts |
|---|---|---|
| 1 | 116 days | 58 days |
| 3 | 39 days | 19 days |

The rate that holds for hours is unmeasured. Account 1 had two short flood waits at 1 request a second on 2026-12-30.

**Freshness does not wait for a full pass.** Chain events move wallet-owned gifts, the resale sweep shows listing and price changes, and opening a gift on the site can read it live. Telegram sends no event when another user's gift moves, so a quiet gift can be old until its turn. Every record carries `checked_at` and old data is never labelled fresh.

**Limits.** More sessions multiply the rate but stay under §6.2.2: our own accounts, no IP rotation, no evasion. Telegram may limit or ban a reading account. Its public `t.me/nft` pages are not used as a bulk source (§6.1, §16). Storage: production held 920,401 gifts in about 6 GB with 21 GB free on 2027-01-01, so a full set needs a much larger disk.

### 6.10 Scheduler and capacity model

| Class | Trigger | Max staleness | Share of Telegram budget |
|---|---|---|---|
| P0 | chain or partner event; listing change; auction state | seconds | 30% (reserved) |
| P1 | mint probing; hot item refresh (listed, has offer, recent sale) | ≤ 60 s | 40% |
| P2 | gap backfill; warm refresh | ≤ 24 h | 30% (borrowable by P0 and P1) |
| P3 | cold sweep | ≤ 7 days | idle capacity only |

Priority score: `score = 4·event_signal + 3·hotness + 2·value_rank + 1·(age ÷ target_age)`, where `hotness` combines listing status, price-change recency and offers, and `value_rank` uses Telegram's estimate or last sale.

**Current Phase 0 planning basis (approved 2026-12-05).** One dedicated account/session, one request in flight and a shared configured cap of 1 request/s. The [ten-minute trial](docs/verification/2026-12-05-telegram-campaign.md) achieved 0.886528 starts/s, with 538 total reads, five collections/ten items, zero observed source errors/flood waits and confirmed logout. The owner accepts this bounded baseline for current planning. It does not establish safe ceilings, daily capacity, per-account/IP limits or the full-universe freshness/coverage targets. Persistent sessions still require the encryption/custody controls in §6.2.2 and §16.

**Future capacity example ⚠️** (S sessions at r requests per second; unmeasured and outside the current single-account budget):

| Quantity | Example |
|---|---|
| Budget | 16 sessions × 5 rps = 80 rps ≈ 6.9 M calls/day |
| Hot sweep through list endpoints (≈ 100 items per call) | 300,000 listings = 3,000 calls ≈ 40 s of the full budget |
| Backfill of 12 M items by per-item calls alone | ≈ 150,000 s ≈ 1.7 days of the full budget — hence TON bulk and resale lists come first |
| Warm refresh (12 M items every 7 days) | ≈ 20 rps |

The lesson: **list endpoints and chain events carry the hot path; per-item calls are for gaps, verification and a small hot set.** Current planning uses the single-account evidence above. Higher-rate, long-running and multi-account capacity remains unmeasured; the future examples are not available capacity or grounds for an SLO claim.

### 6.11 Failure modes and degradation

| Failure | Detection | Behaviour | Visible to clients |
|---|---|---|---|
| Telegram flood storm or session bans | flood-wait ratio, auth errors | park or quarantine sessions; shift budget to P0; rely on chain events | `freshness.state = delayed` on Telegram-sourced fields |
| Telegram schema change | parser errors, nightly schema diff | quarantine payloads; feature-flag affected fields; patch and replay from the raw lake | affected fields marked `unavailable` instead of wrong |
| TON provider outage | health checks, lag | switch to the secondary provider; widen polling | `freshness.state = delayed` for chain-sourced fields |
| Partner outage | no events for longer than the partner's expected cadence | keep last known state, mark listings `stale` after the bound | per-venue `stale` flags |
| FX feed failure | feed disagreement or silence | fall back to the remaining feeds; freeze USD values after 5 min without a valid tick | `usd_stale: true` |
| Index node loss | replica lag, health checks | remove from rotation; rebuild from state plus replay | none (replicas absorb) |

---

## 7. Canonical data model

### 7.1 Entities

`Collection` · `Attribute` (model, pattern, backdrop) · `Item` (a gift) · `Owner` (Telegram peer or TON wallet) · `Listing` · `Offer` · `Sale` (an event) · `Auction` · `Name` (username or number) · `MediaAsset` and `ItemMedia` · `Event` · `Snapshot` · `Partner`, `ApiKey`, `Webhook`.

### 7.2 Identity and keys

| Thing | Canonical key | Notes |
|---|---|---|
| Gift item | `(gift_id, num)`; public id `slug` (e.g. `ExampleGift-1234`); internal dense `item_id` | The slug is **never constructed blindly**. Its title prefix is learned from observed slugs and stored per collection; slugs are case-sensitive. `item_id` is dense, monotonic and never reused (it is the bitmap ordinal, §9.6). |
| On-chain NFT | `nft_address` normalized to raw form (`workchain:hex`) | User-friendly and raw forms are both accepted on input. |
| Owner | `owner_kind` ∈ {telegram_peer, ton_wallet, hidden} plus `peer_id` or `wallet` | A Telegram peer and a wallet are never merged unless the link is publicly visible (e.g. a hosted gift). |
| Username | lower-case string without `@` | |
| Number | digits only, no `+` | |
| Event | `event_id = sha256(source ‖ source_event_key)` | Makes ingestion idempotent. |

### 7.3 Money, units and currencies

- Canonical currencies: `STARS`, `GRAM` (the request parser also accepts the alias `TON`), and derived `USD`.
- Storage: integer minor units. Stars are whole numbers; Gram in nano-units (10⁻⁹ ⚠️ confirm after the rename); USD in micro-dollars.
- API: money is a **decimal string**, never a JSON number. Example: `{"currency":"GRAM","amount":"1250.000000000","usd":"1190.750000"}`.
- `usd` is "at event time" for sales and history, and "live" for active listings (refreshed per §6.7).

### 7.4 Derived fields

All derivations are deterministic, versioned and explainable. **None uses machine learning** (§16).

| Field | Definition |
|---|---|
| `num_digits` | number of decimal digits of `num` |
| `num_class` (bitmask) | bit 0 single digit (1–9) · bit 1 low (≤ 100) · bit 2 round (`num` divisible by 100) · bit 3 repdigit (≥ 2 equal digits) · bit 4 palindrome (≥ 3 digits) · bit 5 ascending run (≥ 3) · bit 6 descending run (≥ 3) · bit 7 repeating block (e.g. 1212, 123123) |
| `rarity_score` | `Σ −ln(p_k)` over model, pattern and backdrop, where `p_k` is the attribute's permille ÷ 1000 when Telegram gives an exact value, otherwise our empirical frequency (count ÷ issued). Higher is rarer. |
| `rarity_rank` | dense rank by `rarity_score` within the collection (1 = rarest); recomputed incrementally on mint and nightly in full |
| `price_vs_floor` | listing price ÷ collection floor (same currency basis, any venue) |
| `price_vs_model_floor` | listing price ÷ floor of the same model |
| `is_floor`, `is_model_floor` | booleans |
| `deal_score` | `(ref − price) ÷ ref`, clamped to [−1, 1]. `ref` = median of the last 5 sales in 30 days with the same model and backdrop rarity tier; fallback to the model floor, then the collection floor. The comparables used are listed in `deal.explain`. |
| `value.lochin_estimate` | statistical estimate from comparable sales, versioned (`comps_v1`), with a confidence value. Shown beside Telegram's own estimate (`value_amount`) — never replacing it. |

### 7.5 PostgreSQL schema (current state)

```sql
-- Catalog ---------------------------------------------------------------
CREATE TABLE collections (
  gift_id          BIGINT PRIMARY KEY,            -- Telegram base-gift id shared by all upgraded items
  slug_prefix      TEXT    NOT NULL UNIQUE,       -- title part of the slug, e.g. 'ExampleGift'
  title            TEXT    NOT NULL,
  issued           INTEGER NOT NULL,              -- availability_issued
  total            INTEGER NOT NULL,              -- availability_total
  ton_collection   TEXT,                          -- on-chain collection address when known
  released_by      BIGINT,
  upgrade_stars    BIGINT,
  attributes_hash  BIGINT,                        -- change detector for the attribute catalog
  first_seen_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  meta             JSONB   NOT NULL DEFAULT '{}'
);

CREATE TABLE attributes (
  attr_id            INTEGER GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  gift_id            BIGINT   NOT NULL REFERENCES collections,
  kind               SMALLINT NOT NULL CHECK (kind IN (1, 2, 3)),  -- 1 model, 2 pattern, 3 backdrop
  name               TEXT     NOT NULL,
  backdrop_id        INTEGER,                     -- Telegram backdrop id (kind = 3)
  rarity_permille    INTEGER,                     -- exact value when Telegram sends it
  rarity_tier        SMALLINT,                    -- 1 uncommon, 2 rare, 3 epic, 4 legendary
  empirical_permille REAL,                        -- computed by Lochin from item counts
  doc_id             BIGINT,                      -- Telegram document id of the sticker (kinds 1, 2)
  doc_sha256         BYTEA,                       -- content hash of the source asset
  colors             JSONB,                       -- backdrop colors: center, edge, pattern, text
  crafted_model      BOOLEAN  NOT NULL DEFAULT FALSE,
  UNIQUE (gift_id, kind, name)
);

-- Items -----------------------------------------------------------------
CREATE TABLE items (
  item_id            INTEGER GENERATED ALWAYS AS IDENTITY UNIQUE,  -- dense ordinal for bitmaps
  gift_id            BIGINT   NOT NULL REFERENCES collections,
  num                INTEGER  NOT NULL,
  slug               TEXT     NOT NULL UNIQUE,
  tg_unique_id       BIGINT,
  model_id           INTEGER  NOT NULL REFERENCES attributes,
  pattern_id         INTEGER  NOT NULL REFERENCES attributes,
  backdrop_id        INTEGER  NOT NULL REFERENCES attributes,
  state              SMALLINT NOT NULL,   -- 1 in_telegram, 2 hosted, 3 on_chain, 4 market_escrow, 5 burned
  owner_kind         SMALLINT NOT NULL,   -- 1 telegram_peer, 2 ton_wallet, 3 hidden
  owner_peer_id      BIGINT,
  owner_wallet       TEXT,
  owner_name         TEXT,
  host_peer_id       BIGINT,
  nft_address        TEXT UNIQUE,
  crafted            BOOLEAN  NOT NULL DEFAULT FALSE,
  has_theme          BOOLEAN  NOT NULL DEFAULT FALSE,
  offer_min_stars    BIGINT,
  tg_value_usd_cents BIGINT,
  num_class          INTEGER  NOT NULL DEFAULT 0,
  rarity_score       REAL,
  rarity_rank        INTEGER,
  minted_at          TIMESTAMPTZ,
  last_seq           BIGINT   NOT NULL,   -- last event applied (idempotent projections)
  checked_at         TIMESTAMPTZ NOT NULL,-- last time any source confirmed this row
  updated_at         TIMESTAMPTZ NOT NULL,
  provenance         JSONB    NOT NULL DEFAULT '{}',
  PRIMARY KEY (gift_id, num)
);
CREATE INDEX items_owner_peer_idx   ON items (owner_peer_id) WHERE owner_peer_id IS NOT NULL;
CREATE INDEX items_owner_wallet_idx ON items (owner_wallet)  WHERE owner_wallet  IS NOT NULL;
CREATE INDEX items_checked_idx      ON items (checked_at);

-- Market ----------------------------------------------------------------
CREATE TABLE listings (
  listing_id       BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  item_id          INTEGER  NOT NULL REFERENCES items (item_id),
  market           SMALLINT NOT NULL,    -- 1 telegram, 2 fragment, 3 getgems, 4 mrkt, 5 portals, 6 tonnel, 100+ partners
  currency         SMALLINT NOT NULL,    -- 1 STARS, 2 GRAM
  price_native     NUMERIC(38, 0) NOT NULL,
  price_usd_micro  BIGINT   NOT NULL,
  fee_bps          INTEGER,
  status           SMALLINT NOT NULL,    -- 1 active, 2 sold, 3 cancelled, 4 expired
  is_stale         BOOLEAN  NOT NULL DEFAULT FALSE,
  listed_at        TIMESTAMPTZ NOT NULL,
  price_changed_at TIMESTAMPTZ NOT NULL,
  confirmed_at     TIMESTAMPTZ NOT NULL,
  source_event_id  TEXT     NOT NULL,
  last_seq         BIGINT   NOT NULL
);
CREATE UNIQUE INDEX listings_active_uq ON listings (item_id, market) WHERE status = 1;
CREATE INDEX listings_price_idx        ON listings (market, price_usd_micro) WHERE status = 1;

CREATE TABLE offers (
  offer_id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  scope            SMALLINT NOT NULL,    -- 1 item, 2 collection, 3 attribute set
  item_id          INTEGER REFERENCES items (item_id),
  gift_id          BIGINT  REFERENCES collections,
  market           SMALLINT NOT NULL,
  currency         SMALLINT NOT NULL,
  amount_native    NUMERIC(38, 0) NOT NULL,
  amount_usd_micro BIGINT   NOT NULL,
  expires_at       TIMESTAMPTZ,
  status           SMALLINT NOT NULL,    -- 1 open, 2 accepted, 3 cancelled, 4 expired
  created_at       TIMESTAMPTZ NOT NULL,
  source_event_id  TEXT     NOT NULL,
  last_seq         BIGINT   NOT NULL
);

-- Usernames and numbers -------------------------------------------------
CREATE TABLE names (
  name_id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  kind             SMALLINT NOT NULL,    -- 1 username, 2 number
  value            TEXT     NOT NULL,
  nft_address      TEXT UNIQUE,
  state            SMALLINT NOT NULL,    -- 1 available, 2 auction, 3 for_sale, 4 owned
  owner_wallet     TEXT,
  price_native     NUMERIC(38, 0),
  currency         SMALLINT,
  auction_ends_at  TIMESTAMPTZ,
  features         JSONB    NOT NULL DEFAULT '{}',   -- length, character classes, word flags, digit patterns
  last_seq         BIGINT   NOT NULL,
  updated_at       TIMESTAMPTZ NOT NULL,
  UNIQUE (kind, value)
);

-- Media -----------------------------------------------------------------
CREATE TABLE media_assets (
  asset_key        TEXT PRIMARY KEY,     -- hash of source content + recipe + renderer version
  kind             TEXT     NOT NULL,    -- poster | webp | webm | mp4 | lottie | tgs | component
  size_px          INTEGER,
  bytes            BIGINT   NOT NULL,
  sha256           BYTEA    NOT NULL,
  renderer_version TEXT     NOT NULL,
  created_at       TIMESTAMPTZ NOT NULL
);

CREATE TABLE item_media (
  item_id          INTEGER PRIMARY KEY REFERENCES items (item_id),
  version          INTEGER  NOT NULL,
  status           SMALLINT NOT NULL,    -- 1 pending, 2 ready, 3 failed, 4 stale
  manifest         JSONB    NOT NULL,    -- format → asset_key
  updated_at       TIMESTAMPTZ NOT NULL
);
```

Partners, API keys and webhook subscriptions follow the same style (§12). Partitioning of `items` is deferred: 12–50 M rows are comfortable on one primary with the indexes above.

### 7.6 ClickHouse schema (history and rollups)

```sql
CREATE TABLE events
(
  seq              UInt64,
  event_id         FixedString(32),
  event_time       DateTime64(3, 'UTC'),
  ingested_at      DateTime64(3, 'UTC'),
  asset_type       Enum8('gift' = 1, 'username' = 2, 'number' = 3),
  event_type       LowCardinality(String),
  gift_id          UInt64,
  num              UInt32,
  item_id          UInt32,
  market           LowCardinality(String),
  currency         LowCardinality(String),
  price_native     UInt64,                 -- Stars, or nano-Gram
  price_usd_micro  Int64,
  from_owner       String,
  to_owner         String,
  tx_hash          String,
  tx_lt            UInt64,
  finality         Enum8('pending' = 0, 'final' = 1),
  source           LowCardinality(String),
  schema_version   UInt16,
  payload          String CODEC(ZSTD(3))
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(event_time)
ORDER BY (gift_id, num, event_time, seq);

CREATE TABLE facet_floor_1m
(
  minute           DateTime('UTC'),
  gift_id          UInt64,
  kind             UInt8,                  -- 0 collection-wide, 1 model, 2 pattern, 3 backdrop
  attr_id          UInt32,
  market           LowCardinality(String),
  floor_usd_micro  SimpleAggregateFunction(min, Int64),
  listed_count     SimpleAggregateFunction(anyLast, UInt32)
)
ENGINE = AggregatingMergeTree
PARTITION BY toYYYYMM(minute)
ORDER BY (gift_id, kind, attr_id, market, minute);

CREATE TABLE daily_stats
(
  day                    Date,
  gift_id                UInt64,
  kind                   UInt8,
  attr_id                UInt32,
  market                 LowCardinality(String),
  floor_open             Int64,           -- USD micro-dollars
  floor_high             Int64,
  floor_low              Int64,
  floor_close            Int64,
  sales_count            UInt32,
  volume_usd_micro       Int64,
  avg_price_usd_micro    Int64,
  median_price_usd_micro Int64,
  listed_close           UInt32,
  holders_close          UInt32,
  unique_buyers          UInt32,
  unique_sellers         UInt32
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(day)
ORDER BY (day, gift_id, kind, attr_id, market);
```

### 7.7 Event catalog

Every event carries the common envelope: `seq`, `event_id`, `event_type`, `asset_type`, `event_time`, `ingested_at`, `source`, `finality`, `schema_version`, `payload`.

| Event | Meaning | Key payload fields |
|---|---|---|
| `catalog.collection_added` | A new gift collection appeared | `gift_id`, `title` |
| `catalog.supply_changed` | `issued` or `total` changed | `gift_id`, `old`, `new` |
| `catalog.attributes_changed` | The attribute catalog changed | `gift_id`, `added`, `removed`, `changed` |
| `item.minted` | A new item exists | `slug`, `origin` (auction, upgrade, craft), `attributes` |
| `item.owner_changed` | Owner differs from stored state | `slug`, `from`, `to`, `source`, `finality` |
| `item.custody_changed` | Moved between Telegram, chain and venue escrow | `slug`, `from_state`, `to_state` |
| `item.crafted`, `item.burned` | Crafting result; ingredient consumed | `slug`, `recipe` |
| `item.fields_changed` | Other observed changes (value estimate, offer minimum, theme) | `slug`, `diff` |
| `listing.created`, `listing.price_changed`, `listing.removed` | Listing lifecycle | `slug`, `market`, `price`, `reason` |
| `sale.completed` | A sale settled | `slug`, `market`, `price`, `buyer`, `seller`, `tx` |
| `offer.created`, `offer.cancelled`, `offer.expired`, `offer.accepted` | Offer lifecycle | `scope`, `slug` or `collection`, `amount`, `expires_at` |
| `auction.updated`, `auction.round_completed`, `auction.finished` | Release and Fragment auctions | `auction_id`, `state` (no bidder identities) |
| `name.state_changed` | Username or number changed state | `kind`, `value`, `from`, `to`, `price` |
| `media.updated`, `media.failed` | Media pipeline results | `slug` or `component`, `version` |
| `system.coverage_gap_opened`, `system.coverage_gap_closed` | Completeness incidents (internal; **not** in partner feeds) | `gift_id`, `num` |

---

## 8. Memory: history and daily snapshots

### 8.1 What "Memory" means

Lochin never overwrites history. Four guarantees:

1. **Nothing is lost.** Every observed change is an immutable event; raw payloads that produced events are kept for replay.
2. **Everything is rebuildable.** Postgres state, ClickHouse tables and search indexes are projections of the event log plus snapshots.
3. **Every day is frozen.** A full, checksummed snapshot of the universe is published daily.
4. **Any read can be asked "as of" a past time**, and the answer is reproducible.

### 8.2 Layers

| Layer | Content | Store | Retention |
|---|---|---|---|
| **M0 Raw lake** | Payloads that produced an event, every parse error, and a 1% sample of unchanged payloads; zstd-compressed, partitioned by source and date | Object storage | 90 days hot, then cold for 1 year ⚠️ policy |
| **M1 Event log** | Normalized, immutable domain events (§7.7) | Redpanda 7–14 days for replay; ClickHouse `events` forever | Forever |
| **M2 Current state** | Latest state per entity | PostgreSQL | Live |
| **M3 Rollups** | Floors, volumes, holders per minute, hour, day by collection, attribute and venue | ClickHouse | Minute: 90 days; hour: 2 years; day: forever |
| **M4 Daily snapshots** | Full-universe Parquet plus manifest | Object storage with object-lock | Daily full for 35 days; then weekly full plus daily deltas; statistics forever |
| **M5 Archive** | Compacted monthly snapshots | Cold object storage | Forever |

### 8.3 Daily snapshot specification

**Cut.** 00:00:00 UTC. The snapshotter records `seq_cut`, the last event whose `event_time` is before the cut, and reads every dataset at that watermark so all files are mutually consistent.

| Dataset | Content | Partitioning |
|---|---|---|
| `catalog` | collections and attributes (with rarity, colors, source hashes) | none |
| `items_state` | full gift state: attributes, owner, custody, flags, derived fields | by `gift_id` |
| `ownership` | minimal item → owner and custody mapping (for cheap holder analysis) | by `gift_id` |
| `listings_open` | all active listings with price, venue, age | by venue |
| `offers_open` | all open offers | by venue |
| `sales_day` | every sale of the day | by hour |
| `events_day` | every event of the day (replay input) | by hour |
| `stats_daily` | per collection, model, pattern, backdrop and venue: floor open, high, low, close; sales count; volume (Gram and USD); average and median price; listed count; holders; unique buyers and sellers; mints; burns; on-chain share | by collection |
| `names_state` | usernames and numbers: state, price, auction end, owner wallet, features | by kind |
| `media_manifest` | item → asset hashes and media version | by `gift_id` |

**Manifest.** `manifest.json` lists `schema_version`, `date`, `seq_cut`, row counts, every file with its SHA-256, a `merkle_root` over the file hashes, `created_at`, `previous_manifest_sha256` (a hash chain across days) and an Ed25519 `signature`. Example in Appendix A.

**Publication.** `s3://lochin-memory/snapshots/dt=YYYY-MM-DD/…`, listed at `/v1/snapshots` and downloadable through signed URLs. Target publication time: 00:30 UTC.

**Intraday.** Hourly `floors_hourly` and `listings_open` checkpoints support partners that need more than daily granularity.

### 8.4 Time travel

| Read | How it is served | Cost |
|---|---|---|
| `GET /v1/items/{slug}?as_of=T` | Replay that item's events (ordered by item, time, sequence) up to `T` | proportional to the item's history |
| Collection ownership or listings `as_of=T` | Nearest daily snapshot at or before `T`, plus the events between the cut and `T` (at most 24 h) | proportional to that collection's events in the window |
| Floors, volumes, holders over time | Rollups directly | cheap |

### 8.5 Storage estimates ⚠️

| Store | Estimate | Basis |
|---|---|---|
| PostgreSQL | 60–120 GB at 12 M items, including indexes | ≈ 1.5 KB per item row plus indexes |
| ClickHouse events | ≈ 0.5–0.8 GB per day, ≈ 180–290 GB per year | assumes ≈ 3 M events per day at 150–250 B compressed |
| Daily full snapshot | ≈ 1–2 GB | 12 M rows, columnar, dictionary-encoded, zstd |
| Snapshots, after compaction | ≈ 0.1–0.2 TB per year | 35 daily fulls plus weekly fulls and daily deltas |
| Raw lake | ≈ 1–3 GB per day | only payloads that produced events or errors, plus sampling |
| Hot index memory | ≈ 1–2 GB at 12 M items; ≈ 4–8 GB at 50 M | see §9.6 |

These are order-of-magnitude figures; Phase 0 replaces them with measurements from real data.

### 8.6 Rebuild and replay

- **Projection versioning.** Each projector carries a `projection_version`. A new version runs in **shadow** (writing to side tables), is checked against the live version by row counts and sampled equality, and is then swapped in.
- **Recovery order.** Postgres and ClickHouse from the latest snapshot plus event replay from `seq_cut`; the index service from Postgres plus a replay of the last few minutes.
- **Targets.** Index service cold start ≤ 3 minutes ⚠️ (to be measured); full Postgres rebuild from snapshot within hours, not days.

### 8.7 Integrity and audit

- SHA-256 on every object; a Merkle root and a signed manifest per day; a hash chain of manifests.
- Object-lock (write-once) on snapshot buckets for the retention window.
- A small open-source CLI verifies a downloaded snapshot against its manifest and public key.

### 8.8 Privacy and deletion

Lochin stores Telegram peer identifiers only as far as Telegram or the chain makes them publicly visible. To honour opt-out and deletion requests without rewriting immutable history, personal identifiers in the event log and snapshots are stored under **per-subject encryption keys**; deleting the key makes those identifiers unreadable ("crypto-shredding"). On-chain data stays public by nature. Legal review required before launch (§16, §22).

---

## 9. Filter and search system

The goal is that a collector, a bot and a partner marketplace can all ask **the same question in the same language** and get an answer in tens of milliseconds, with counts and floor prices alongside the results.

### 9.1 Principles

- **One query language** for the web app, the API, saved filters, alerts and partner feeds.
- **Exact filters, ranked text.** Filters are exact. Only free-text search is ranked and typo-tolerant.
- **Facets are first-class.** Every result can come with counts and **floor prices per facet value**.
- **Predictable cost.** Every query has a cost estimate and a budget; expensive queries are rejected with a hint, not allowed to slow others.
- **Stable semantics.** The same filter returns the same set over REST, WebSocket and webhooks.

### 9.2 Filter catalog

**Gifts**

| Group | Fields | Operators |
|---|---|---|
| Identity | `collection`, `slug`, `num`, `num_class`, `num_digits`, `nft_address` | `in`, `not_in`, `eq`, `prefix` (slug), `between` (num), `any`/`all`/`none` (num_class flags) |
| Attributes | `model`, `pattern`, `backdrop`; `rarity.<attr>.permille`; `rarity.<attr>.tier`; `rarity_score`; `rarity_rank`; `crafted` | `in`, `not_in`, `between`, `eq` |
| Market | `listed`, `listing.market`, `listing.currency`, `listing.price.gram`, `listing.price.stars`, `listing.price.usd`, `listing.listed_at`, `listing.price_changed_at`, `listing.price_drop_pct` (window), `price_vs_floor`, `price_vs_model_floor`, `is_floor`, `is_model_floor`, `deal_score` | `eq`, `in`, `between`, `gte`, `lte` |
| Offers and auctions | `offer.has_open`, `offer.top.usd`, `auction.active`, `auction.ends_at`, `craftable`, `craft.chance_permille` | `eq`, `between` |
| Ownership | `owner` (peer id, username, wallet or name), `owner.kind`, `custody` (telegram, hosted, wallet, market_escrow), `on_chain`, `host`, `owner.holdings.collection_count` | `eq`, `in`, `between` |
| History | `last_sale.price.usd`, `last_sale.at`, `sale_count`, `never_sold`, `transfer_count`, `minted_at`, `held_since`, `initial_price.usd` | `between`, `eq` |
| Value | `tg_value.usd`, `lochin_value.usd` | `between` |
| Flags | `has_theme`, `has_peer_color`, `resale_ton_only`, `offers_enabled`, `burned` (excluded unless requested) | `eq` |
| Media | `media.ready`, `media.has_animation` | `eq` |
| Text | `q` — slug prefix, collection title, attribute names, owner username or name; typo-tolerant | n/a |

**Usernames**

| Group | Fields | Operators |
|---|---|---|
| Form | `length`, `charset` (letters, digits, underscore, mixed), `has_digits`, `has_underscore`, `starts_with`, `ends_with`, `contains` | `between`, `in`, `eq`, `prefix` |
| Language | `word` (dictionary word), `lang` (word-list language) | `eq`, `in` |
| Market | `state` (available, auction, for_sale, owned), `price.gram`, `price.usd`, `auction.ends_at`, `bids_count` | `in`, `between` |
| History | `last_sale.*`, `owner_wallet` | `between`, `eq` |

**Numbers (+888)**

| Group | Fields | Operators |
|---|---|---|
| Form | `prefix`, `length`, `digit_sum`, `contains`, `pattern` (repdigit, sequential, palindrome, repeating block, round) | `prefix`, `between`, `in` |
| Market | `state`, `price.gram`, `price.usd`, `auction.ends_at` | `in`, `between` |
| History | `last_sale.*`, `owner_wallet` | `between`, `eq` |

### 9.3 Query language

**Filter DSL (`POST /v1/items:search`).** Top-level keys: `asset`, `where`, `sort`, `facets`, `page`, `fields`, `include`, `as_of`, `consistency`.

- Boolean structure: `and`, `or`, `not`; leaves are `{field: {operator: value}}`.
- Operators: `eq`, `ne`, `in`, `not_in`, `gt`, `gte`, `lt`, `lte`, `between`, `prefix`, `exists`, `any`, `all`, `none`.
- Limits: at most 64 leaf clauses, 3 nested boolean levels, 500 values per `in`, 8 facets per request.

```json
{
  "asset": "gift",
  "where": { "and": [
    { "collection": { "in": ["example-gift", "other-gift"] } },
    { "model": { "in": ["Alpha", "Bravo"] } },
    { "backdrop": { "not_in": ["Charcoal"] } },
    { "rarity.model.permille": { "lte": 20 } },
    { "num": { "between": [1, 5000] } },
    { "num_class": { "any": ["palindrome", "repdigit"] } },
    { "listing.price.usd": { "between": [100, 5000] } },
    { "listing.market": { "in": ["mrkt", "portals", "getgems"] } },
    { "custody": { "in": ["telegram", "wallet"] } }
  ]},
  "sort": [ { "field": "listing.price.usd", "dir": "asc" } ],
  "facets": [
    { "field": "model",    "limit": 50, "metrics": ["count", "floor"] },
    { "field": "backdrop", "limit": 50, "metrics": ["count", "floor"] },
    { "field": "pattern",  "limit": 50, "metrics": ["count", "floor"] },
    { "field": "listing.market", "metrics": ["count", "floor"] }
  ],
  "page": { "limit": 100, "cursor": null },
  "fields": ["slug", "num", "attributes", "best_listing", "media.poster", "media.animated.webp"],
  "consistency": { "max_staleness_ms": 5000 }
}
```

**URL shorthand (`GET /v1/items`).** Same engine; comma means `in`; suffixes build operators.

```
GET /v1/items?collection=example-gift&model=Alpha,Bravo&backdrop.not=Charcoal
    &listing.price.usd.gte=100&listing.price.usd.lte=5000&listing.market=mrkt,portals
    &sort=listing.price.usd&order=asc&limit=100&facets=model,backdrop
    &fields=slug,num,best_listing,media.poster
```

Both forms are canonicalized (sorted clauses, normalized values) before caching so equivalent queries share cache entries.

### 9.4 Facets and aggregations

- A facet request is `{field, limit, metrics, order}`. Metrics per value: `count` (matching items), `listed` (matching listed items), `floor` and `ceiling` (cheapest and priciest matching listing in the requested currency basis), `avg`, and an approximate `median` (t-digest).
- **Disjunctive faceting.** When counting values of field F, the filters on F itself are **excluded**, so users see the alternatives they could switch to. Values currently selected are flagged `selected: true`.
- Range facets: price and number histograms with fixed or automatic edges.
- The response includes an exact `total` (bitmap population count is cheap) and overall collection aggregates when a single collection is selected.

### 9.5 Sorting and pagination

- Sort keys: price (per currency basis), `listing.listed_at`, `listing.price_changed_at`, `last_sale.at`, `num`, `rarity_rank`, `rarity_score`, `deal_score`, `listing.price_drop_pct`, `auction.ends_at`, and `random` with a seed. Ties are always broken by `item_id`.
- **Keyset cursors only** (no offsets): an opaque token holding the last sort values, `item_id`, the canonical query hash and an index epoch. Cursors live 5 minutes. Items may appear or vanish between pages; this is documented.
- Page size: default 50, maximum 200 (500 for partners).

### 9.6 Engine design: the Lochin Hot Index

The filter engine sits behind an **Index Service interface** (gRPC): `Search(query) → hits, facets, cursor`, `Apply(mutations, seq)`, `Checkpoint()`, `Restore()`. Two implementations exist over the project's life: a **Typesense adapter** for the MVP and the **Lochin Hot Index** as the target. The API never changes.

**Data layout**

- **Document id** = `item_id` (dense `uint32`).
- **Categorical columns** (collection, model, pattern, backdrop, owner kind, custody, state, rarity tiers) are dictionary-encoded and held as `uint16` or `uint32` arrays.
- **One Roaring bitmap per categorical value**, plus one per flag and per `num_class` bit. A filter such as "model in {A, B} and backdrop = C" is a union followed by an intersection of bitmaps.
- **Numeric columns** (`num`, `rarity_score`, `rarity_rank`, `minted_at`, last-sale USD and time, value estimates) are plain arrays. Frequently ranged columns (price, `num`, `rarity_rank`) also get **bit-sliced indexes** so ranges become bitmap operations.
- **Listings segment.** Active listings form a separate, much smaller index (≈ hundreds of thousands to a million rows) with price-ordered structures globally and per collection, plus bitmaps for venue and currency.
- **Owner postings** map an owner to a bitmap of items. **Text structures** (prefix trie for slugs, n-gram index for owner names and attribute names) support `q`.

**Query planning**

1. Parse and normalize: push `not` down, flatten, canonicalize.
2. Estimate selectivity from bitmap cardinalities; evaluate the boolean tree smallest-first into a candidate bitmap.
3. If sorting by price over listed items: if the candidate set is small (≈ ≤ 50,000) materialize it and take the top K with a heap; otherwise **walk the price-ordered listing structure and test membership** until K hits are found (early exit).
4. Facets: for each facet field F compute `candidates_F` (all filters except F's own). Counts are population counts of `candidates_F ∧ bitmap(value)`. Floors come from walking price order until every requested value has a floor or a scan budget is hit. The unfiltered case reads **precomputed floors** in O(1).
5. Hydrate the K ids with one batched Redis read (or a local read-through cache), compose and return.

**Precomputed aggregates.** Counts and floors per `(collection, attribute value, venue)` are maintained incrementally with min-heaps using lazy deletion, and verified periodically against a full recompute.

**Updates and consistency**

- Projectors emit index mutations tagged with `seq`. A single writer per shard applies them in batches every 50–100 ms into a delta layer. Readers use **immutable epochs** (copy-on-write containers), so queries never block on writes. Background compaction merges deltas.
- **Visibility lag target:** event → searchable in ≤ 500 ms ⚠️.
- **Persistence:** checkpoint to local NVMe every 60 s together with the last applied `seq`; on restart load the checkpoint and replay from the backbone; if no checkpoint exists, rebuild from Postgres (≤ 3 minutes ⚠️).
- **Replication:** N identical replicas consume the same ordered stream. The pipeline is deterministic, so no consensus protocol is needed. The load balancer ejects a replica whose lag exceeds a threshold (≈ 2 s).
- **Sharding:** only when memory requires it (≈ 50 M items). The query service scatter-gathers: merge top-K, sum counts, take minimum floors.

**Memory model ⚠️**

| Component | 12 M items | 50 M items |
|---|---|---|
| Categorical columns | ≈ 0.2 GB | ≈ 0.8 GB |
| Numeric columns | ≈ 0.35 GB | ≈ 1.4 GB |
| Roaring bitmaps (≈ 7 memberships per item) | ≈ 0.2–0.4 GB | ≈ 0.8–1.6 GB |
| Owner postings and text structures | ≈ 0.2–0.4 GB | ≈ 0.8–1.6 GB |
| Listings segment | tens of MB | hundreds of MB |
| **Total** | **≈ 1–2 GB** | **≈ 4–8 GB** |

This fits comfortably on one 32 GB node per replica, with room for the delta layer.

**MVP implementation (Typesense adapter).** Documents are items with flattened fields and the *best* listing's fields; facet counts use `facet_by`; floors per value use `group_by` with `group_limit = 1` sorted by price, for facets of moderate cardinality, and otherwise fall back to the precomputed floors from ClickHouse rollups. Known limits: best-listing-only semantics for venue filters, and floor queries whose cost grows with facet cardinality. Those limits are the reasons for the promotion gate in §5.5.

**Where ClickHouse fits.** Ad-hoc analytical filters over history, large exports and rollups. It is not on the interactive hot path.

### 9.7 Consistency model

- Reads are eventually consistent with the index lag (target ≤ 500 ms). Every response carries `index_seq` and `lag_ms`.
- Callers can bound staleness with `consistency.max_staleness_ms`; if a replica is behind, the query service picks another.
- **Read-your-writes for partners:** an ingest response returns `seq`; a later query with `min_seq` waits up to 2 s for the index to reach it.

### 9.8 Cost control and abuse prevention

- A **cost estimator** (sum of the smallest bitmap cardinalities per branch, number of OR branches, facets × values) runs before execution. Over-budget queries return `422 QUERY_TOO_EXPENSIVE` with a suggestion.
- Server-side timeouts: 250 ms default, 1 s for partners. Concurrency limits per key. Result-size and DSL limits (§9.3).
- Cache keys are canonicalized to raise hit ratio; popular queries are warmed.

### 9.9 Saved filters and alerts

- A saved filter is a stored DSL plus an owner and a delivery channel (bot, webhook, stream).
- **Matching engine.** Each relevant event carries the item's attributes. Saved filters are compiled into small predicate programs and indexed by `(collection, required attribute values)` so each event is tested only against plausible filters. Target: ≈ 100,000 saved filters evaluated per event in well under a millisecond on average ⚠️ benchmark.
- Alert types: new listing matches, price drops to or below a threshold, floor change, a matching item sells, a matching item is minted.
- Deduplication, per-user rate limits and a digest mode prevent floods.

### 9.10 Benchmark and acceptance

| Item | Plan |
|---|---|
| Datasets | 12 M real or realistic items; 50 M synthetic |
| Query mix | 60% single-collection facet browse · 20% cross-collection attribute search · 10% owner lookups · 10% text |
| Load levels | 500, 2,000 and 5,000 rps |
| Pass criteria | NFR-01 at 2× the target load; sustained ≥ 5,000 index mutations per second with query p99 degrading by no more than 20% |
| Contenders | Typesense adapter · Hot Index prototype · ClickHouse (as a reference) |
| Output | a decision record for the §5.5 gate, with numbers |

---

## 10. Media and animation service

### 10.1 Goals

- **Every item has its animation and media in the API**, not just a link to someone else's CDN.
- Media is **kept up to date automatically**: when upstream art changes, our outputs change.
- Fast for end users (small files, CDN, immutable URLs) and **usable by partners who cannot render Lottie**.
- Cost-controlled: render what is needed, when it is needed.

### 10.2 How a gift looks

Telegram describes a collectible gift's appearance through three attributes: a **model** (an animated sticker document), a **pattern** (a sticker document applied repeatedly over the backdrop) and a **backdrop** (four colors: center, edge, pattern and text) ✅. Composition, in layer order:

1. Radial gradient from the backdrop's center color to its edge color.
2. The pattern sticker, tiled over the backdrop and tinted with the pattern color.
3. The model animation, centered.

TGS files are gzip-compressed Lottie animations. Community documentation shows per-slug files on the Fragment CDN — Lottie JSON, TGS, still images in several sizes and WebP ✅ — which we treat as **upstream official renders**. Which layers each upstream file already contains is verified in Phase 0 (Spike C) ⚠️.

### 10.3 Asset taxonomy

| Class | What | Count and size ⚠️ | Mutability |
|---|---|---|---|
| **Components** | Model and pattern stickers (TGS and Lottie JSON); backdrop color sets | tens of thousands of files, a few GB in total | Immutable by content hash; new hash means new version |
| **Upstream renders** | Official Lottie, TGS and stills per slug, mirrored on demand | lazy | Revalidated (§10.8) |
| **Composed renders** | Poster, animated WebP, WebM, MP4 per item and size; optional 1200×630 share card | hot set eager; the rest lazy | Content-addressed, versioned |

Sending components plus a composition recipe lets a Lottie-capable client compose **client-side with zero per-item storage**; composed renders exist for everyone else.

### 10.4 Delivery formats

| Format | Use | Typical size at 256 px ⚠️ | Alpha | Notes |
|---|---|---|---|---|
| Poster, WebP (AVIF later) | Lists and grids | 10–25 KB | yes | Always available first |
| Animated WebP | Broad browser support | 150–400 KB | yes | Default animated format |
| WebM (VP9) | Modern browsers, lighter than WebP | 80–200 KB | yes | Alpha support varies by browser |
| MP4 (H.264) | Universal fallback, mobile | 80–200 KB | no (backdrop baked in) | |
| Lottie JSON | Client-side players, any size | 20–200 KB | yes | Sharp at any resolution |
| TGS | Telegram-native consumers | 10–60 KB | yes | |

Sizes offered: 128, 256 and 512 px. Only requested sizes and formats are produced.

### 10.5 URLs and caching

- **Immutable:** `https://media.lochin.example/m/{hh}/{sha256}/{kind}-{size}.{ext}` with `Cache-Control: public, max-age=31536000, immutable`.
- **Alias (mutable):** `https://media.lochin.example/g/{slug}/latest/{kind}-{size}.{ext}` returns a 302 to the immutable URL with a 60 s TTL, so partners can hard-code stable links.
- `ETag` equals the content hash. Edge `Accept` negotiation serves AVIF or WebP where supported. CORS is open for GET. Optional signed URLs for restricted tiers.

### 10.6 Pipeline

1. **Trigger:** new item, changed component, renderer version bump, cache miss, or `POST /v1/media:resolve` from a partner.
2. **Plan:** diff the required asset set against `item_media.manifest`.
3. **Fetch components** from Telegram (`upload.getFile`) or the Fragment CDN; verify content hashes; store under `components/`.
4. **Compose and render:** render Lottie frames with a headless renderer (rlottie or Skia/Skottie) at the target size; composite over the backdrop gradient and pattern layer; encode (libwebp, ffmpeg).
5. **Publish:** write content-addressed objects; insert `media_assets`; update `item_media` (`version + 1`); emit `media.updated`; purge the alias cache tag.
6. **Verify:** frame count, duration, size budget and a visual check on sampled items.

Jobs are idempotent: `asset_key = hash(source content hashes + recipe + renderer version + size + format)`. Retrying or re-running never duplicates work or output.

### 10.7 Scheduling and capacity ⚠️

| Queue | What | Policy |
|---|---|---|
| P0 | Newly listed items, `media:resolve` requests | Immediate |
| P1 | New mints | Within seconds |
| P2 | On-demand cache misses | Rendered, then cached |
| P3 | Warm-up and backfill | Idle capacity |

- **Eager** for components, listed items and items with recent activity; **lazy** (on first request) for the rest.
- Rendering costs roughly 200–400 ms of CPU per item per format and size, so ten cores deliver on the order of 25–50 items per second per format. Bootstrapping a 300,000-item hot set takes hours, not days. Release auctions can mint in bursts of 100–200 items per second, so render workers autoscale to 32–64 cores.
- **Cost levers:** only requested sizes and formats; AVIF later; evict renders idle for 90 days and regenerate on demand.

### 10.8 Keeping media fresh

This is the answer to "animations must keep updating".

**Change detection**

| Signal | Mechanism |
|---|---|
| Attribute catalog changes | `attributes_hash` per collection, checked every 5 minutes (cheap); on change, diff attributes and mark the affected components |
| Source document changes | Store `(doc_id, size, sha256)` per component; re-download on id or size change; verify a rotating 1% of components by hash every day |
| Upstream CDN changes | Conditional GET (`ETag` or `Last-Modified`) weekly and on demand |
| Our own changes | Renderer or recipe version bump |

**Fan-out.** A changed component maps to its items instantly through the model, pattern and backdrop bitmaps (§9.6). Affected items get `item_media.status = stale` and are re-rendered by priority, listed items first.

**Versioning and safety.** `media.version` increments; old immutable URLs keep working, so caches never serve broken content; the API returns the new URLs; `media.updated` events and webhooks inform partners. The previous version is kept for 30 days and can be pinned.

**SLOs ⚠️.** Component change → listed items re-rendered within 1 hour; others on next request or within 24 hours. New listed item → media ready in ≤ 10 s (p95).

### 10.9 Licensing and compliance

Gift artwork belongs to Telegram and issuers. Before mirroring or transforming it we confirm the applicable terms (§16, §22). The service supports two modes per environment and per partner tier: **hotlink mode** (API returns upstream URLs only) and **mirror mode** (our CDN). It includes a takedown process, a `media.credit` field, access logging, and partner terms that restrict redistribution as required.

### 10.10 Client guidance

Use the poster in lists and grids. Start animation only on hover or when in view. Prefer MP4 or WebM on mobile. Use Lottie where a player exists. Respect `prefers-reduced-motion`. Use `loading="lazy"` and preconnect to the media domain. Consider sprite sheets for very dense grids.

### 10.11 Media in the API

`GET /v1/items/{slug}/media`, `POST /v1/media:resolve` (batch resolve and pre-warm), `GET /v1/collections/{id}/attributes?include=media`, and `media.updated` over streams and webhooks. The response shape (status, version, poster, animated formats, Lottie and TGS, components, composition recipe) is shown in Appendix A.

### 10.12 Quality gates

Automated checks run before publishing: duration within one frame of the source; frame rate; loop closure; size budget per format (for example animated WebP at 256 px ≤ 400 KB ⚠️); visual regression on a golden set of 200 items (structural similarity ≥ 0.98 against reference renders). Failures retry with alternate encoder settings, then alert.

---

## 11. Public API

### 11.1 Principles

- **API-first.** The web app, Mini App and bot are clients of the same public API. If the UI can show it, the API can return it.
- **Boring and predictable.** Plain REST and JSON, stable machine-readable error codes, additive evolution.
- **Fast by construction.** Cacheable at the edge, canonical queries, batched hydration, compressed responses.
- **Honest.** Every response says how fresh it is and where it came from.
- **One spec.** OpenAPI 3.1 is the source of truth; SDKs, docs and mocks are generated from it.

### 11.2 Authentication and tiers

| Tier | Authentication | Limits (proposal ⚠️) | Includes |
|---|---|---|---|
| Public | none | 30 rps per IP, burst 60; cache-friendly endpoints only | catalog, items, limited search, floors |
| Developer | API key (`X-API-Key`) | 20 rps, 100,000 requests per day, 1 stream connection | + history, saved filters, limited webhooks |
| Pro | API key | 200 rps, 5 M requests per day, 5 stream connections | + daily bulk exports, larger query budget |
| Partner | OAuth2 client credentials (JWT) or mTLS; HMAC-signed webhooks | custom, from 1,000 rps | + changefeed, streams, snapshots, ingest, mapping profiles, SLA |
| Internal | service identity (mTLS) | — | admin and operations |

### 11.3 Endpoint catalog

| Group | Endpoint | Purpose |
|---|---|---|
| **Catalog** | `GET /v1/collections` | Collections with supply, listed counts and floors |
| | `GET /v1/collections/{id}` | One collection |
| | `GET /v1/collections/{id}/attributes` | Models, patterns, backdrops with rarity, counts, floors and media (`kind`, `include=media`) |
| | `GET /v1/collections/{id}/stats` | Windowed statistics (24 h, 7 d, 30 d) |
| **Items** | `GET /v1/items/{slug}` | One item with attributes, owner, listings, media, freshness |
| | `POST /v1/items:batchGet` | Up to 500 slugs |
| | `POST /v1/items:search` | Filter DSL (§9.3) with facets |
| | `GET /v1/items` | URL-shorthand filters |
| | `GET /v1/items/{slug}/history` | Event history, paginated |
| | `GET /v1/items/{slug}/prices` | Price series (sales and listings) |
| | `GET /v1/items/{slug}/media` | Media manifest |
| | `POST /v1/media:resolve` | Batch resolve media URLs and pre-warm |
| **Market** | `GET /v1/listings`, `/v1/sales`, `/v1/offers` | Normalized market records with filters |
| | `GET /v1/floors` | Floors grouped by collection, model, pattern, backdrop, venue |
| | `GET /v1/floors/history` | Floor time series |
| | `GET /v1/activity` | Unified feed: mints, listings, sales, transfers |
| | `GET /v1/auctions`, `/v1/auctions/{id}` | Release auctions (no bidder identities) |
| **Owners** | `GET /v1/owners/{id}/items` | Items owned by a peer, username or wallet (as publicly visible) |
| | `GET /v1/owners/{id}/portfolio` | Value summary of those items |
| **Usernames and numbers** | `POST /v1/usernames:search`, `GET /v1/usernames/{name}` | Search and detail |
| | `POST /v1/numbers:search`, `GET /v1/numbers/{number}` | Search and detail |
| **Memory** | `GET /v1/snapshots`, `/v1/snapshots/{date}`, `/v1/snapshots/{date}/files/{name}` | Daily snapshot listing, manifest, signed download |
| | `GET /v1/timeseries` | Floors, volumes, listings, holders over time (`interval=1m,1h,1d`) |
| | any `GET` with `as_of=<timestamp>` | Time-travel reads (§8.4) |
| **Realtime and partners** | `WS /v1/stream`, `GET /v1/events` (SSE) | Live subscriptions |
| | `GET /v1/changes` | Ordered, resumable changefeed |
| | `/v1/webhooks` (CRUD), `/v1/webhooks/{id}:test`, `/v1/webhooks/{id}:replay` | Webhook management |
| | `POST /v1/exports`, `GET /v1/exports/{id}` | Asynchronous bulk exports |
| | `POST /v1/ingest/listings`, `/sales`, `/offers`, `/cancellations` | Partner ingest (two-way) |
| **Alerts** | `/v1/saved-filters`, `/v1/alerts` (CRUD) | Saved filters and alert rules |
| **Meta** | `GET /v1/coverage`, `/v1/status`, `/v1/fx`, `/v1/schema` | Completeness, health, FX table, OpenAPI |

### 11.4 Conventions

| Topic | Convention |
|---|---|
| Formats | JSON by default; `application/x-ndjson` for large streamed lists; responses compressed (`br`, `zstd`, `gzip`) |
| Time and money | ISO 8601 UTC with milliseconds; durations in ms; **money as decimal strings** |
| Field selection | `fields=` (dot paths, allow-listed) and `include=` (`provenance`, `media.components`, `deal.explain`, `history.summary`); defaults are small for lists |
| Pagination | Cursor only (§9.5) |
| Errors | RFC 9457 `application/problem+json` with `type`, `title`, `status`, `detail`, stable `code`, `request_id`, `retry_after_ms` |
| Error codes | `INVALID_FILTER`, `QUERY_TOO_EXPENSIVE`, `NOT_FOUND`, `RATE_LIMITED`, `UNAUTHENTICATED`, `FORBIDDEN_FIELD`, `STALE_READ_UNAVAILABLE`, `CURSOR_EXPIRED`, `IDEMPOTENCY_CONFLICT`, `INGEST_INVALID_SIGNATURE` |
| Caching | `ETag` with `If-None-Match` (304); lists `s-maxage=1–5` with `stale-while-revalidate=10`; item detail `s-maxage=1`; snapshots and media long-lived; `Surrogate-Key` headers (collection, slug, venue) for precise purge |
| Rate limits | `RateLimit-Limit`, `RateLimit-Remaining`, `RateLimit-Reset`, `Retry-After` on 429; search is cost-weighted (§9.8) |
| Idempotency | `Idempotency-Key` on every write |
| Versioning | URL `/v1`; additive changes only; breaking changes ship as `/v2` with at least 6 months of overlap and `Sunset` headers ⚠️ |
| Meta headers | `Lochin-Request-Id`, `Lochin-Index-Seq`, `Lochin-Index-Lag-Ms` |

### 11.5 Honesty fields

Items and listings carry a `freshness` object (state `fresh`, `delayed`, `stale` or `unavailable`; age in ms; per-field source and age) and, on request, `provenance` (§6.8). A client can therefore decide whether a price is trustworthy enough to act on.

### 11.6 Documentation, SDKs and sandbox

OpenAPI 3.1 (REST), AsyncAPI 3 (streams and webhooks), JSON Schema (events), Protobuf (gRPC). Generated SDKs for TypeScript, Python and Go. Interactive reference with a try-it console, a Postman collection, a **sandbox** with deterministic synthetic data, a public changelog and a status page. Target: first successful call in under five minutes.

---

## 12. Partner integration

This section is what lets marketplaces like MRKT, Portals, Getgems and others **consume all of Lochin's data and contribute their own**.

### 12.1 Integration modes

| Mode | How | Best for | Guarantees |
|---|---|---|---|
| **Pull** | REST: `items:search`, `items:batchGet`, `floors` | UI-like use, spot lookups | Cached, rate-limited |
| **Changefeed** | `GET /v1/changes?cursor=` | Reliable synchronization of everything or a filtered subset | Total order by `seq`, per-entity order, at-least-once, resumable, 14-day replay ⚠️ |
| **Webhooks** | HTTPS POST to the partner | Event-driven integrations | At-least-once, HMAC-signed, retries for up to 24 h, replay endpoint |
| **Stream** | WebSocket, SSE or gRPC stream | Sub-second consumers | Ordered per subscription, resumable |
| **Bulk** | Daily snapshots, hourly checkpoints, asynchronous exports | Warehouses and backfills | Checksummed, signed manifests |
| **Ingest** | `POST /v1/ingest/*` | Venues contributing their own data | Idempotent, signed, reconciled |

### 12.2 Changefeed

`GET /v1/changes?cursor=<opaque>&types=listing.*,sale.completed&collection=example-gift&limit=1000`

- Response: `events[]`, `next_cursor`, `has_more`, `lag_ms`.
- **Order.** A single global `seq` is assigned when the normalizer commits an event, so the feed is totally ordered. Each event also carries `prev_seq` for the same entity, letting a consumer detect gaps.
- **Filtering.** Besides `types` and `collection`, a partner can attach a **filter in the same DSL** (a *filtered changefeed*), limited by its entitlements.
- **Retention.** 14 days ⚠️. An older cursor returns `410 CURSOR_EXPIRED`; the consumer restarts from the latest snapshot plus `GET /v1/changes` from the snapshot's `seq_cut`.
- **Pending and final.** Chain-sourced events appear first with `finality: pending`; the confirmation arrives as a second event with `supersedes: <event_id>`.

### 12.3 Webhooks

**Subscription fields:** `url`, `secret`, `types`, optional `filter` (DSL), `batch_max_events`, `batch_max_ms`, `schema_version`.

**Delivery:** `POST` with a JSON array of events and these headers:

| Header | Meaning |
|---|---|
| `Lochin-Delivery-Id`, `Lochin-Attempt` | Delivery identity and attempt number |
| `Lochin-Signature` | `t=<unix>,v1=<hex HMAC-SHA256 of "t.body" with the secret>`; receivers reject timestamps more than 5 minutes off |

- **Retries:** 1 s, 5 s, 30 s, 2 min, 10 min, 1 h, 6 h, 24 h; then dead-letter. A subscription failing continuously for 24 h is paused and the owner is notified.
- **Ordering:** at-least-once; retries can reorder. Consumers use `seq` and `prev_seq`, and dedupe by `event_id`.
- **Replay:** `POST /v1/webhooks/{id}:replay` for a time range or the dead-letter queue.
- **Safety (SSRF):** HTTPS only, private and link-local ranges denied, DNS pinned for the request, 5 s timeout.

### 12.4 Streaming

WebSocket messages (JSON):

```
→ {"op":"auth","key":"…"}
→ {"op":"subscribe","id":"s1","topic":"listings","filter":{ …DSL… },"resume_from":123456}
← {"op":"event","sub":"s1","seq":123457,"event":{ … }}
← {"op":"heartbeat","ts":1764576000000}
← {"op":"error","code":"RATE_LIMITED","retry_after_ms":1000}
```

- Topics: `activity`, `listings`, `sales`, `items:{slug}`, `collections:{id}`, `floors:{collection}`, `auctions`, `media`.
- Resume with `resume_from` (WebSocket) or `Last-Event-ID` (SSE). Slow consumers that overflow their buffer are closed with a `slow_consumer` code.
- Partners may use gRPC server streaming: `Subscribe(SubscribeRequest) returns (stream Event)`.

### 12.5 Bulk and snapshots

- Daily snapshots and hourly checkpoints (§8.3), downloadable through signed URLs or read-only S3-compatible credentials per partner.
- `POST /v1/exports` with a DSL filter, `format` (Parquet or NDJSON + zstd) and `delivery` (signed URL or push to the partner's bucket).
- **Schema policy:** additive changes within a schema version; a breaking change publishes a new `schema_version` in parallel for at least 90 days ⚠️.

### 12.6 Ingest API (two-way)

Marketplaces without public order-book data can **push** it to Lochin instead of being scraped.

- **Endpoints:** `POST /v1/ingest/listings`, `/sales`, `/offers`, `/cancellations` (batches up to 1,000 events) and `POST /v1/ingest/state` for periodic full-state sync of active listings, which lets Lochin detect missed delistings by set difference.
- **Authentication:** partner OAuth2 plus request signing (HMAC over body and timestamp), a batch-level `Idempotency-Key` and a per-event `partner_event_id`.
- **Validation:** schema, item exists, plausible price and currency, timestamp skew, rate limits.
- **Trust and reconciliation:** events enter the log as `source = partner:<id>` with partner trust. A reported sale that no chain or Telegram ownership change confirms within a configured window is flagged `unconfirmed`; sustained mismatch triggers review.
- **Response:** `{accepted, rejected[], seq}`, so the partner can use `min_seq` for read-your-writes (§9.7).
- **Privacy:** partners may send a salted `beneficial_owner_hash` to enable "same owner" analytics without revealing identities. Plain identities are accepted only with explicit user-consent flags.
- **What the partner gets back:** the unified cross-venue view, the full-universe feeds, floors and analytics. Commercial terms in §22.

### 12.7 Mapping profiles

A declarative profile per partner reshapes Lochin's canonical output to the partner's conventions and lets the partner query with familiar names. It applies to the changefeed, webhooks, exports and a **compatibility query endpoint**.

```yaml
partner: example-market
version: 1
query_compat:                    # partner field names → Lochin filter fields
  collectionNames: collection    # display names resolved to collection ids
  modelNames: model
  backdropNames: backdrop
  symbolNames: pattern
  ordering: { Price: listing.price.usd }
  lowToHigh: { "true": asc, "false": desc }
response:
  rename:
    slug: giftId
    best_listing.price.gram.amount: price
  currency_basis: GRAM
events:
  include: [listing.*, sale.completed, offer.*]
  filter: { collection: { in: [example-gift] } }
```

The field names above mirror what unofficial third-party MRKT clients use; the real names are agreed with each partner.

### 12.8 Service levels

| Item | Target ⚠️ |
|---|---|
| API availability | 99.95% monthly |
| Changefeed lag, p95 | ≤ 5 s |
| Webhook delivery latency, p95 | ≤ 5 s from event |
| Ingest acknowledgement | ≤ 500 ms p95 |
| Support | status page, incident communications, partner on-call after launch |

### 12.9 Onboarding

1. Agreement, contacts, permitted uses.
2. Sandbox keys and synthetic data.
3. Choose modes (pull, changefeed, webhooks, stream, bulk, ingest).
4. Mapping profile.
5. Conformance suite: the partner runs our contract tests against their integration.
6. Shadow period (about 7 days): the partner compares Lochin feeds with their own.
7. Go-live checklist.
8. Partner dashboard: delivery success, lag, quota use.

### 12.10 Entitlements and leak resistance

Field-level entitlements per partner (for example whether owner fields are visible), contractual restrictions on redistribution, and seeded **canary records** in bulk data to trace leaks ⚠️ (legal review).

### 12.11 Commercial and licensing

Free public tier; paid Pro and Partner tiers; attribution requirements; redistribution rules; optional credits or revenue share for ingest contributors. Final model decided in §22.

---

## 13. Freshness and real-time delivery

### 13.1 Freshness targets

| Data class | Source | Target p95 ⚠️ | Mechanism |
|---|---|---|---|
| On-chain transfers and sales | TON | ≤ 5 s after finality | provider stream, or 2–3 s polling |
| Telegram P2P sales and offers (on-chain contracts) | TON | ≤ 5 s | decoded contract events |
| Partner-pushed listings and sales | Ingest | ≤ 2 s after receipt | ingest API |
| Telegram-market listing changes | MTProto | ≤ 15 s (top collections ≤ 5 s) | adaptive resale sweep |
| New mint detection | MTProto and chain | ≤ 30 s (≤ 10 s during release auctions) | `issued` change plus probing |
| Hot item ownership (off-chain) | MTProto | ≤ 60 s | priority refresh |
| Warm items | MTProto | ≤ 24 h | scheduler |
| Cold items | MTProto | ≤ 7 days | scheduler |
| Release auctions | MTProto subscription | ≤ 2 s | version polling plus push |
| Usernames and numbers (Fragment) | TON | ≤ 5 s | contract events |
| FX | Feeds | ≤ 2 s | ticks |
| Media for new listed items | Media pipeline | ≤ 10 s | P0 queue |
| Daily snapshot | Snapshotter | by 00:30 UTC | cron |

### 13.2 Real-time delivery architecture

- The realtime hub is a consumer group on the backbone. It keeps per-topic subscriber sets in memory and fans events out through per-connection ring buffers (default 1,000 events).
- **Slow consumers** are closed rather than allowed to hold memory.
- **Scale:** hubs are sharded by topic hash and connections are load-balanced with stickiness; cross-hub propagation uses NATS or Redis Streams. Target 100,000 concurrent connections ⚠️ (Go; on the order of 20–30 KB per connection).
- Saved-filter subscriptions reuse the matching engine of §9.9.

### 13.3 Freshness metadata

Every item or listing response carries `freshness` (§11.5); every field can carry `observed_at`; every response carries `Lochin-Index-Seq` and `Lochin-Index-Lag-Ms`. Clients can pass `max_age` to refuse stale answers.

### 13.4 Ordering and consistency semantics

- One global `seq`; per-entity ordering is guaranteed and checkable with `prev_seq`.
- Delivery is at-least-once everywhere; consumers dedupe by `event_id`.
- A `pending` chain event is superseded by a `final` event carrying `supersedes`.
- After an ingest write, `min_seq` provides read-your-writes (§9.7).

### 13.5 Freshness states

| State | Meaning |
|---|---|
| `fresh` | within the target for that data class |
| `delayed` | beyond target but within 5× |
| `stale` | beyond 5× target |
| `unavailable` | the source cannot currently provide this field |

Degraded-mode behavior per failure is described in §6.11.

---

## 14. Performance engineering

"Fastest in the market" is a measurable claim. This section turns it into budgets, mechanisms and checks.

### 14.1 Latency budgets (server side, p95)

**Filter search (target ≤ 60 ms)**

| Stage | Budget |
|---|---|
| Gateway: TLS, authentication, quota | 3 ms |
| Parse, canonicalize, cost estimate | 2 ms |
| Cache lookup (in-process, then Redis) | 2 ms |
| Index search: filter, facets, sort, top-K | 25 ms |
| Hydration: one batched Redis read | 8 ms |
| Serialization and compression | 5 ms |
| Internal network and queueing | 10 ms |
| Reserve | 5 ms |

**Item detail (target ≤ 25 ms):** gateway 3 + hydration 5 + compose 4 + serialize 3 + network 5 + reserve 5.

### 14.2 Caching layers

| Layer | What | TTL and invalidation |
|---|---|---|
| **L0 CDN** | Public GETs with canonical keys | `s-maxage` 1–5 s, `stale-while-revalidate`, `stale-if-error`; **surrogate-key purge** on events (collection, slug, venue); request coalescing; tiered cache |
| **L1 in-process** | Hot items, collections, facet-floor snapshots | 100–500 ms; versioned invalidation |
| **L2 Redis** | Pre-serialized item views, popular query results, rate-limit counters | 1–5 s for query results; event-driven refresh for items |
| **L3 stores** | Index, Postgres, ClickHouse | source of truth |

Targets ⚠️: CDN hit ratio ≥ 80% on public list endpoints; Redis hit ratio ≥ 95% on hydration.

### 14.3 Hot-path engineering rules

- **No N+1.** Hydrate in one batched call.
- **Pre-serialized views.** Store list and detail JSON fragments per item as ready-to-send bytes, so requests assemble rather than encode.
- **Allocation discipline.** Object pools and reuse on the hot path; tune the Go runtime (GC target, memory limit) or move the index to Rust if tail latency demands it.
- **Transport.** HTTP/2 and HTTP/3 at the edge; gRPC with Protobuf between services; keep-alives and connection pools.
- **Deadlines everywhere.** Propagate a request deadline across services; drop work whose deadline has passed.
- **Tail latency.** Hedged requests to a second replica after the p95 delay ⚠️.
- **Precompute.** Facet floors, collection stats, daily statistics, rarity ranks.
- **Write path.** Batched idempotent upserts guarded by `last_seq`; ClickHouse inserts in large batches (100,000–200,000 rows); per-collection partitions of work to avoid hot rows.

### 14.4 Capacity model ⚠️

| Dimension | Design capacity | Notes |
|---|---|---|
| API origin | 500 rps sustained, 5,000 rps burst | behind the CDN |
| Index queries | 2,000 rps per replica at p95 ≤ 60 ms | validated in Spike D |
| Ingest | 5,000 events per second | expected load is far lower; headroom is deliberate |
| Index mutations | 5,000 per second sustained | |
| WebSocket connections | 100,000 | |
| Event fan-out | 10,000 events per second × matching subscriptions | |
| Redis | 100,000 operations per second | |

### 14.5 Overload behavior

Priority order when saturated: Partner, Pro, Developer, Public. Brown-outs drop the most expensive features first (large facet sets for the Public tier), then serve stale cached responses with `freshness.state = delayed`, and only then shed load with `429` and `Retry-After`.

### 14.6 Regression control

Nightly benchmark runs enforce the latency budgets in CI. Continuous profiling (flame graphs) in production ⚠️, sampled query logs, and a slow-query dashboard keep regressions visible.

### 14.7 Cost control

Track cost per million requests and per rendered asset. Levers: CDN offload, media eviction (§10.7), ClickHouse TTLs and tiered storage, spot instances for render workers, and cost alerts per component.

---

## 15. Infrastructure and deployment

### 15.1 Environments

| Environment | Purpose |
|---|---|
| Development | `docker-compose` with fake Telegram and TON servers and recorded fixtures |
| Staging | Production-like at ≈ 10% scale; fed by replaying the raw lake; used for shadow runs |
| Production | Multi-AZ, single region at launch |
| Partner sandbox | Isolated, synthetic data, same API surface |

### 15.2 Reference footprint ⚠️ (starting point, adjusted after Phase 0)

| Component | MVP → v1 |
|---|---|
| API and query services | 3 × (4 vCPU, 8 GB) |
| Index service | MVP: Typesense 2 × (8 vCPU, 32 GB). v1: Hot Index, 2–3 replicas × (8 vCPU, 32 GB) |
| PostgreSQL | Primary plus 1 replica (8 vCPU, 32 GB, 500 GB–1 TB NVMe) |
| ClickHouse | MVP: 1 node (16 vCPU, 64 GB, 2 TB NVMe). v1: 2 replicated nodes |
| Redpanda | 3 × (4 vCPU, 16 GB, 500 GB NVMe) |
| Redis | 2 × (4 vCPU, 16 GB) |
| Ingest workers | `tg-ingest` 4–8 pods (2 vCPU, 4 GB); `ton-ingest` 2–4 pods; connectors 2 |
| Media renderers | Autoscaled 4–64 vCPU on spot capacity; 2–5 TB object storage initially |
| Edge | CDN, WAF and DDoS protection; S3-compatible object storage |

### 15.3 Deployment

- Managed Kubernetes (or Nomad), Helm or Kustomize, GitOps (Argo CD).
- **Progressive delivery:** canary 5% → 25% → 100% with automated SLO checks and automatic rollback.
- Feature flags for risky changes. Database migrations follow expand/contract so deployments are zero-downtime.
- Signed container images, an SBOM per build, dependency scanning.

### 15.4 High availability and regions

- v1: single region, multi-AZ; global reach through the CDN.
- PostgreSQL streaming replication with point-in-time recovery; ClickHouse replicated tables; Redpanda rack-aware placement.
- v1.5 ⚠️: a warm second region (API and index consuming the same log through mirroring) for regional failover.

### 15.5 Backup and disaster recovery

| Item | Target |
|---|---|
| Event log RPO | ≤ 1 minute |
| State stores | Rebuildable from snapshots plus replay (§8.6) |
| RTO | ≤ 30 minutes through runbooks |
| Backups | Postgres base backup daily plus WAL; ClickHouse backups to object storage; snapshots are immutable with object-lock |
| Drills | Quarterly disaster-recovery exercise |

### 15.6 Infrastructure as code, secrets, network

Terraform for everything. Secrets in a KMS-backed vault; Telegram sessions encrypted and mounted by a sidecar. Least-privilege IAM. Private subnets for stores; ingest egress through fixed NAT addresses so each session keeps a stable IP (§6.2.2).

### 15.7 Scaling triggers

Add capacity when CPU stays above 60%, p95 reaches 80% of its budget, memory exceeds 70%, or backbone consumer lag exceeds 5 s. The plan is: add a replica; then shard (index) or partition (projectors).

---

## 16. Security, privacy and compliance

### 16.1 Rules and their design consequences

| Rule or constraint | Source | Design consequence |
|---|---|---|
| Telegram's API Terms prohibit using data obtained from the Telegram platform to train, fine-tune or develop AI or machine-learning models | Telegram API Terms ✅ | **No ML on Telegram-sourced data.** Valuation and scoring are deterministic or statistical (§7.4). If ML is ever wanted: train only on blockchain-sourced data and obtain legal sign-off. |
| Telegram restricts scraping under its content-licensing and AI-scraping terms | Telegram terms ✅ | Official methods and chain data first. Public pages only for sampled verification and media fallback, rate-limited. No bulk HTML crawling, except the rate-limited Fragment username and number pages (§6.6, ADR 0043), which risk being blocked. |
| The app name must not contain "Telegram" unless prefixed "Unofficial"; no Telegram logo as the app icon | Telegram API Terms ✅ (re-check wording before launch) | Brand rule (§22). Present Lochin as an independent service. |
| In April 2025 Telegram blocked bots that exposed who gifted what to whom | SecurityLab report ✅ | Original sender, recipient and message are **never stored in the public schema**; identities of Telegram bidders are never exposed (the public TON wallets on Fragment's pages are the one exception, §6.6); owners are shown only where Telegram or the chain makes them public. |
| User-session hygiene | API norms | Dedicated accounts, stable IPs, no spam, respect flood waits, no mass account creation, quarantine on ban signals (§6.2.2). |
| Venue terms and unofficial APIs | Venue terms | No extracted tokens or unofficial endpoints in production; partner agreements only (§6.4). |
| Artwork intellectual property | Telegram and issuers | Hotlink or mirror modes, takedown process, `media.credit` (§10.9). |
| Financial disclaimer | General | "Information only, not financial advice"; estimates are labeled; no recommendations. |
| Privacy law | Applicable law | Data minimization, crypto-shredding of peer identifiers (§8.8), opt-out and takedown within 30 days ⚠️, privacy policy, impact assessment, legal review before launch. |

### 16.2 Threat model summary

| Threat | Mitigation |
|---|---|
| Telegram session theft | Encrypted at rest with KMS, sidecar mounting, no human access, rotation, egress allow-list |
| API key leakage | Keys hashed at rest, scoped, rotatable, anomaly detection, per-key quotas |
| Webhook SSRF | HTTPS only, private ranges denied, DNS pinning, timeouts (§12.3) |
| Query abuse or injection | Typed DSL (no raw SQL), complexity limits, cost estimator, timeouts |
| Data poisoning through partner ingest | Signatures, validation, reconciliation against chain and Telegram, trust levels, per-partner kill switch |
| Scraping and redistribution of the public API | WAF and bot management, quotas, cost-based limits, canary records |
| DDoS | CDN, rate limiting, autoscaling, load shedding (§14.5) |
| Supply-chain compromise | Pinned dependencies, SBOM, signed images, scanning |
| Snapshot tampering | Signed manifests, hash chain, object-lock |
| Insider misuse | Least privilege, audit logs, break-glass procedure |

### 16.3 Application security

TLS 1.3 and HSTS; strict CORS; security headers; input validation and output encoding; SAST, DAST and secret scanning in CI; an external penetration test before launch; a bug-bounty program afterwards.

### 16.4 Privacy by design

A data inventory lists exactly what is stored: public chain data and publicly visible Telegram data. Fields excluded by default are listed in §3.3 and §16.1. API logs truncate IP addresses; analytics are anonymized; no tracking cookies for API consumers. A data-subject-request process covers access, opt-out and removal.

### 16.5 Legal checklist before launch

1. Review of Telegram's API Terms and Terms of Service, including content-licensing and AI-scraping terms.
2. Venue agreements for every partner feed.
3. Privacy policy, terms of service, impact assessment.
4. Brand and trademark clearance (§22).
5. Media licensing position (§10.9).
6. Open-source license audit.
7. Financial-promotion and disclaimer review.

---

## 17. Observability and data quality

### 17.1 Metrics

| Area | Metrics |
|---|---|
| Sources | Freshness lag (p50, p95, p99), request rate, error rate, flood-wait seconds, session health, queue depth |
| Pipeline | Consumer lag per projector, projector errors, event-to-index lag, dead-letter size |
| Serving | rps, latency histograms per endpoint class, errors, cache hit ratios (CDN, L1, L2), query-cost histogram, rejected queries |
| Index | Memory, mutation rate, epoch lag, replica lag, compaction time |
| Media | Queue depth, render time per format, failure rate, stale-media count, bytes served |
| Partners | Webhook success and latency, dead-letters, changefeed lag per partner, ingest rejects |
| Memory | Snapshot duration, publication time, verification status |
| Business | Coverage ratio, mismatch rate, active keys, requests by tier |

### 17.2 Logs and traces

Structured JSON logs. OpenTelemetry traces end to end, with the **event id as a trace attribute**, so one trace follows an event from source to API ("event journey"). Metric exemplars link to traces. Sampling keeps all errors and slow requests.

### 17.3 Dashboards

SLO overview · Source health · Pipeline · Serving · Index · Media · Partners · Memory · Data quality · Cost.

### 17.4 Alerts

| Alert | Condition |
|---|---|
| SLO burn rate | Multi-window error-budget burn (fast and slow) |
| Chain freshness | Chain → API p95 > 15 s for 5 minutes → page |
| Coverage | `gap_count > 0` for 15 minutes → ticket; `mismatch_rate > 0.05%` → page |
| Snapshot | Not published by 00:45 UTC, or manifest verification fails → page |
| Flood-wait storm | Flood-wait ratio above threshold → warn; session quarantined → ticket |
| Media | Stale-media backlog above threshold for listed items → warn |
| Security | Auth anomalies, key abuse, unusual egress → page |

Each alert links to a runbook.

### 17.5 Data-quality checks

| Dimension | Checks |
|---|---|
| Completeness | Coverage ratio; gap count; `num` continuity per collection |
| Uniqueness | Duplicate slugs or addresses; duplicate sales for one transaction |
| Validity | Price > 0; known currency; attribute references exist; no timestamps in the future; slug format |
| Consistency | Chain vs Telegram owner divergence rate; listings by non-owners; sales without an ownership change; index vs ClickHouse floors |
| Timeliness | Freshness per data class (§13.1) |
| Outliers | Price jumps beyond a robust threshold; suspected wash trades flagged `suspect_wash` (flagged, not removed); FX anomalies |
| Reconciliation | Daily sample vs source; weekly totals vs Sales Tracker; daily chain vs index counts |

Results are written to a `dq_results` table, shown on a dashboard and wired to alerts.

### 17.6 Runbooks

Telegram flood storm · session ban · schema drift · TON provider failover · partner outage · index replica loss and rebuild · snapshot failure · media backlog · cache purge · CDN incident · DDoS · key compromise · data-correction replay.

---

## 18. Testing and benchmarking

### 18.1 Test layers

Unit · property-based (derived fields; filter engine against a brute-force reference) · contract (Telegram schema, TON decoders with recorded fixtures, partner conformance suite) · integration (compose stack with fake Telegram and TON servers) · end-to-end canary events · load and soak · chaos · security · data-quality checks in production.

### 18.2 Schema-drift detection

A nightly job fetches the Telegram schema pages for the constructors Lochin uses (Appendix C) and diffs them against a pinned copy. A change opens a pull request automatically; changes to used constructors fail the build. At runtime unknown optional fields are tolerated; unknown **required** fields quarantine the payload and alert.

### 18.3 Replay testing

Replay 24 hours of raw-lake payloads through the pipeline in staging and diff the resulting state row by row against production. This runs on every parser or normalizer change.

### 18.4 Filter-engine verification

A random DSL generator produces queries; results, counts and floors are compared with a brute-force reference on a 1 M-item dataset. The same generator fuzzes the cost estimator and the limits.

### 18.5 Load and soak

k6 or vegeta scenarios follow §9.10. A 24-hour soak test, plus spike tests: a release-auction burst (≈ 200 mints per second), a 10× WebSocket connection storm, and a cache-purge storm. Results gate performance budgets in CI.

### 18.6 Chaos and game days

Kill an index replica; partition a Redpanda broker; simulate a TON provider outage; inject a Telegram flood storm (mock returns `FLOOD_WAIT`); Redis eviction storm; disk-full; clock skew. Quarterly game days.

### 18.7 Canary and shadow

Mirror production traffic to the new version and compare responses; roll out progressively with automatic rollback on SLO regression.

### 18.8 Golden datasets

A 200-item media golden set (§10.12); a 10,000-item JSON golden set for API responses; deterministic fixtures for the sandbox.

---

## 19. Product surfaces

### 19.1 Web app

- **Server-side rendered** (SEO and shareable links). Pages: home (live feed, top movers), collection (facet sidebar with counts and floors, grid), item (animation, attributes with rarity percentages, owner, event timeline, price chart, listings across venues with fee-adjusted best price), owner and portfolio, username and number explorers, release auctions, history explorer (time travel), API docs.
- **Experience principles:** filtering feels instant (results under ~100 ms); the full filter state lives in the URL; cursor-based infinite scroll with virtualized grids; animation on hover or in view; a compare tool (up to 4 items); keyboard shortcuts; dark mode; mobile-first; localization (English, Russian, Uzbek and more); accessibility to WCAG AA including reduced motion.

### 19.2 Telegram Mini App and bot

The same surface as a Mini App, deep-linked from the bot. Bot inline mode returns posters for queries such as a collection plus model name; alerts are delivered by the bot; commands such as `/floor`, `/item`, `/watch`, `/portfolio`.

### 19.3 Developer portal

Documentation, playground, key management, usage dashboard, webhook console, changelog, status.

### 19.4 Partner console

Usage and quotas, delivery logs and replay, mapping-profile editor, ingest monitoring, SLA reports.

### 19.5 Transparency pages

Public `/coverage` (live proof of completeness), `/status`, and `/methodology` (how data is collected, de-duplication rules, valuation methods). Transparency is part of the trust goal (G8).

### 19.6 Not in v1

Trade execution and wallets.

---

## 20. Roadmap and milestones

Durations assume a team of about five (§20.3). Phase 0 numbers replace every ⚠️ estimate before the next phase begins.

### 20.1 Phases

| Phase | Weeks | Theme | Exit criteria |
|---|---|---|---|
| **0. Foundations and spikes** | 0–1 | Prove the risky assumptions | Measured numbers replace estimates in §6.10, §9.6, §10.7, §15.2; go/no-go on Typesense versus custom index; venue integration routes listed |
| **1. MVP** | 1–3 | A usable public alpha | Top-5 collections at 100% coverage; filter p95 ≤ 100 ms at 50 rps; a new developer makes a first call in under 5 minutes |
| **2. Completeness and Memory** | 3–6 | Prove "everything" and "never lost" | Coverage 100% (or each gap explained); snapshot job green for 14 consecutive days; rebuild-from-snapshot and replay tests pass |
| **3. Speed, media and partners** | 6–9 | Be the fastest; ship animations; open to partners | NFR-01 to NFR-03 met at 2× target load; media SLOs met; partner pilot in shadow mode agrees ≥ 99.9% on listings and sales; webhook delivery ≥ 99.9% |
| **4. Hardening and launch** | 9–12 | Production-grade v1 | SLO dashboards green for 14 days; penetration test with zero critical findings; runbooks complete; legal checklist (§16.5) done |

### 20.2 Phase detail

**Phase 0 — Foundations and spikes (week 0–1)**

- Repository, CI/CD, environments (compose, staging skeleton), infrastructure-as-code baseline.
- Telegram API credentials, one dedicated Telegram account/session under the current approved budget, TonAPI and Toncenter keys. Secure persistent session custody remains required before persistence; three additional accounts are not required.
- **Spike A — Telegram budget.** Accept the recorded single-account baseline across `getStarGifts`, `getResaleStarGifts`, `getUniqueStarGift` and value info for current Phase 0 planning. Fix the available session count at one and distinguish the configured 1-rps cap from observed throughput and unknown safe capacity. Higher-rate/repeated trials and multi-account/per-IP comparisons are follow-up capacity work, not blockers for accepting this baseline. This scope acceptance does not certify production capacity or remove session-security requirements.
- **Spike B — TON.** Decode gift transfers, Getgems sale and auction contracts, Fragment telemint contracts and Telegram's P2P contracts (code hashes, ABIs); compare providers on latency and limits; confirm the NFT-name-to-slug mapping; **measure the on-chain share of gifts**.
- **Spike C — Media.** Establish what the upstream files contain; render one gift end to end (backdrop, pattern, model → animated WebP and WebM); choose the renderer; measure per-item cost.
- **Spike D — Filter engine.** Benchmark Typesense, a bitmap prototype and ClickHouse on 12 M documents.
- **Spike E — Compliance.** Start the review of Telegram terms, choose a brand, open the media-licensing question.
- **Spike F — Competitive teardown.** Compare Lochin's planned API with Gift Asset's public Swagger documentation on coverage, filters, freshness and media; adjust positioning and priorities.
- Architecture decision records for §22.

**Phase 1 — MVP (weeks 1–3)**

- Catalog and attributes for all 125 collections; items for the top 20 collections.
- Telegram listings and floors; TON transfers for gifts; usernames and numbers read-only.
- Postgres, ClickHouse, Typesense behind the Index Service interface; event backbone; first projectors.
- REST API v1: collections, items, search with facets, listings, floors, coverage; API keys and rate limiting v0.
- Media v0: mirrored posters and Lottie/TGS.
- Web app v0 (collection and item pages with facets). Daily statistics snapshot v0.

**Phase 2 — Completeness and Memory (weeks 3–6)**

- Full backfill of all 125 collections (TON bulk → resale lists → gap enumeration).
- Completeness engine, public `/v1/coverage`, dashboards.
- ClickHouse event log, raw lake, projector versioning with shadow runs, replay tooling.
- Daily full snapshots with signed manifests; `/v1/snapshots`; time-travel (`as_of`).
- Release-auction module; usernames and numbers complete (state, auctions, history).
- Changefeed and webhooks; API tiers; basic saved filters.

**Phase 3 — Speed, media and partners (weeks 6–9)**

- Hot Index (if the gate failed) or a tuned Typesense; precomputed facet floors; WebSocket and SSE streaming; alert engine.
- Media render farm (animated WebP, WebM, MP4; several sizes), change detection, versioning, `media.updated`.
- Partner ingest API v1, mapping profiles, bulk exports, partner console v0.
- Getgems connector, Telegram P2P contract decoding, Fragment on-chain data.
- First partner pilot (MRKT-style) in shadow mode. SDKs and documentation portal.

**Phase 4 — Hardening and launch (weeks 9–12)**

- Load tests to 10× target; chaos game day; disaster-recovery drill.
- Security review and penetration test; privacy and legal sign-off.
- Status page, tiers and billing, Mini App and bot, partner onboarding automation, launch plan.

### 20.3 Team ⚠️

| Role | FTE | Focus |
|---|---|---|
| Tech lead, backend | 1 | Architecture, API, index service |
| Data and integration engineers | 2 | Telegram and TON ingestion, projectors, ClickHouse, snapshots |
| SRE and platform | 0.5 → 1 | Infrastructure, observability, deployments |
| Frontend | 1 | Web app, Mini App, documentation portal |
| Product and design | 0.5 | UX, partner relations, methodology pages |
| Legal and compliance (advisor) | as needed | §16.5 |

With only three engineers, expect Phases 2–4 to take about 50% longer. Work is ordered P0 → P1 → P2 (§4).

### 20.4 Definition of done (every feature)

Unit and contract tests · OpenAPI or AsyncAPI updated · metrics, alerts and a dashboard · runbook entry · security checklist · performance-budget check · feature flag · data-quality checks.

### 20.5 Scope levers if time is short

Reduce username and number history depth · ship WebP and Lottie first, add WebM and MP4 later · stay on Typesense if the gate passes · defer the Mini App and bot · keep time travel at item level only · defer mapping-profile automation.

---

## 21. Risk register

L = likelihood, I = impact (Low, Medium, High).

| ID | Risk | L | I | Mitigation | Early signal |
|---|---|---|---|---|---|
| R1 | Telegram restricts or bans sessions, or tightens API or terms | M | H | Chain-first; official methods only; session hygiene; minimal personal data; formal outreach; several independent data paths | Rising auth errors; terms or API changes |
| R2 | Flood-wait budget too low for target freshness | M | H | List endpoints, conditional hashes and chain events carry the hot path; adaptive scheduler; more sessions within terms; partner ingest | Flood-wait ratio above 10%; P1 staleness growing |
| R3 | Telegram schema changes break parsing | H | M | Drift detection; quarantine; feature flags; raw-lake replay | Nightly diff pull requests; parse-error spikes |
| R4 | Venues will not share data or have no official API | M | H | Ingest value proposition; chain-derived signals; start with venues that have official APIs; never use unofficial tokens | No partner replies by week 6 |
| R5 | Media licensing problem | M | M | Confirm terms; hotlink mode; component-based rendering; takedown process | Legal feedback; takedown notice |
| R6 | TON provider limits or outage | M | M | Two providers; own node at the gates in §6.3.5; backpressure | 429 rate; latency |
| R7 | Custom index late or complex | M | M | Interface first; Typesense baseline; benchmark gate | Spike D results; prototype slippage |
| R8 | Data-quality errors (wash trades, duplicate sales, FX glitches) | H | M | Data-quality checks; de-duplication; outlier flags; reconciliation | Mismatch rate; user reports |
| R9 | Privacy or regulatory complaint | L | H | Privacy by design; opt-out; crypto-shredding; legal review | Data-subject-request volume; Telegram feedback |
| R10 | Cost overrun (media storage, ClickHouse, egress) | M | M | Lazy rendering; low-egress object storage; TTLs; cost alerts | Cost per million requests trending up |
| R11 | Knowledge concentrated in one person | M | M | Decision records, documentation, pairing, runbooks | Bus-factor review |
| R12 | Market shifts: new asset types, auction mechanics, venue consolidation | H | L | Extensible asset registry; modular connectors | Telegram announcements; schema diffs |
| R13 | Overpromising "100%" | M | M | Define coverage as known ÷ issued; publish methodology; explain gaps | Stakeholder expectations |
| R14 | On-chain share lower than expected, so chain-first under-delivers | M | M | Spike B measures it; shift budget toward Telegram polling; partner ingest | On-chain share metric |

---

## 22. Decisions and open questions

### 22.1 Decision log

| ID | Decision | Default | Decide by |
|---|---|---|---|
| D1 | Service language | Go; Rust for the index only if needed | Week 1 |
| D2 | MVP filter engine | Typesense behind the Index Service interface; gate at Spike D | Week 1 |
| D3 | Event backbone | Redpanda | Week 1 |
| D4 | TON data access | TonAPI and Toncenter, then own node at the gates | Week 1 |
| D5 | Hosting | Managed cloud plus CDN; revisit bare metal on cost | Week 1 |
| D6 | API style | REST, WebSocket and SSE, webhooks, gRPC for partners; no GraphQL in v1 | Week 1 |
| D7 | Canonical currencies | `GRAM` (alias `TON`), `STARS`, derived `USD` | Week 1 |
| D8 | Brand, domain, legal entity | **Brand decided: Lochin.** Pending: domain, Telegram username, GitHub, npm and PyPI names, trademark search, legal entity | Week 2 |
| D9 | Monetization | Free public tier; paid Pro and Partner; optional contributor credits | Week 8 |
| D10 | Relationship with Telegram | Seek formal acknowledgement or partnership; start early | Week 2, ongoing |
| D11 | Media default mode | Hotlink until licensing is clear; mirror the hot set after confirmation | Week 3 |
| D12 | Owner display policy | Show only publicly visible owners; opt-out supported | Week 3 |

### 22.2 Open questions

1. Which venues and partners come first, and who owns each relationship?
2. What share of gifts is on-chain today, and how fast is it growing after 2026-11-26? (Spike B)
3. What are the exact ABIs and code hashes of Telegram's P2P sale and offer contracts? (Spike B)
4. What are Telegram's flood limits per method, and do they apply per account or per IP? (Follow-up capacity work beyond the accepted single-account Spike A baseline.)
5. How many decimals does the Gram unit use after the rename?
6. Which Stars → USD reference rate should be used?
7. Which layers do the upstream CDN files contain, and under what terms may they be reused? (Spike C)
8. Which owner fields may be exposed publicly, and which to partners under entitlements?
9. What SLA commitments and support model do we offer partners?
10. What retention periods for the raw lake and logs satisfy privacy obligations?
11. Are daily snapshots published openly or only to partners?
12. How are suspected wash trades treated in public statistics: flagged or excluded?
13. How does our planned API compare with Gift Asset's on coverage, freshness, filters and media? (Spike F)

---

## Appendix A. API examples

All values are illustrative. Hashes and tokens are shortened. Domains use the reserved `.example` suffix.

### A.1 Item — `GET /v1/items/ExampleGift-1234`

```json
{
  "asset_type": "gift",
  "slug": "ExampleGift-1234",
  "id": 8123456,
  "num": 1234,
  "collection": { "id": "example-gift", "gift_id": "5000000000000000001", "title": "Example Gift", "issued": 2861 },
  "attributes": {
    "model":    { "id": 4411, "name": "Alpha",    "rarity": { "permille": 15, "tier": null }, "empirical_permille": 14.6 },
    "pattern":  { "id": 4912, "name": "Orbit",    "rarity": { "permille": 25, "tier": null }, "empirical_permille": 24.1 },
    "backdrop": { "id": 77,   "name": "Charcoal", "rarity": { "permille": 20, "tier": null }, "empirical_permille": 19.8,
                  "colors": { "center": "#2c2c2c", "edge": "#0b0b0b", "pattern": "#4a4a4a", "text": "#ffffff" } }
  },
  "owner": { "kind": "telegram_peer", "peer_id": "100000001", "name": "Example Owner", "wallet": null, "hosted_on": null, "visibility": "public_gift_page" },
  "custody": "telegram",
  "state": "in_telegram",
  "nft_address": null,
  "flags": { "on_chain": false, "hosted": false, "crafted": false, "burned": false, "craftable": true, "has_theme": false, "offers_enabled": true },
  "best_listing": {
    "market": "mrkt",
    "price": { "currency": "GRAM", "amount": "1250.000000000", "usd": "1190.750000" },
    "listed_at": "2026-12-01T06:12:09.114Z",
    "price_changed_at": "2026-12-01T07:31:44.500Z",
    "freshness": { "state": "fresh", "age_ms": 1800 }
  },
  "listings": [
    { "market": "mrkt",     "price": { "currency": "GRAM",  "amount": "1250.000000000", "usd": "1190.750000" } },
    { "market": "telegram", "price": { "currency": "STARS", "amount": "140000",         "usd": "1820.000000" } }
  ],
  "offers": { "top_item": { "market": "telegram", "amount": { "currency": "GRAM", "amount": "1100.000000000" }, "expires_at": "2026-12-02T07:00:00Z" } },
  "last_sale": { "market": "portals", "price": { "currency": "GRAM", "amount": "1180.000000000", "usd": "1125.400000" }, "at": "2026-11-28T14:02:51Z" },
  "value": {
    "telegram_estimate": { "usd": "1700.00", "is_average": false },
    "lochin_estimate":    { "usd": "1650.00", "method": "comps_v1", "confidence": 0.7 }
  },
  "derived": { "num_digits": 4, "num_class": [], "rarity_score": 12.9, "rarity_rank": 112, "price_vs_floor": 1.12, "price_vs_model_floor": 1.04, "deal_score": 0.04, "is_floor": false, "is_model_floor": false },
  "media": {
    "status": "ready",
    "version": 3,
    "updated_at": "2026-12-01T05:11:42Z",
    "credit": "Gift artwork © Telegram and issuers",
    "poster": { "url": "https://media.lochin.example/m/ab/ab12cd34ef56/poster-256.webp", "w": 256, "h": 256, "bytes": 14210 },
    "animated": {
      "webp": { "url": "https://media.lochin.example/m/ab/ab12cd34ef56/anim-256.webp", "bytes": 182044, "fps": 30, "duration_ms": 2700 },
      "webm": { "url": "https://media.lochin.example/m/ab/ab12cd34ef56/anim-256.webm", "bytes": 96311, "alpha": true },
      "mp4":  { "url": "https://media.lochin.example/m/ab/ab12cd34ef56/anim-256.mp4",  "bytes": 88123, "alpha": false }
    },
    "lottie": {
      "json": { "url": "https://media.lochin.example/m/cd/cd56ef78ab12/model.lottie.json", "bytes": 61244 },
      "tgs":  { "url": "https://media.lochin.example/m/cd/cd56ef78ab12/model.tgs",         "bytes": 21980 }
    },
    "components": {
      "model":    { "tgs": "https://media.lochin.example/c/model/4411.tgs",   "sha256": "9f86d081…" },
      "pattern":  { "tgs": "https://media.lochin.example/c/pattern/4912.tgs", "sha256": "2c26b46b…" },
      "backdrop": { "center": "#2c2c2c", "edge": "#0b0b0b", "pattern": "#4a4a4a", "text": "#ffffff" }
    },
    "compose": { "layers": ["backdrop_radial", "pattern_tiled", "model_lottie"], "recipe_version": 1 },
    "alias": "https://media.lochin.example/g/ExampleGift-1234/latest/anim-256.webp"
  },
  "freshness": {
    "state": "fresh",
    "fields": {
      "owner":   { "source": "telegram",     "age_ms": 41000 },
      "listing": { "source": "partner:mrkt", "age_ms": 1800 }
    }
  },
  "seq": 91233211,
  "updated_at": "2026-12-01T07:31:44.700Z"
}
```

### A.2 Search with facets — response of `POST /v1/items:search`

```json
{
  "total": 1842,
  "items": [
    {
      "slug": "ExampleGift-1234",
      "num": 1234,
      "attributes": { "model": "Alpha", "pattern": "Orbit", "backdrop": "Charcoal" },
      "best_listing": { "market": "mrkt", "price": { "currency": "GRAM", "amount": "1250.000000000", "usd": "1190.750000" } },
      "media": {
        "poster":   { "url": "https://media.lochin.example/m/ab/ab12cd34ef56/poster-256.webp" },
        "animated": { "webp": { "url": "https://media.lochin.example/m/ab/ab12cd34ef56/anim-256.webp" } }
      }
    }
  ],
  "facets": {
    "model": { "values": [
      { "value": "Alpha", "count": 311, "listed": 40, "floor": { "usd": "812.300000" }, "selected": true },
      { "value": "Bravo", "count": 275, "listed": 33, "floor": { "usd": "790.000000" }, "selected": true },
      { "value": "Delta", "count": 301, "listed": 28, "floor": { "usd": "655.500000" }, "selected": false }
    ]},
    "listing.market": { "values": [
      { "value": "mrkt", "count": 17, "floor": { "usd": "812.300000" } }
    ]}
  },
  "next_cursor": "eyJzIjoxMTkwNzUwMDAwLCJpIjo4MTIzNDU2fQ",
  "index_seq": 91233211,
  "lag_ms": 120
}
```

### A.3 Changefeed — `GET /v1/changes?cursor=…`

```json
{
  "events": [
    {
      "seq": 91233212,
      "prev_seq": 91233190,
      "event_id": "5d41402abc4b2a76b9719d911017c592",
      "event_type": "listing.price_changed",
      "asset_type": "gift",
      "event_time": "2026-12-01T07:32:10.221Z",
      "source": "telegram",
      "finality": "final",
      "slug": "ExampleGift-1234",
      "payload": {
        "market": "telegram",
        "old": { "currency": "STARS", "amount": "150000" },
        "new": { "currency": "STARS", "amount": "140000" }
      }
    }
  ],
  "next_cursor": "c2VxOjkxMjMzMjEy",
  "has_more": true,
  "lag_ms": 640
}
```

### A.4 Webhook delivery and verification

```
POST /hooks/lochin HTTP/1.1
Content-Type: application/json
Lochin-Delivery-Id: dlv_0001
Lochin-Attempt: 1
Lochin-Signature: t=1764574330,v1=9a1f…c0de

[ { "seq": 91233212, "event_type": "listing.price_changed", "slug": "ExampleGift-1234", "payload": { … } } ]
```

```python
import hmac, hashlib, time

def verify(secret: bytes, header: str, body: bytes, tolerance: int = 300) -> bool:
    parts = dict(p.split("=", 1) for p in header.split(","))
    t, v1 = parts["t"], parts["v1"]
    if abs(time.time() - int(t)) > tolerance:
        return False
    expected = hmac.new(secret, t.encode() + b"." + body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(expected, v1)
```

### A.5 Snapshot manifest — `GET /v1/snapshots/2026-11-30`

```json
{
  "schema_version": 1,
  "date": "2026-11-30",
  "seq_cut": 91012345,
  "created_at": "2026-12-01T00:21:07Z",
  "datasets": [
    {
      "name": "items_state",
      "format": "parquet+zstd",
      "rows": 12071234,
      "files": [
        { "path": "items_state/gift_id=5000000000000000001/part-0000.parquet", "bytes": 52428800, "sha256": "e3b0c442…" }
      ]
    },
    {
      "name": "stats_daily",
      "format": "parquet+zstd",
      "rows": 483920,
      "files": [
        { "path": "stats_daily/part-0000.parquet", "bytes": 9437184, "sha256": "9f86d081…" }
      ]
    }
  ],
  "merkle_root": "7d865e95…",
  "previous_manifest_sha256": "2c26b46b…",
  "signature": { "alg": "Ed25519", "key_id": "lochin-snap-2026-1", "value": "MEUCIQ…" }
}
```

### A.6 Partner ingest — `POST /v1/ingest/listings`

Request headers: `Idempotency-Key`, `X-Lochin-Signature: t=…,v1=…`.

```json
{
  "partner_batch_id": "b-20261201-0001",
  "events": [
    {
      "partner_event_id": "evt-98123",
      "type": "listing.created",
      "slug": "ExampleGift-1234",
      "price": { "currency": "GRAM", "amount": "1250.000000000" },
      "listed_at": "2026-12-01T06:12:09Z",
      "seller": { "beneficial_owner_hash": "sha256:salted-9c1b…" }
    },
    {
      "partner_event_id": "evt-98124",
      "type": "listing.price_changed",
      "slug": "ExampleGift-77",
      "price": { "currency": "GRAM", "amount": "300.000000000" },
      "changed_at": "2026-12-01T06:12:11Z"
    }
  ]
}
```

Response:

```json
{ "accepted": 2, "rejected": [], "seq": 91233300 }
```

### A.7 Coverage — `GET /v1/coverage`

```json
{
  "as_of": "2026-12-01T07:40:00Z",
  "totals": { "collections": 125, "issued": 12071234, "known": 12071234, "coverage_ratio": 1.0, "gap_count": 0 },
  "collections": [
    {
      "id": "example-gift",
      "issued": 2861,
      "known": 2861,
      "coverage_ratio": 1.0,
      "gap_count": 0,
      "oldest_gap_age_s": null,
      "mismatch_rate": 0.00004,
      "last_full_reconcile_at": "2026-12-01T03:00:00Z"
    }
  ]
}
```

---

## Appendix B. Redis key schema

| Key pattern | Type | TTL | Purpose |
|---|---|---|---|
| `item:v:{item_id}` | string (pre-serialized detail view) | none; event-driven refresh | Detail hydration |
| `item:l:{item_id}` | string (pre-serialized list view) | none; event-driven refresh | List hydration |
| `slug:{slug}` | string (`item_id`) | none | Slug lookup |
| `q:{hash}` | string (query result) | 1–5 s | Popular query cache |
| `coll:{gift_id}:stats` | hash | 5 s | Collection statistics |
| `facetfloor:{gift_id}:{kind}:{attr_id}` | hash (venue → floor) | event-driven | Precomputed floors |
| `rl:{key_id}:{window}` | counter | window | Rate limiting |
| `cost:{key_id}:{window}` | counter | window | Cost-based limiting |
| `idem:{key}` | string | 24 h | Idempotency |
| `seen:evt:{event_id}` | string | 24 h | Ingestion de-duplication |
| `fx:gram_usd` | hash | 10 s | Latest FX tick |
| `ws:sub:{topic}` | set or stream | ephemeral | Real-time fan-out |
| `lock:{job}` | string | lease | Scheduler leadership and job locks |

---

## Appendix C. Telegram schema watchlist

The nightly drift job (§18.2) pins and diffs these. Field lists are the subset Lochin depends on; confirm against the current layer.

| Type or method | Used for | Fields Lochin depends on |
|---|---|---|
| `StarGift` | Catalog | `id`, supply and availability fields, resale count and minimum price, upgrade price, auction flags, sticker document |
| `starGiftUnique` ✅ | Item detail | `id`, `gift_id`, `title`, `slug`, `num`, `owner_id`, `owner_name`, `owner_address`, `attributes`, `availability_issued`, `availability_total`, `gift_address`, `resell_amount`, `released_by`, `value_amount` with currency and USD amount, `theme_peer`, `peer_color`, `host_id`, `offer_min_stars`, crafting and burn flags |
| `StarGiftAttributeModel`, `…Pattern`, `…Backdrop` ✅ | Attributes | `name`, `document` (model, pattern), `backdrop_id` and four colors (backdrop), `rarity`, crafted flag |
| `StarGiftAttributeOriginalDetails` ✅ | **Not stored** (§16) | sender, recipient, date, message |
| `StarGiftAttributeRarity` ✅ | Rarity | exact permille, or tier: uncommon, rare, epic, legendary |
| `payments.resaleStarGifts` ✅ | Listings | `gifts`, `attributes`, `attributes_hash`, per-attribute counters, `next_offset` |
| `payments.uniqueStarGiftValueInfo` ✅ | Telegram-side value and floor | value, initial and last sale, floor price, average price, listed counts (Telegram and Fragment) |
| `payments.starGiftAuctionState` ✅ | Release auctions | `version`, rounds, bid levels, gifts left, last gift number, next round time |
| `fragment.collectibleInfo` ✅ | Usernames and numbers | purchase date, amount and currency, crypto amount, URL |
| `Document` | Component media | `id`, `access_hash`, `file_reference`, `dc_id`, `mime_type`, `size`, attributes |

---

## Appendix D. Repository layout

```
lochin/
├── api/                      # OpenAPI, AsyncAPI, JSON Schemas, protobuf
├── services/
│   ├── tg-ingest/            # MTProto session pool, polling loops
│   ├── ton-ingest/           # chain source, decoders
│   ├── market-connectors/    # Getgems, Fragment, other official APIs
│   ├── partner-ingest/       # signed ingest endpoints
│   ├── normalizer/           # validate, de-duplicate, enrich
│   ├── projector/            # events → Postgres, ClickHouse, index
│   ├── index-service/        # gRPC interface, Typesense adapter, hot index
│   ├── query-service/        # planner, cost control, hydration
│   ├── api-gateway/
│   ├── realtime-hub/
│   ├── partner-hub/          # changefeed, webhooks, exports, mapping profiles
│   ├── media-pipeline/
│   ├── snapshotter/
│   └── scheduler/
├── libs/                     # events, money, ids, derived fields, DSL
├── web/                      # web app, Mini App, documentation portal
├── sdk/                      # generated SDKs (TypeScript, Python, Go)
├── ops/                      # Terraform, Helm, dashboards, alerts, runbooks
├── tests/                    # contract, replay, load, chaos
└── docs/                     # decision records, methodology, partner guides
```

---

## Appendix E. Glossary

| Term | Meaning |
|---|---|
| **Collectible (upgraded) gift** | A gift upgraded into a unique item with a model, pattern and backdrop |
| **Collection** | All upgraded items of one base gift (`gift_id`) |
| **Slug, num** | Public identifier `<Title>-<num>`; the sequence number inside the collection |
| **Model, pattern (symbol), backdrop** | The three visual attributes of a collectible gift |
| **Rarity (permille or tier)** | How rare an attribute is: an exact per-mille value or a named tier |
| **Custody** | Where an item lives: Telegram, hosted, wallet (on-chain), market escrow |
| **Hosted gift** | A wallet-owned gift shown on a Telegram profile |
| **Release auction** | Multi-round Stars auction through which new collectible gifts are issued |
| **Crafting** | Combining gifts to create a new one; ingredients are burned |
| **Telemint** | The NFT contract family used for usernames and numbers |
| **Gram** | The TON coin, formerly Toncoin |
| **Stars** | Telegram's in-app currency |
| **TGS, Lottie** | Animated sticker format (gzip-compressed Lottie) and the JSON animation format |
| **Floor, facet floor** | Cheapest listing, overall or for one attribute value |
| **Disjunctive faceting** | Counting a facet's values while ignoring that facet's own filter |
| **Changefeed** | Ordered, resumable stream of events fetched by cursor |
| **`seq`, `seq_cut`** | Global event sequence number; the watermark at which a snapshot is cut |
| **Snapshot, manifest** | Daily full-universe export and its signed list of files and hashes |
| **Raw lake** | Archive of source payloads that produced events or errors |
| **Projection** | A store or index derived from the event log |
| **Surrogate key** | A cache tag that allows precise CDN purges |
| **Flood wait** | Telegram's rate-limit response telling a client to pause |
| **MTProto** | Telegram's native client protocol |
| **Ingest** | The API through which partners push their own listings and sales |

---

## Appendix F. References

**Telegram documentation**
- Gift lookup by slug: https://core.telegram.org/method/payments.getUniqueStarGift
- Resale listings: https://core.telegram.org/method/payments.getResaleStarGifts
- Value information: https://core.telegram.org/method/payments.getUniqueStarGiftValueInfo
- Release auctions: https://core.telegram.org/api/auctions and https://core.telegram.org/method/payments.getStarGiftAuctionState
- Unique gift object: https://core.telegram.org/constructor/starGiftUnique
- Attributes and rarity: https://core.telegram.org/type/StarGiftAttribute and https://core.telegram.org/type/StarGiftAttributeRarity
- Fragment collectibles (usernames, numbers): https://core.telegram.org/api/fragment
- API Terms of Service: https://core.telegram.org/api/terms
- Terms of Service: https://telegram.org/tos

**Market data and news**
- Gift sales, venues and market size (Sales Tracker via crypto.news, 2026-11-14): https://crypto.news/telegram-gifts-44-8-million-sales-mrkt-portals/
- P2P trading moved on-chain, fee cut to 2% (2026-11-26): https://crypto.news/telegram-gifts-onchain-fee-cut/
- Announcement by Pavel Durov: https://t.me/durov/574
- Sales Tracker methodology and fact sheet: https://salestracker.tg/methodology and https://salestracker.tg/press
- April 2025 blocking of gift-tracking bots: https://www.securitylab.ru/news/558339.php
- Gift market dashboard: https://dune.com/rdmcd/telegram-gifts

**TON**
- Toncenter v3 NFT sales and auctions: https://docs.ton.org/api/v3/nfts/get-nft-sales-and-auctions
- Toncenter v3 NFT transfers: https://docs.ton.org/ecosystem/api/toncenter/v3/nfts/get-nft-transfers.md
- TonAPI NFT endpoints: https://docs.tonconsole.com/tonapi/rest-api/nft

**Community and context**
- Community notes on `t.me/nft/<slug>` and `nft.fragment.com` assets: https://github.com/Nxrix/Telegram-Gifts
- peek.tg channel: https://t.me/peekNft and https://tgstat.ru/en/channel/@peektg
- Sites studied: https://see.tg/ and https://peek.tg/
- Gift Asset, a competing Telegram-gifts data API: https://t.me/s/GiftAssetApi
- Unofficial venue clients (context only, not used in Lochin): https://github.com/boostnt/mrkt-api and https://pypi.org/project/portalsmp/
