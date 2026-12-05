# One public NFT account-code sample

`2026-12-05-nft-code.json` records two Toncenter reads, completed at
`2026-12-05T03:23:33.6484846Z`. The NFT request address came from the pinned official
catalog's `TelegramGiftNftItem.known_addresses`, not account/profile discovery.
V3 reported masterchain sequence **109766643**; v2 returned the exact requested
sequence, workchain, shard and root hash. The 50-byte CRC-bearing BOC was hashed
in memory and discarded; its root representation hash matched the pinned
`TelegramGiftNftItem` library-reference cell. The contained library was not fetched.

Only public asset address, block coordinates, hash/graph facts, call timings and
reference metadata remain. No raw response, BOC, account storage, balances, last
transaction, sender/recipient/message, owner or bidder identity is persisted.
Replay makes zero source requests and validates the normalized digest/relationships;
it cannot independently recompute the discarded BOC's hash or authenticate the provider.

This is one narrow response-shape compatibility sample, not deployment/state proof,
live auction getter compatibility, collection authority, finality, freshness or
lifecycle outcome. `deployment_verified` is false and `outcome` is unavailable.
See [ADR 0018](../../../docs/decisions/0018-provider-block-code-evidence.md) and
[verification](../../../docs/verification/2026-12-05-ton-code.md).
