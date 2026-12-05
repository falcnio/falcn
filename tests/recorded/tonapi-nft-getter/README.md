# One full-width TonAPI NFT getter sample

`2026-12-05-ChillFlame-337.json` records one additional read-only TonAPI
`get_nft_data` call completed `2026-12-05T07:49:37.6234883Z` (474.31 ms).
Expected NFT/index/parent came from the validated Toncenter side of the earlier
[NFT comparison](../ton-nft-comparison/2026-12-05-ChillFlame-337.json).

The getter reported exit 0, initialized true, the exact full uint256 index and
matching public parent. The result is `matched` with `chain_verified=false`.
The earlier indexed TonAPI negative int64 observation is unchanged; no low-bit
or signed conversion was used. This is one separate current-provider getter
path, not a general fallback policy or a correction of the indexed source field.

Only request binding, typed public state and scrubbed method/timing metadata are
saved. Owner/content slots and free-form decoded enrichment were discarded; no
raw stack/BOC, metadata/media, storage or credentials remain. Keys stayed in the
separate external protected file. The snapshot digest is
`38b80f1b98093582a8d0b0c561ab0cec7e065f7ce154b1f856fac35d82571d1a`.

Offline replay makes zero source requests. The digest is unsigned; no common
block, account/code/state proof, finality, freshness or authoritative collection
membership is established. See [verification](../../../docs/verification/2026-12-05-tonapi-nft-getter.md).
