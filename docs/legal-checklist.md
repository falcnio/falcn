# Legal checklist (§16.5) — status 2026-12-12

Engineering evidence only; this is **not** legal advice, sign-off, or
clearance. Items marked NOT DONE / NOT CLEARED require the owner/counsel
and block launch (Phase 4), not Phase 0/1 foundation work. No counsel
sign-off, trademark clearance, or partner agreement is claimed anywhere
in this file.

## §16.5 items — status, evidence, named owner action

| # | Item (plan §16.5) | Status (a) | Evidence (b) — exact link/path | Named owner action (c) |
|---|---|---|---|---|
| 1 | Telegram API Terms + ToS review incl. content-licensing/AI-scraping terms | **NOT DONE** (counsel review has not occurred) | Plan §16.1 rules table in [`lochin-project-plan.md`](../lochin-project-plan.md); engineering mitigations already in place: official MTProto/chain sources only, no ML on Telegram data, no original-details/bidder storage, single dedicated account, sampled public-page verification only (see data inventory below) | **OWNER** to instruct the legal/compliance advisor (§20.3) to review the *current* Telegram API Terms and ToS incl. content-licensing/AI-scraping clauses and confirm in writing that the mitigations above suffice |
| 2 | Venue/partner agreements for every feed | **NOT DONE — no partner agreements exist; outreach not started** | Route list §6.4 in [`lochin-project-plan.md`](../lochin-project-plan.md); [Phase 0 assessment §15.2 row](verification/2026-12-11-phase0-assessment.md) | **OWNER** outreach in volume order: MRKT (44.1% of 30-day volume) → Portals (34.1%) → Tonnel/others (TBD); separately confirm Getgems public-API terms. Per-venue agreement items are listed under "Partner/venue outreach" below |
| 3 | Privacy policy, ToS, impact assessment | **Drafts written 2026-12-11; counsel review pending; placeholders open (inventory below)** | [Privacy policy draft](legal/privacy-policy-draft.md), [terms draft](legal/terms-draft.md), [impact assessment draft](legal/privacy-impact-assessment.md), grounded in the §16.4 inventory below | **OWNER + counsel** to adopt: fill every placeholder in the TBD inventory, insert lawful bases, retention schedule, processor list, DSR process/times, incident process, liability/governing-law clauses; then record adoption date |
| 4 | Brand/trademark clearance (§22) | **NOT CLEARED — collisions found; no clearance obtained or claimed** | Brand findings section below (preliminary checks 2026-12-11; `threadllochen.com` flagged 2026-12-12, unverified in-repo) | **OWNER + counsel** to run the clearance-SEARCH steps below and record a written proceed/rebrand decision before any public brand use |
| 5 | Media licensing position (§10.9) | **Position documented (hotlink-only); rights unconfirmed** | [ADR 0035](decisions/0035-media-renderer-upstream-renders.md); [Spike C evidence](verification/2026-12-11-spike-c-media.md); hotlink-only API `GET /v1/items/{slug}/media`, `POST /v1/media:resolve` ([README](../README.md)) | **OWNER + counsel**: confirm applicable Telegram/issuer terms for hotlinking now and mirroring later; name the takedown mailbox owner and response time (currently TBD in drafts) |
| 6 | Open-source license audit | **Inventory complete; counsel confirm pending** | Inventory in this row: production Go = stdlib + `github.com/lib/pq` (MIT); dev/test Python = jsonschema, openapi-spec-validator, PyYAML, Telethon (probes only, never in containers); pinned upstream TON protocol metadata retains MIT (TON catalog LICENSE) | **Counsel** to confirm the inventory; **OWNER** to re-audit on any new dependency before it ships |
| 7 | Financial-promotion/disclaimer review | **NOT DONE** (no consumer marketing exists yet) | Draft information-only clause: §2 of [terms draft](legal/terms-draft.md); plan §16.1 financial-disclaimer row in [`lochin-project-plan.md`](../lochin-project-plan.md) | **OWNER + counsel** to review disclaimer/promotion wording before any marketing, estimates-as-advice surface, or paid launch |

## Placeholder / TBD inventory for the legal drafts (2026-12-12)

Source drafts are **not** edited by this checklist; counsel/owner fill
these exact placeholders on adoption.

Privacy policy draft ([link](legal/privacy-policy-draft.md)):

- Controller legal entity name + jurisdiction — placeholder line 9
- Contact / privacy-requests email or address — placeholder line 10
- Effective date (on adoption) — placeholder line 11
- Lawful bases per jurisdiction — bracketed counsel insert, §4
- Processor/sub-processor list — "[Processor list TBD.]", §5
- Retention schedule for event history/snapshots — bracketed TBD, §6
- Requests contact + response time ("[30 days TBD]") — §7
- Counsel-approved incident process — bracketed TBD, §8
- Changes/version-history mechanics — "[TBD]", §9

Terms draft ([link](legal/terms-draft.md)):

- Provider legal entity + jurisdiction — placeholder line 7
- Effective date (on adoption) — placeholder line 8
- Partner fee/credit terms — "[Counsel to finalize …]", §5
- Takedown mailbox + actioning time ("[TBD days]") — §6
- Limitation of liability, indemnities, governing law/venue — §8 is an
  unclosed counsel bracket (drafting defect to fix on adoption)
- Contact legal name/address/email block — §9 placeholder

Impact assessment draft ([link](legal/privacy-impact-assessment.md)):
its §5 open-items list (lawful bases/controller identity, retention
schedule, DSR process/times, processor list, brand clearance decision,
media-rights/takedown ownership) is the counsel input list; none of
these six items is closed.

## Data inventory (§16.4)

Stored: public chain facts (NFT addresses, wallet addresses from chain
events, prices as exact integers), publicly visible Telegram gift facts
(catalog/attributes/slugs/availability), listing facts, event payloads.
Encrypted subject references only for owner identity (AES-GCM broker,
[ADR 0038](decisions/0038-durable-custody-broker.md) implementation),
never peer ids in plaintext projections.
Excluded by design: original sender/recipient/message/date, bidder
identities, owner/host peer ids in public DTOs, sessions/credentials
(outside repo/containers), raw TL payloads in public schemas.
API logs: request ids only; panic/error paths redact secrets (tested).

## Custody/session engineering status (Spike E — not a legal item)

- Durable custody broker implemented ([ADR 0038](decisions/0038-durable-custody-broker.md)):
  file key store + authenticated loopback sidecar, fail-closed.
- Lane 1 (2026-12-12): broker fail-closed tightening (token ≥32 chars
  mandatory, startup exits before serving without it) + session
  hardening (O_EXCL 0600 envelope, 0700 dir, no-redirect loopback
  opener) — integration-verified by the main agent (`go test ./...`,
  `test_tg_session_store.py` 13 OK / 1 POSIX-only skip on Windows).
- Still open (**OPERATOR** actions): cloud-KMS-backed master-key
  custody for production, and a backup/restore drill proving
  crypto-shredding tombstones survive restore (per
  [impact assessment](legal/privacy-impact-assessment.md) §3).

## Partner/venue outreach (plan §6.4/§15.2 route list)

Routes (verified against the Phase 0 assessment): Telegram MTProto +
TON chain (primary, official), Getgems public API/on-chain, Fragment
on-chain, MRKT/Portals/Tonnel **partner ingest only** — no unofficial
venue-token clients in production. **No agreements exist yet.**

Outreach order (**OWNER**): MRKT first (44.1% volume), then Portals
(34.1%), then Tonnel/others (share TBD).

Agreement items needed per venue (plan §6.4 venue-integration checklist,
applied per venue):

1. Data agreement and permitted uses (incl. redistribution rights).
2. Schema mapping to the canonical model.
3. Idempotency-key definition.
4. Sandbox events.
5. Reconciliation against chain and Telegram.
6. SLA and contact path.
7. Privacy rules for owner fields (no plain personal identifiers
   without explicit consent flags; reconciliation flagging).

No agreement is claimed signed, offered, or accepted for any venue.

## Brand findings (preliminary web/DNS checks, 2026-12-11; addendum 2026-12-12)

- "Lochin" (Falcon) is the brand of Uzbekistan's domestic UAV/drone
  production (public reporting since Jan 2022).
- `lochin.uz` is an active company/online store (ООО «Lochin»).
- `lochin.com` resolves (213.171.220.48) — taken or parked.
- `threadllochen.com` — similar-name domain flagged to Lane 5 on
  2026-12-12; **not independently verified in repo evidence** — owner/
  counsel must confirm its registration status and owner. It is
  recorded here as a collision *lead*, not as clearance evidence
  either way.
- No DNS resolution observed for `lochin.io`, `lochin.app`, `lochin.dev`,
  `getlochin.com`, `lochin.xyz`, `lochin.co` — registration availability
  is **unconfirmed** (absence of DNS ≠ available).
- Telegram handle availability was not checked (requires logged-in lookups;
  do not squat blindly).

Clearance-SEARCH steps the owner/counsel must run (none performed by
engineering; **clearance NOT obtained**):

1. UZIPO (Uzbekistan) trademark-register search: word and device marks
   for "Lochin" in relevant classes (incl. 9, 35, 36, 38, 39, 42 as
   counsel advises).
2. WIPO Global Brand Database / Madrid System search + watch.
3. Trademark searches in launch jurisdictions counsel selects.
4. Company-name registers (Uzbekistan + launch jurisdictions).
5. Registrar availability checks (not DNS absence) for candidate
   domains incl. `.com`/`.io`/`.app`/`.dev`/`.uz`; logged-in
   Telegram/app-store/GitHub handle checks.
6. Common-law/web-use review incl. the drone brand's and the
   `lochin.uz` store's scope of use, and the `threadllochen.com`
   registration/owner.
7. Written counsel opinion + recorded owner decision: proceed with
   clearance search outcome **or** rebrand early while renaming is
   cheap. Record databases, classes, and search dates in this file.

Risk: name collisions in the home market (drones, existing .uz company)
make trademark clearance genuinely uncertain. Product name must never
contain "Telegram" (plan §22) regardless.
