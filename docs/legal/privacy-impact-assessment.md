# Privacy Impact Assessment — DRAFT (engineering input to counsel review)

Date: 2026-12-11. Scope: Lochin Phase 0/1 foundation and data plane.
This assessment records the engineering data flows counsel needs for a
formal DPIA/PIA; it is not itself legal sign-off.

## 1. Processing summary

Lochin builds a searchable index of publicly visible collectible
assets (Telegram gifts, usernames, +888 numbers) and TON chain events.
Data is stored as immutable events, projected to current-state tables,
search indexes, partner feeds and daily snapshots. Personal-data
exposure is minimized by typed payloads: the pipeline has no field
that can carry original gift sender/recipient/message data, bidder
identities, or raw Telegram payloads into public schemas (enforced by
closed-schema DTO validation and privacy tests).

## 2. Data inventory (see legal-checklist §16.4 for the normative list)

- Public: slugs/numbers, attributes, prices (exact integers), NFT and
  collection addresses, public wallet addresses from chain events.
- Confidential, crypto-shredded: Telegram owner/host peer references,
  stored only as AES-256-GCM envelopes under per-subject keys in the
  custody broker; public projections redact by default.
- Secrets: Telegram session strings sealed broker-side
  (scope `telegram-session`), API keys hashed at rest, provider keys
  outside the repository/containers. Logs carry request IDs and
  redacted errors only.

## 3. Main risks and mitigations

| Risk | Mitigation in place | Residual action |
|---|---|---|
| Gift-trail re-identification (who gifted whom) | Original-details fields never selected by adapters; not in DTOs; tests assert absence | Counsel confirms position vs Telegram enforcement practice |
| Owner/peer linkage across datasets | Encrypted subject refs; wallet-only public exposure; no phone/username linkage for numbers | DPIA review of partner ingest consent flags |
| Session compromise | Dedicated account, stable egress, broker-sealed sessions, memory-only probes, quarantine on ban signals, no auto-recreation | KMS-backed custody in production; rotation drill |
| Bulk redistribution / scraping of API | Keys, quotas, cost-weighted search limits, canary records (planned), contractual terms | WAF/bot management at launch (Phase 4) |
| Upstream terms change (Telegram schema/ToS) | Nightly schema-drift watch; feature-flagging of affected fields; hotlink-only media | Counsel monitoring; takedown mailbox live at launch |
| Crypto-shredding incomplete in backups | Tombstones preserved in backup/restore contract; deletion blocks reseal+read | Restore drill before launch (Phase 4) |

## 4. Necessity and proportionality

Every stored field maps to a plan requirement (catalog completeness,
market data, history/Memory, partner feeds). No ML training on
Telegram-sourced data. Media is hotlink-only until rights clear, so
no artwork copies are retained.

## 5. Open items for counsel/owner

1. Lawful bases per jurisdiction and actual controller identity.
2. Retention schedule for event history and snapshots.
3. Data-subject request process and response times.
4. Processor/sub-processor list (hosting, CDN, provider APIs).
5. Brand/trademark clearance given discovered "Lochin" collisions
   (drone brand, lochin.uz company, lochin.com) — owner decision:
   clearance search or early rebrand. Product naming must never
   contain "Telegram" (plan §22).
6. Media licensing confirmation or takedown process ownership.
