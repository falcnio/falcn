# Synthetic provider comparison fixtures

Seven fictional records cover TonAPI ahead, Toncenter ahead, equal heads, block
hash disagreement, first-provider unavailability, second-provider rate limit and
lookup decoding failure. Successful comparisons have three reads; failures stop
immediately with no fabricated block. Only canonical block facts and call metadata
are present. All datasets are `synthetic-ton-provider-comparison-v1`.

Head sequence delta is an observation across different times, not measured lag.
No sample proves consensus, finality, freshness or account/auction state.
See [schema](../../../api/schemas/ton-provider-comparison.schema.json) and
[runbook](../../../ops/runbooks/ton-provider-comparison.md).
