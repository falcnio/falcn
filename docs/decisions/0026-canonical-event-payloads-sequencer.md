# ADR 0026: Canonical event payloads, sequence assignment and normalizer core

Status: accepted for the offline Phase 0 foundation.
Date: 2026-12-11. Plan: §5.3, §6.2–6.3, §7.7, §8.6, §16, §18, §20.2/§20.4.

The event envelope (metadata, identity, finality rules) exists, but payloads,
sequence assignment and observation-to-event conversion did not. Nothing could
be projected, replayed or exposed `as_of` until those semantics exist, so this
slice adds them as tested Go libraries before any live wiring.

Add typed payloads in `libs/events` for the families already observed:
`catalog.collection_added`, `catalog.supply_changed`, `item.minted` and
`item.owner_changed` (§7.7). Payload rules preserve the established
boundaries: decimal-string gift ids, null means unavailable and stays distinct
from observed zero, an unchanged supply pair is not a change event, slug/num
must agree, and payloads are bounded JSON objects — never raw source
responses. `item.minted` carries no owner facts because the observed gift DTO
carries none; `item.owner_changed` carries slug as null until a general
NFT-address-to-slug mapping is proven, and its wallet fields are public TON
addresses from chain observations (§6.3), never Telegram peer identities.

Add `libs/normalize`, the §5.3 normalizer core. It maps validated
`sources` observations to canonical events with deterministic source keys:
collection re-observation deduplicates by gift id; supply changes key on the
old→new issued/total pair including null transitions; mints key on slug (a
burned gift is rejected, not minted); chain transfers reuse the existing
provider-independent observation id, so TonAPI/Toncenter failover
deduplicates while pending and final remain distinct events linked by
`supersedes`.

Add an in-memory `Sequencer` assigning the global sequence. Assignment is
atomic under one lock: exact re-delivery returns the stored event without
consuming a sequence number, the same id with different facts is a conflict
error, a final event may supersede only a sequenced, not-yet-superseded
pending event, and rejected events consume no sequence. This mirrors the
single-transaction semantics the durable allocator must keep.

Explicitly deferred, not claimed here: the PostgreSQL event table and
transactional allocator (migration 003), projectors into current state, the
listing/offer/sale payload families (no listing DTO exists yet — current gift
observations carry no price), auction/name/media payloads, durable key
custody and broker integration, production polling, and any live ingestion.
No migration, public route or runtime behavior changes.
