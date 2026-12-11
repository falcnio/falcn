# ADR 0037: Resale listing extraction from starGiftUnique

Status: accepted for the Phase 1 foundation.
Date: 2026-12-11. Plan: §6.2.1, §6.2.3, §7.3, §18. Pinned TL schema +
official constructor docs consulted 2026-12-11.

`starGiftUnique.resell_amount` is `flags.4?Vector<StarsAmount>`. There are
two amount constructors: `starsAmount {amount:long, nanos:int}` (decimal
Telegram Stars; nanos may be negative) and `starsTonAmount {amount:long}`
(GRAM in nano units). Currency is therefore determined by constructor type,
not by the `resale_ton_only` flag or by vector position.

The tg-ingest adapter now extracts listings in two stages mirroring gifts:
`sanitize_listing` validates gift identity via `sanitize_gift` (discarding
owner/host/original-details as before), then accepts exactly one amount
entry — Stars whole units only (fractional nanostars fail closed), TON
positive nano integer, zero/negative/multi-entry/unknown constructors fail
closed. Absent `resell_amount` returns no listing. `normalize_listing`
re-validates the closed wire shape and stamps listed/price-changed times
with observation time: the TL object carries no listing creation time, so
these are first-seen semantics at the adapter boundary, not invented
history. Go `sources.Listing` validation cross-checks the same JSON shape,
slug/num agreement, market/currency enums and positive canonical prices.

Still deferred: poller diffing (created vs price-changed vs removed
decisions over successive snapshots), live resale sample confirmation of
vector length/currency conventions (needs an operator session; synthetic
SDK objects only here), and Fragment/on-chain listing adapters.
