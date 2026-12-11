# Legal checklist (§16.5) — status 2026-12-11

Engineering evidence only; this is **not** legal advice or sign-off. Items
marked NOT DONE require the owner/counsel and block launch (Phase 4), not
Phase 0/1 foundation work.

| # | Item | Status | Evidence / next step |
|---|---|---|---|
| 1 | Telegram API Terms + ToS review incl. content-licensing/AI-scraping terms | **NOT DONE** (counsel) | Engineering mitigations in place: official MTProto/chain sources only, no ML on Telegram data, no original-details/bidder storage, single dedicated account, sampled public-page verification only. Counsel must review current terms. |
| 2 | Venue/partner agreements for every feed | **NOT DONE** | No partner agreements exist. Route is partner ingest (§12) — outreach not started. |
| 3 | Privacy policy, ToS, impact assessment | **NOT DONE** (drafting needed) | Data inventory below (§16.4) is ready to ground drafting. |
| 4 | Brand/trademark clearance | **NOT CLEARED — collisions found** | See brand section below. Counsel clearance + registrar availability checks required before any public brand use. |
| 5 | Media licensing position (§10.9) | **Position documented, rights unconfirmed** | Hotlink-only until clear (ADR 0035); no artwork mirrored/committed. Takedown: owner mailbox/process TBD. |
| 6 | Open-source license audit | **Inventory complete, counsel confirm pending** | Production Go: stdlib + `github.com/lib/pq` (MIT). Dev/test Python: jsonschema, openapi-spec-validator, PyYAML, Telethon (probes only, never in containers). Pinned upstream protocol metadata retains MIT (TON catalog LICENSE). Re-audit on any new dependency. |
| 7 | Financial-promotion/disclaimer review | **NOT DONE** | No consumer marketing exists yet. |

## Data inventory (§16.4)

Stored: public chain facts (NFT addresses, wallet addresses from chain
events, prices as exact integers), publicly visible Telegram gift facts
(catalog/attributes/slugs/availability), listing facts, event payloads.
Encrypted subject references only for owner identity (AES-GCM broker,
ADR 0038 implementation), never peer ids in plaintext projections.
Excluded by design: original sender/recipient/message/date, bidder
identities, owner/host peer ids in public DTOs, sessions/credentials
(outside repo/containers), raw TL payloads in public schemas.
API logs: request ids only; panic/error paths redact secrets (tested).

## Brand findings (preliminary web/DNS checks, 2026-12-11)

- "Lochin" (Falcon) is the brand of Uzbekistan's domestic UAV/drone
  production (public reporting since Jan 2022).
- `lochin.uz` is an active company/online store (ООО «Lochin»).
- `lochin.com` resolves (213.171.220.48) — taken or parked.
- No DNS resolution observed for `lochin.io`, `lochin.app`, `lochin.dev`,
  `getlochin.com`, `lochin.xyz`, `lochin.co` — registration availability
  is **unconfirmed** (absence of DNS ≠ available).
- Telegram handle availability was not checked (requires logged-in lookups;
  do not squat blindly).

Risk: name collisions in the home market (drones, existing .uz company)
make trademark clearance genuinely uncertain. Owner decision needed:
proceed with clearance search (UZIPO/WIPO + counsel) or rebrand early
while renaming is cheap. Product name must never contain "Telegram"
(plan §22) regardless.
