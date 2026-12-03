# Recorded public gift asset bindings

Reference files are exported offline by `ops/export_gift_reference.py` after
the original sanitized Telegram bundle passes replay. They retain exact observed
slug/address relationships and source hashes; no prefix or NFT address is guessed.

Discovery bundles are captured by `ton-sample -gift-reference`. They retain
only public asset addresses, exact indexes, code/data hashes, logical times,
nullable name-comparison booleans and per-call timing. Owner wallets, account
identities, arbitrary metadata, URLs and raw provider bodies are excluded.

Bindings are `provider_reported`, not independent collection-membership or
cryptographic proofs. A non-sequential collection's `next_item_index="-1"`
is not a count. These single-item observations establish no on-chain share,
complete collection inventory, source rate budget or production freshness.

Files are immutable evidence. Keep the original source captures and their hashes;
update the reviewed decoder when compatibility changes. Synthetic examples live
separately in `tests/fixtures/gift-discovery`. Operational commands and limits are
in [the runbook](../../../ops/runbooks/gift-discovery.md).
