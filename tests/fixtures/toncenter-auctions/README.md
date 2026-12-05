# Synthetic indexed Getgems auction bundles

All six bundles are invented data labelled `synthetic-toncenter-auction-v1`.
Repeated-hex addresses/hashes and timestamps are not live assets, ABI approval
or market observations. No bidder/seller/owner/fee-recipient identity, raw source
body, NFT metadata or media is stored.

- `not_ended.json`: exact bid above JavaScript safe-integer precision, 38-digit
  maximum amount, maximum uint64 LT, source false/zero and a past deadline.
- `ended.json`: source end flag true with outcome unavailable.
- `canceled.json`: source end/cancel flags true; no settlement/cancel event.
- `zero_bid.json`: source zero amounts/LT, without an inferred bid count.
- `unknown.json`: missing source flags/bids stay null despite a past deadline.
- `empty.json`: no indexed record; no auction/listing-removal inference.

Digests cover compact snapshot JSON in Go struct field order. Zero timing and
observation times are synthetic. No live compatibility, currency scale, approved
ABI, finality or freshness is established. See
[the runbook](../../../ops/runbooks/toncenter-auctions.md).
