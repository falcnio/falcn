# Synthetic TonAPI NFT getter facts

Seven fictional bundles cover a large exact uint256 match, observed zero, failed
getter, uninitialized item, absent parent, index disagreement and parent disagreement.
All are `synthetic-tonapi-nft-getter-v1`; no network or credentials are used.

There is one method call per bundle. Failed numeric/address fields are null,
chain verification is false and private/raw stack slots are absent. The expected
binding is context, not proof. See [schema](../../../api/schemas/tonapi-nft-getter.schema.json)
and [runbook](../../../ops/runbooks/tonapi-nft-getter.md).
