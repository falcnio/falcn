# Gift data API: review and stages (2026-12-31)

Owner request: per-collection models, patterns and backdrops with media and
counts; gift animations, listed and issued numbers; sales volume in GRAM for
1d, 1w, 1m, 2m, 3m and 6m; animations of the plain (non-NFT) gifts; full
history, ownership, trades and owner wallet for on-chain gifts, and the owner
when a gift is shown on a Telegram profile; API keys, a profile page and rate
limits.

## What exists (read from production)

| Request | State | What is missing |
|---|---|---|
| Models, patterns, backdrops and their counts | Ready (`collections:grid`, `attributes`) | — |
| Backdrop media | Ready as the four observed colours | — |
| Model and pattern media | Website only, from api.changes.tg | Owner decision on its attribution rule before the API returns those links |
| Gift picture and animation, listed, issued, total | Ready (`items`, `media`, `collections`) | — |
| Plain gift animations | Not collected: 0 of 152 rows have the original gift | One Telegram catalog ingest |
| Owner wallet of on-chain gifts | 232,640 on-chain gifts, 5 wallets stored | Built, not released: the sales sweep records holders (no extra calls) |
| Ownership and transfer history | 464 owner events | Per-gift TonAPI history backfill (232,640 calls: days at 1 request a second), then incremental |
| Trade history and sales volume | No `sale.completed` event has ever been recorded | Sale decoding and backfill; verify TonAPI shows Telegram's P2P contracts |
| Telegram owner of an on-chain gift | Not collected | On demand from `getUniqueStarGift`; privacy design and approval first |
| API keys, limits, account page | Built on `feat/api-keys` | Release |

## Limits to state wherever these numbers appear

- Volume can only count sales that settle on TON: Getgems, Fragment and, since
  2026-11-26, Telegram's P2P contracts (plan §§2, 6.3; their ABIs are not yet
  catalogued). MRKT and Portals keep their own order books (about 78% of volume
  at 2026-11-13) and have no authorised feed here. Never call it total volume.
- Telegram sales before 2026-11-26 are not observable.
- A Telegram identity joined to a wallet lets others target holders. Show only
  what Telegram itself shows, at view time, without storing or bulk export
  (plan and `AGENTS.md` privacy rules).

## Stages

1. API keys, per-account limits, account page, public `/api/v1` (built).
2. Plain gift originals, trait media, collection summary in one call.
3. Owner wallets for all on-chain gifts (built 2026-12-31, not released).
4. Transfer and sale history, then volume windows with their coverage stated.
5. Telegram owner on a gift's page, on demand.
