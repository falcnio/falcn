# One cross-provider public gift NFT sample

`2026-12-05-ChillFlame-337.json` captures exactly two current-index reads for the
public NFT from the earlier validated [gift discovery](../gift-discovery/2026-12-03-ChillFlame-337.json).
Toncenter completed at `2026-12-05T05:47:56.123843Z` (430.70 ms), TonAPI at
`2026-12-05T05:48:00.776582Z` (306.44 ms), with a 4.2-second wait between them.
Both returned valid HTTP 200 responses; no retries/redirects/extra lookups occurred.

NFT address, reported parent collection, code hash and data hash agree. Toncenter
reported the exact uint256 index
`15514274551188286990811809436266046921216055656763923755406317684790849329458`;
TonAPI reported int64 `-3824455680331982542`. Both are preserved as domain-labelled
decimal strings. Index comparison is unavailable and the overall result `partial`.
No truncation, signed reinterpretation, gift-number mapping or implementation-cause
claim is made. TonAPI's reported `verified=true` remains a separate source flag,
while `chain_verified=false` is mandatory.

Only public NFT/parent asset context, exact source index/domain, nullable source
flags, code/data hashes and fixed call metadata are saved. No owner, original
sender/recipient/message, bidder, sale/beneficiary, metadata, DNS/profile, media
URL or original response is persisted. Credentials remain in separate protected
external files and are not uploaded for testing.

The snapshot digest is
`4d502cdc2ccb14c966104de213fa2b707e05e4c57afa4e317046f6f0ee8d4a4a`.
Offline replay validates shape/relationships/digest with zero source requests;
the digest is unsigned. These index reads are not bound to a common block, and
do not establish deployed code, current ownership, finality, freshness, coverage
or authoritative collection membership. See
[verification](../../../docs/verification/2026-12-05-ton-nft-comparison.md).
