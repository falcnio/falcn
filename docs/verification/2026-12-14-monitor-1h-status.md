# One-hour monitor and backfill status — 2026-12-14

Read-only verification of the owner-quoted monitor on the authorized test
server in `ops/server-testing.md`, using verified SSH host keys and the
documented hybrid KEX. The owner supplied the current external SSH-key path;
no key, session, environment file or original personal payload was copied.
No service, configuration, deployment or database state was changed.

Relevant requirements reread: plan sections 6.2.3–6.2.4, 13.1–13.5 and
17.1–17.5. This is an operational observation, not a phase-exit, coverage,
freshness or production-SLO certification.

## Monitor completion

Evidence: `/home/ubuntu/lochin-backfill/monitor-1h.log` on the server,
1,970 bytes, last modified `2026-12-14 04:48:45 UTC`.

- `MONITOR_START 2026-12-14T03:47:27Z`.
- Samples 0 through 12 are present, approximately five minutes apart.
- `MONITOR_DONE 2026-12-14T04:48:45Z`.
- PID 119094 no longer exists at the `05:49:20 UTC` probe.
- Completion is **09:48:45 Asia/Tashkent**; the sampling window took
  61 minutes 18 seconds including query time.

| Logged metric | Sample 0, 03:47:33 UTC | Sample 12, 04:48:45 UTC | Change |
|---|---:|---:|---:|
| Event sequence | 1,073,459 | 1,129,379 | +55,920 |
| Projector checkpoint | 1,073,459 | 1,129,379 | +55,920 |
| Items | 527,518 | 545,470 | +17,952 |
| Logged listing count | 514,099 | 545,331 | +31,232 |
| Inactive listing rows | 105 | 105 | 0 |
| `unknown_item` quarantine | 0 | 0 | 0 |
| Shard 0 rolling-hour flood counter | 0 | 0 | 0 |
| Shard 1 rolling-hour flood counter | 0 | 2 | +2 |

The final item-minus-listing difference is 139. Checkpoint equals sequence,
so there were no committed events beyond that checkpoint in the final
sample. This does not exclude work still being emitted by a bundle.

The monitor log contains samples and a completion marker, **not** the
promised final distinct-item gap classification. Do not subtract the 105
inactive listing rows directly from 139: one item can have an old inactive
row and a newer active row. Two bounded historical event-aggregation
queries reached their 25-second / 20-second statement timeouts, so the
historical distinct-item classification remains unverified. Both were
read-only transactions; connections closed without retained transactions.

## Current database and workers

One repeatable-read, read-only snapshot at
`2026-12-14 05:50:21.586880 UTC` (**10:50:21 Asia/Tashkent**), with
statement timeouts and rollback:

| Metric | Observed |
|---|---:|
| Collections | 151 |
| Items | 567,148 |
| All listing rows, including inactive history | 557,927 |
| Active listing rows | 557,822 |
| Distinct items with an active listing | 557,822 |
| Inactive listing rows | 105 |
| Distinct items with inactive listings only | 86 |
| Items with no listing row | 9,240 |
| Event sequence / projector checkpoint | 1,171,521 / 1,171,521 |
| Quarantine rows, all reasons | 0 |
| Committed events beyond the checkpoint | 0 |

The current distinct-item gap is exactly **9,326 = 86 + 9,240**.
Items with no listing row are SnowMittens 4,717, HexPot 4,472 and
ChillFlame 51. Their missing listing rows are observed; their causes are
not established by these aggregates and must not be invented.

Both backfill services and the projector report `active/running`, with
zero systemd restarts for their current activations. Both last capture
summaries report `complete=false` and `campaign_complete=false`. Pending
bundle markers exist for both shards. At `05:51:38 UTC`, two scheduler
processes were alive (about 51 minutes and 15 minutes elapsed), so an
active systemd unit is not evidence that the campaign completed.

Worker logs repeatedly say `apply with snapshot failed; retrying
first-observation mode`. Latest completed apply reports include 170
and 151 `item.minted` conflicts respectively. Earlier reports also
contain many `listing.created` conflicts. The process is spending time
applying/replaying bundles; the precise cause of the snapshot fallback
and the correctness of conflict handling were not resolved or changed.
No new Telegram session or live source request was initiated for this check.

Recent flood entries show `park_seconds=21`; workers log that a 300-second
park was honored. Host resources at the probe: 4,911 MiB RAM available,
131 GiB disk free, no swap. Containers were running and all published
service ports shown by Docker were on loopback.

## External HTTP observations

Anonymous HTTPS requests made without API keys:

- `/v1/status`, `/v1/collections?limit=1`, `/v1/items?limit=1` and
  `/v1/coverage`: **404**, `text/html; charset=utf-8`.
- `/backend/v1/items?limit=1`: **200**, `application/json`,
  `Cache-Control: no-store`; at `05:49 UTC`, `Lochin-Index-Seq: 1171521`.
  The listed-only request also returned 200 with the same sequence.
- `/coverage`: **200** HTML, but its visible `As of` value was
  `2026-12-12T18:58:56.212Z` and its coverage denominators were unavailable.
  This page is not evidence of current full-universe coverage.

The direct gateway routes are not exposed at the public root. However,
the web application's bounded items proxy is publicly accessible without
a client-supplied key. Therefore “there is no external access to any API
data” is too broad. `web/app/backend/[...path]/route.ts` confirms that the
proxy supplies server-side gateway headers and intentionally allows the
items GET and media-resolve POST routes. The media POST was not exercised.

Verification consisted of existing logs, process/service metadata,
bounded read-only SQL aggregates and anonymous HTTP reads. No application
code or storage schema changed, so Go, race, HTTP-contract and database
mutation/integrity test suites were not run for this status-only check.
