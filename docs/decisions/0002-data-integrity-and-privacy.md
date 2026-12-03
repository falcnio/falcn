# ADR 0002 — Enforce data boundaries in the baseline

Date: 2026-12-03. Status: accepted for the schema foundation; live privacy
implementation is not complete. Plan references: §6.8–6.9, §7.3–7.5, §8.8, §16, §17.5.

The plan's example PostgreSQL schema needs a few explicit corrections before
it becomes an implementation contract:

1. Use `tg_value_usd_micro`, not the draft's `tg_value_usd_cents`, so USD units
   agree with §7.3 and market records. Money never enters through a floating
   point parser. PostgreSQL `NUMERIC(38,0)` may round fractional SQL inputs, so
   adapters must submit only minor-unit integers validated by the money library.
2. Unknown USD conversion is null. It must not become a zero-dollar listing or
   a false floor. Store native positive prices even when FX is unavailable.
3. A model, pattern or backdrop reference must belong to the item's collection
   and have the expected attribute kind. Composite foreign keys enforce both.
4. Slug suffix and observed collection prefix must agree with `(gift_id,num)`.
   Gift slug case is preserved. Changing a catalog prefix after items exist
   requires a reviewed reconciliation migration; adapters must not casually
   update an established prefix.
5. Rarity is an exact permille or a tier, not both. At most one active listing
   exists per `(item,market)`. Prices, supply and enum values have constraints.
6. Personal Telegram owner/host identities are referenced through opaque subject
   IDs. `private_subjects` reserves ciphertext and an external key reference.
   There are no plaintext peer IDs or owner display names on item rows.
7. Username state includes `assigned`, which the plan's prose requires but the
   draft SQL state list omits. +888 numbers remain wallet-only.

The identity table does **not** implement cryptography. A reviewed per-subject
envelope-encryption implementation, key isolation, key deletion, history/export
redaction and privacy tests are mandatory before any live personal data is
ingested. Raw-lake policy must remove original sender/recipient/message and
auction bidder identities before persistence. The generic `meta`, `features`
and provenance JSON columns must receive typed, allow-listed adapter output,
never unfiltered upstream objects.

No source adapters or public item/history feeds are enabled in this checkpoint.
The internal event envelope deliberately omits a generic raw payload. New event
families will add explicit DTOs and schemas with replay and privacy checks.

Identity sequences are monotonic and never intentionally reused. PostgreSQL
identity sequences may contain gaps after failed transactions; consumers must
not treat the internal item ordinal as evidence of issued supply. Coverage counts
distinct known `num` values within `1..issued`; hidden and burned items remain
known, and out-of-supply observations never inflate the ratio.

Database constraints are exercised by the rollback-only integration script.
The migration is a one-time baseline. Add new migrations after it has been
applied; do not edit a deployed baseline or reset a volume to make checks pass.

Reference: [PostgreSQL 16 numeric types](https://www.postgresql.org/docs/16/datatype-numeric.html).
