# Synthetic indexed telemint bundles

All six JSON bundles contain invented data labelled
`synthetic-toncenter-telemint-v1`. Repeated-hex NFTs/hashes and fixture names are
not live assets, ABI approval or collection authority. No bidder, beneficiary,
owner, royalty-recipient or Telegram account/profile identifier is stored.

- `username.json`: canonical public username, exact bid above JavaScript safe
  integer precision, 38-digit amount, uint64 LT and future deadline.
- `number.json`: explicit +888 asset type with digits-only canonical name.
- `missing_name.json`: nullable source facts; request context never fills them.
- `zero_bid.json`: observed zero amounts/time, without a derived bid count.
- `past_deadline.json`: elapsed raw deadline, with outcome still unavailable.
- `empty.json`: no indexed row, with no state-removal inference.

Digests cover compact snapshot JSON in Go struct field order. Observation times
and zero timings are synthetic. No live compatibility, currency scale, deployed
ABI, finality, ownership/assignment or freshness is established. See
[the runbook](../../../ops/runbooks/toncenter-telemint.md).
