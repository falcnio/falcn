# Synthetic indexed-sale bundles

All four JSON files are invented test data labelled
`synthetic-toncenter-sale-v1`. Repeated-hex addresses/hashes are placeholders;
they must not be used for live capture. No original provider response, owner,
seller, bidder, fee recipient, NFT metadata or media is retained.

- `not_complete.json`: explicit false, raw timestamp zero, exact price above
  JavaScript's safe integer range and maximum uint64 logical time.
- `complete.json`: explicit true with sold/cancelled outcome unavailable.
- `unknown.json`: an indexed row with nullable source facts unavailable.
- `empty.json`: no indexed row, with no listing-removal inference.

Digests cover compact snapshot JSON in the Go struct field order. The fixture
timestamps and zero timing are synthetic. They establish neither upstream
schema compatibility, supported code hashes/ABIs, currency scale, finality nor
freshness. See [the runbook](../../../ops/runbooks/toncenter-sales.md).
