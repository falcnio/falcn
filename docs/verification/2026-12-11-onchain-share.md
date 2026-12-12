# Spike B on-chain share measurement — 2026-12-11

Question (plan §6.3.4, §20.2 Spike B): what share of issued gift supply
has been exported on-chain (exists as TON NFT items in the gift's
collection)? The plan recorded this as unmeasured because the public
catalog methods expose no collectible issued denominator and neither
provider exposed a count (see the 2026-12-11 denominator-method note).
This measurement closes it for the one collection with a recorded,
verified denominator.

## Method

- Collection: Chill Flame, TON collection
  `0:65049e27d35a6661ecf954f77c5a8e7df2cf1a81b402c953a3b9c5cac4b0c08b`
  (provider-reported parent of `ChillFlame-337` in the recorded gift
  discovery bundle; item code hash `8b711e68…` matches the pinned
  `TelegramGiftNftItem` flexible-auction-deadline variant, ADR 0040).
- Numerator: exhaustive TonAPI pagination of
  `/v2/nfts/collections/{collection}/items` at limit 1000, pace
  0.3 s, first-error stop, count-only projection (no item addresses,
  owners or metadata retained) via `ops/measure_onchain_share.py`.
  Result: **59 pages, 58,188 items, exhausted=true** (final page
  short), zero errors/rate limits. Bundle:
  `tests/recorded/tonapi-onchain-share/2026-12-11-chillflame.json`,
  SHA-256 `b27fed8fab646f8a3ca181b56f03c81d01c8570e4ed7461a4c7e8d8286053e59`;
  replay validates offline with zero source requests.
- Denominator: `availability_issued = 450,477` observed on
  `ChillFlame-337` in the recorded sanitized Telegram sample of
  2026-12-03T12:27:09Z (bundle digest `fa589031…3c61d`, gift wire
  fields issued/total 450477/482271). Catalog `getStarGifts` stock
  remaining is never used as issued (§6.2.1 correction in ADR 0007
  lineage).

## Result

58,188 / 450,477 = **12.92%** of issued Chill Flame gifts existed as
on-chain NFT items at enumeration time (2026-12-11).

## Caveats that bound the number

- The denominator is eight days older than the numerator. Issued
  supply is non-decreasing and exports only add items, so the true
  same-instant share is slightly **below** 12.92% (both effects push
  the ratio up). For this mature collection (450k issued), eight days
  of drift is small relative to the gap to 100%, but the figure is a
  bounded estimate, not an exact same-instant ratio.
- One collection only. Chill Flame is an early, large collection;
  newer auction collections will differ. The method (recorded
  denominator from a unique-gift observation + exhaustive provider
  pagination) generalizes per collection during Phase 2 backfill.
- TonAPI index completeness is provider-reported; no independent
  chain proof is claimed (`deployment_verified` remains false
  everywhere in this evidence chain).

## What this replaces

The §2.4/§6.3.4 unknowns "which share of gifts is on-chain" — now
measured for Chill Flame at ~13%, confirming the design premise that
the chain alone cannot carry completeness: Telegram-side observation
is mandatory for the other ~87%, and TON bulk enumeration is a
minority accelerator, not the backfill backbone (cf. §6.9 backfill
order and the single-account budget in ADR 0025).
