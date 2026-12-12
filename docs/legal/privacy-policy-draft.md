# Privacy Policy — DRAFT (counsel review required)

Status: engineering draft prepared 2026-12-11 for legal review. This is
not legal advice and is not effective until the owner/counsel adopt it
with legal entity details, jurisdiction, and contact information filled
in (placeholders below). Grounding inventory: `docs/legal-checklist.md`
(§16.4), plan §16.

- Controller: [OWNER LEGAL ENTITY NAME, jurisdiction TBD]
- Contact / privacy requests: [OWNER EMAIL/ADDRESS TBD]
- Effective date: [TBD on adoption]

## 1. What Lochin is

Lochin is an information service that indexes publicly visible
collectible assets associated with the Telegram platform (collectible
gifts, usernames and anonymous +888 numbers), TON blockchain records,
and data that partner marketplaces voluntarily supply through a signed
ingest API. Lochin does not custody assets, execute trades, or provide
wallets. Information is provided for informational purposes only and is
not financial advice.

## 2. Data we collect

Data categories, with sources:

| Category | Source | Examples |
|---|---|---|
| Public blockchain facts | TON network via public providers | NFT addresses, collection addresses, transfer/sale event coordinates and times, prices as exact integers, public wallet addresses appearing in chain events |
| Publicly visible Telegram facts | Telegram official MTProto API via Lochin's dedicated account | Gift catalog (collections, models, patterns, backdrops, rarity), gift slugs and numbers, availability counts, resale listing prices observed on the Telegram market, publicly displayed attribute/value estimates |
| Partner-supplied facts | Signed partner ingest (§12) | Listings, sales, offers, cancellations supplied by marketplaces under agreement |
| API usage technical data | Our API gateway | Request identifiers, endpoint, status, latency, API-key identifier (hashed at rest), truncated IP data for abuse prevention |

## 3. Data we deliberately do not collect or expose

- The original sender, recipient, date or message attached to a gift
  before it was upgraded ("gift trail" data). This is excluded by
  design, consistent with Telegram's restrictions on gift-trail
  tracking.
- Bidder identities for auctions (only anonymous aggregates are kept).
- Telegram peer identifiers in public projections. Where an owner must
  be recorded internally, the identifier is encrypted with a
  per-subject key held by a separate custody broker (AES-256-GCM,
  crypto-shredding on deletion); public APIs expose wallet addresses
  only where the chain or Telegram already makes them public.
- Telegram session credentials, which never enter this service's
  databases, containers, or logs; session material is sealed by the
  custody broker and exists in worker memory only.
- Machine-learning training on Telegram-sourced data (prohibited by
  Telegram's API Terms; Lochin does not do this).

## 4. Purposes and legal bases

Indexes, search, freshness-labelled API responses, daily snapshots,
partner feeds, abuse prevention, and service operation. [Counsel to
insert lawful bases per jurisdiction: legitimate interests / contract /
consent where applicable.]

## 5. Sharing

Public API responses contain the public facts in §2 by design.
Bulk snapshots and partner feeds are provided under agreement terms
that may restrict redistribution. We do not sell personal data.
[Processor list TBD.]

## 6. Retention and deletion

Event history is retained to provide the Memory/time-travel features;
published daily snapshots are versioned. Encrypted owner references
are crypto-shredded on verified deletion requests (subject key
destruction), and backups preserve tombstones so deleted subjects are
not revived. [Retention schedule TBD with counsel.]

## 7. Your rights and requests

Access, correction, deletion, opt-out and takedown requests via
[CONTACT TBD]; we respond within [30 days TBD]. Requests are verified
proportionate to the identifiers involved; public chain data that
anyone can read on the TON network cannot be removed from the chain
itself, only from Lochin's projections where the law requires.

## 8. Security

TLS 1.3 in transit, encrypted session custody, per-subject encryption
for owner references, hashed API keys, signed webhooks, least-privilege
access, and vulnerability scanning in CI. No system is perfectly
secure; incidents affecting personal data will be handled per
[counsel-approved incident process TBD].

## 9. Changes

Material changes will be published with a new effective date and
version history. [TBD]
