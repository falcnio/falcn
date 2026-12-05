# One block-bound no-auction response

`2026-12-05-nft-auction.json` contains exactly three Toncenter reads completed
at `2026-12-05T03:43:17.3420059Z`. It requests the same public NFT listed in the
pinned official catalog as the earlier standalone code sample. The new head was
**109769577**; code and getter responses agreed on that sequence, workchain,
shard, root and file hash. Code matched the pinned `TelegramGiftNftItem` hash.

`get_telemint_auction_state` returned exit **219**, represented only as
`no_auction_reported`, null bid/minimum/timestamp/deadline, false deployment
verification and unavailable outcome. This does not establish sold/cancelled
status or a listing-removal event. No successful live numeric/bid response was
sampled, and no library was fetched or resolved.

Raw code/stack/response, storage, balances, transaction identities and original
sender/recipient/message, bidder or owner fields are absent. Public NFT request
address, block/hash facts, selected numeric state and call timings remain.
Replay validates normalized relationships/digests and makes zero source requests;
it cannot authenticate the provider or rehash/reexecute discarded source bytes.

See [ADR 0019](../../../docs/decisions/0019-block-bound-auction-getter.md) and
[verification](../../../docs/verification/2026-12-05-ton-auction-capture.md).
