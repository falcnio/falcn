# ADR 0004 — Review upstream schema drift before live ingestion

Date: 2026-12-03. Status: accepted for Phase 0.
Plan: §18.2, §20.2 and Appendix C; privacy constraints in §16 remain in force.

Pin complete selected TL signatures from Telegram's public JSON schema and
compare them nightly. Watch concrete variants of used result types as well as
explicit methods, including rarity tiers and auction states. Exclude the private
original-details constructor. This pins protocol metadata only; it neither
authorizes personal-data storage nor supplies a production parser/privacy filter.

Normal CI verifies pin/watchlist integrity offline. The nightly job fetches once,
retains reports, fails on drift or unavailable input, and can propose a draft
candidate PR. It never updates the active main-branch pin or merges a candidate.
Required fields must keep their exact TL types/flag bits; incompatible candidates
fail offline verification until reviewed contracts and parser work address them.

The source does not expose an API layer field. Use source and selection SHA-256,
watchlist digest and UTC retrieval time, without inventing a layer number. A
separate Telethon probe reports its installed client layer; this does not prove
compatibility with the schema pin.

The user requested simple temporary development credential handling. Keep that
configuration owner-only and outside Git/containers, instead of adding cross-account
AWS permissions to a test server in an account the user does not control.
The existing AWS secret is preserved. A Toncenter probe reads at most one transfer
row and writes aggregates only. A transient Telegram probe takes login input in
the user's terminal and uses memory-only authorization with logout attempted.
Neither tool persists raw source or account payloads.

One successful Toncenter request is connectivity evidence, not provider budget,
authorization tier, chain-decoder correctness or gift coverage. The subsequent
user-run Telegram connection returned a catalog count and confirmed logout;
four persistent encrypted sessions remain outstanding, and every full
Phase 0 spike remains open. No new public API routes or storage migrations are
introduced. See the [source-check runbook](../../ops/runbooks/source-checks.md).
