# Bounded public masterchain provider comparison

Two normalized records are retained:

- `2026-12-05-masterchain.json`: one Toncenter v3 head request at
  `2026-12-05T04:02:06.801700Z`, HTTP 200/432.62 ms, projection unavailable.
  The initial decoder expected signed decimal where v3 actually uses hex.
  It stopped before contacting TonAPI and saved no source response or block.
- `2026-12-05-masterchain-aligned.json`: after a separate one-read public-header
  format diagnostic and reviewed parser correction, three requests completed at
  `2026-12-05T04:03:18.420041Z`. Toncenter head was 109772527 and TonAPI head
  109772539. A TonAPI lookup at 109772527 agreed with Toncenter's root/file hashes.

There were **five total live reads**: the failed run (one), diagnostic (one), and
corrected sample (three). The diagnostic emitted only consumed field types, shard
form and hash lengths; no original body was persisted. Source requests were not
automatically retried. TonAPI received the user-supplied key as a Bearer header
only; key material stayed in an external owner-only file and memory. These public
endpoints support anonymous use too, so 200 does not establish scope or rate tier.

The corrected head reads were about 4.74 seconds apart. Their +12 sequence delta
cannot establish indexing lag or provider quality. Each timing is one fresh TLS
connection observation; no latency percentiles, safe limit ceiling or SLO is measured.

Records include only block coordinates, fixed call/error metadata and UTC timings.
They contain no raw response, account/creator/owner/bidder data, balance, code/BOC,
Telegram original personal fields or credentials. Both normalized digests are
unsigned; replay verifies integrity/relationships and makes zero source requests.
`chain_verified=false` remains mandatory. No chain proof or NFT/event equivalence
is claimed. See [verification](../../../docs/verification/2026-12-05-ton-provider-comparison.md).
