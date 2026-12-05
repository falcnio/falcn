# One bounded provider head baseline

`2026-12-05-head-baseline.json` contains 12 alternating rounds, 24 total requests
from `2026-12-05T05:30:31.422339Z` to `2026-12-05T05:32:18.036200Z`.
The observed window was 106,613.86 ms. Each provider was first in six rounds.
All calls returned valid HTTP 200 block facts; no source errors, rate limits or
head regressions were observed. Requests were sequential, with a fresh TLS 1.3
connection per request and a 4.2-second wait after each prior response.

| Head method | Successful samples | Min ms | p50 ms | p95/p99/max ms |
|---|---:|---:|---:|---:|
| Toncenter v3 | 12 | 323.64 | 354.29 | 415.88 |
| TonAPI | 12 | 271.96 | 297.84 | 335.51 |

Percentiles use nearest-rank selection from successful observations. For 12
samples, p95 and p99 equal the sample maximum. Timings include connection/TLS,
request/body read and decoding. They do not establish production tails, provider
rankings, safe rate ceilings, representative NFT/event latency or availability.
No concurrency, rate increase, retry or redirect was used. Head observations at
different times/heights do not establish indexing lag or conflict.

Only canonical public block facts, call metadata, sampling window and derived
statistics are retained. No original response, account/creator/owner/bidder fields,
balances, BOC, Telegram personal data or credentials are stored. Keys remained in
separate protected files outside the checkout and were not uploaded for testing.
Snapshot SHA-256 is
`6c07c7e24036a30cbb4c595dddeaececc4e8e9a216afd6fce6e26986384c5f15`.
The digest is unsigned and `chain_verified` remains false. Offline replay uses
zero source requests. See [verification](../../../docs/verification/2026-12-05-ton-provider-series.md).
