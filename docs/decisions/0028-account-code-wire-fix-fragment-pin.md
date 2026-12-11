# ADR 0028: Account-code wire fix, live Getgems code matches, Fragment pin, token-name mapping

Status: accepted for bounded Phase 0 Spike B evidence. Supersedes the
undiagnosed-live-failure note in ADR 0027.
Date: 2026-12-11. Plan: §3.1, §6.3–6.4, §7.2, §16, §18, §20.2/§20.4.

Diagnosis of the ADR 0027 capture failures found two distinct causes. First,
the raw addresses used in those attempts were transcribed with extra
characters and correctly rejected locally before any request. Second, with
correct addresses, Toncenter v2 `getAddressInformation` rejects canonical
raw `workchain:hex` in the request body (HTTP 422) but accepts the
user-friendly bounceable form (HTTP 200, block-bound). `CaptureCode` now
converts canonical raw to friendly form (tag 0x11 + workchain + hash +
CRC16-XMODEM, base64url) for the wire body only; bundles keep canonical raw.
Default-User-Agent clients also receive HTTP 403 from this provider, which
is why diagnostics need an explicit User-Agent; the Go clients already send
one.

With correct addresses and the wire fix, bounded captures (two reads each)
on the catalog known addresses produced recorded bundles whose provider
code hashes equal the pinned hashes at the requested masterchain blocks:
FixpriceSaleV3R3 at block 111158811 and AuctionV3R3 at block 111158824, both
accounts active. Bundle facts remain `unrecognized`/`unavailable` because
account-code reference lookup is still telemint-only, and
`deployment_verified` stays false: provider agreement at a block is not
cryptographic proof of deployed code or execution.

Pin the Fragment catalog the same way as Getgems: exact
`data/fragment/info.toml` + `LICENSE` bytes at revision `7dc5706…6303` under
`api/upstream/ton-fragment/`, four contracts (username/number collections
and items) with an offline verifier that also checks the known mainnet
collection addresses. This confirms the +888 collection address
`EQAOQdwdw8kGftJCSFgOErM1mBjYPe4DBPq8-AhF6vr9si5N` that the plan previously
marked presumed, and records that the username-item code hash equals the
telemint item hash while the numbers-item hash differs.

One bounded `get_telemint_token_name` getter read on the previously
observed ChillFlame NFT (exit 0) returned the cell string `chillflame-337`.
Against the observed Telegram slug `ChillFlame-337` this confirms the
mapping shape for this sample: the numeric suffix is exact, the prefix
matches case-insensitively, and exact slug case must come from Telegram
observation (stored per collection), never guessed from the token name.
The collection-defined uint256 item index is not the gift number.

Still open in Spike B: storage/message layout decoding for Getgems
sale/auction and Fragment contracts, Telegram P2P contracts (no official
catalog entry at this revision), currency-unit/lifecycle proof from decoded
state, deployment proof, on-chain share (issued denominator unavailable in
observed catalogs), and sustained provider budgets.
