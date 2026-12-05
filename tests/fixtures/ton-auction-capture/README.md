# Synthetic block-bound auction getter fixtures

Nine fictional records cover numeric observation, observed zero, exit 219, other
failure, unrecognized code, inactive/suspended account, missing code and missing
suspension. They use the existing synthetic code/getter facts, not real account
deployments. All are labelled `synthetic-ton-auction-capture-v1`.

The first four cases contain two code calls plus one getter call. Skip cases
contain two code calls, an empty additional-call array and a null getter. Numeric
failure values are null rather than zero. All deployment verification is false
and lifecycle outcome unavailable. There are no bidder/storage/raw payload fields.

See [schema](../../../api/schemas/ton-auction-capture.schema.json),
[runbook](../../../ops/runbooks/ton-auction-capture.md) and the separate
[recorded evidence](../../recorded/ton-auction-capture/README.md).
