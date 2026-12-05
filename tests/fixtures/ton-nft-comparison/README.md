# Synthetic cross-provider NFT facts

Nine fictional cases cover matched small-domain facts, a wide uint256 index,
negative int64 index, missing facts, changed data hash, no indexed item,
uninitialized item, second-provider 429 and first-provider unavailability.
All are labelled `synthetic-ton-nft-comparison-v1` and use no real identity data.

Missing/incompatible indexes remain unavailable for comparison. One/two-call
budgets and source flags stay explicit; owner, metadata, media and raw bodies are
absent. Per-field agreement is provider-reported only. No proof, finality,
freshness, ownership, collection authority or lifecycle outcome is inferred.

See [schema](../../../api/schemas/ton-nft-comparison.schema.json),
[runbook](../../../ops/runbooks/ton-nft-comparison.md) and
[recorded sample](../../recorded/ton-nft-comparison/README.md).
