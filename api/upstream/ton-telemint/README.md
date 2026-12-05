# Pinned TON catalog reference

Source: [ton-blockchain/abis](https://github.com/ton-blockchain/abis), revision
`7dc57067d85c95dc25c09ccaaf108eaba62f6303`, retrieved 2026-12-05 UTC.
`pin.json` records immutable upstream paths and exact byte SHA-256 values.
The original MIT license is retained in `LICENSE.txt`.

These four reference files contain protocol declarations/catalog metadata,
including known public NFT examples. No account storage, message bodies,
owner/bidder identities or live getter response fixtures were copied.

The selected scope is two item families and their three catalog code hashes,
`get_telemint_auction_state`, its five-slot reply layout and `NoAuction=219`.
This is a reference match, not independent confirmation of deployed code or
approval to publish events. `deployment_verified` must remain false.

Run `python ops/verify_ton_abi.py` offline. It checks source hashes, TOML/hash
selection, method/reply layout, private slot placement and the known exit code.
Go checks the compiled pin digest and every embedded file digest. Pin updates
require source/layout review, the Go compiled digest update and corresponding
schema/fixture review. No automatic network refresh/approval is implemented.
See [the runbook](../../../ops/runbooks/ton-abi-getters.md).
