# Web containment and apply audit — 2026-12-14

Owner authorization: temporarily close external `/backend/*` access; close
the whole Lochin host if the browser uses that proxy; leave other hosts and
workers alone. Read-only audit of request logs and bundle retries; recount
items without listings after the then-current applies finish.

Relevant plan requirements reread: sections 6.2.3–6.2.4, 15.6, 16.2–16.4 and
17. The original plan and application code are unchanged.

## Containment applied and verified

- Before containment, an anonymous workstation HTTPS GET to
  `/backend/v1/items?limit=1` returned 200 JSON, with no Access redirect.
- `web/components/ItemGrid.tsx` uses `/backend/v1/items` and
  `/backend/v1/media:resolve` from the browser. The owner-authorized
  whole-host temporary closure therefore applies.
- Cloudflared's applied ingress has exactly `lochin.trqsh.uz` pointing to
  `http://localhost:3000`, then an unmatched-host `http_status:404` fallback.
  No origin Access configuration was present. This does not inventory
  account-wide Cloudflare Access policies, but anonymous API reads were
  demonstrably not being blocked.
- Only `lochin-web` was manually stopped, at
  **2026-12-14 05:57:47.995 UTC / 10:57:47.995 Asia/Tashkent**.
  Container retained, restart policy `unless-stopped`; no deletion,
  image rebuild, firewall, DNS, tunnel, credential or worker change.
- External anonymous verification immediately afterward:

| Method | Path | HTTP | Content type |
|---|---|---:|---|
| GET | `/` | 502 | `text/plain; charset=UTF-8` |
| GET | `/coverage` | 502 | `text/plain; charset=UTF-8` |
| GET | `/backend/v1/items?limit=1` | 502 | `text/plain; charset=UTF-8` |
| GET | `/backend/v1/items?limit=1&listed=true` | 502 | `text/plain; charset=UTF-8` |
| POST | `/backend/v1/media:resolve` | 502 | `text/plain; charset=UTF-8` |
| GET | `/v1/status` | 502 | `text/plain; charset=UTF-8` |

These results establish temporary origin unavailability, not a newly
installed Cloudflare Access application. The site remains stopped; do not
restart it as part of the read-only apply audit. Recovery would be
`sudo docker start lochin-web` only after the owner intends to reopen it
and the desired access policy is in place.

Worker PIDs before and after closure: shard 0 **119100**, shard 1
**119512**, projector **3375788**, all active with zero systemd restarts.
Gateway/container ID `361e2a14c0fc` and cloudflared `e697fb7632dd` continued
running. No other host's configuration was altered.

## Request log visibility

At 05:58:35 UTC, retained Docker stdout/stderr was read without printing environment
variables or secrets:

| Container | Retained log lines | HTTP access-style lines | `/backend` matching lines |
|---|---:|---:|---:|
| `lochin-web` | 5 | 0 | 0 |
| `lochin-testing-gateway-1` | 3 | 0 | 0 |
| `cloudflared` | 95 | 0 | 3 |

The three tunnel matches are origin-unreachable errors at
05:57:51.985 / 05:57:52.384 / 05:57:52.787 UTC for the three backend requests
in the external closure verification above. No earlier `/backend` entry
appears in retained tunnel logs. Successful requests were not recorded as
HTTP access events by these logs. Nginx/Apache access-log directories and
a project `logs` directory are absent.

A subsequent server-originated external HTTPS recheck at 06:03:51 UTC
also returned 502; it adds another known verification request after the
log-count snapshot above.

At 06:39:13 UTC, the retained predecessor container
`lochin-web-before-355bcd4` was also checked: five startup lines, zero
HTTP access-style lines and zero backend matches. Both web containers
were stopped. Tunnel backend error matches then totaled four, exactly
the three initial verification probes and the later server-originated
probe; this does not count successful historical traffic.

**Unknown visitors' request count is unavailable, not zero.** There is no
retained origin HTTP access log from which to derive it. No Cloudflare
plugin is available; browser inspection did not produce authenticated
Cloudflare analytics access. No edge-log count is claimed.

## Current bundle attempts, observed at 05:58–06:02 UTC

| Shard | Current bundle basename | Worker pending retry counter | Scheduler invocation state |
|---|---|---:|---|
| 0 | `bundle-20261214045517.json` | 0 | snapshot attempt failed; first-observation fallback PID 202566 running |
| 1 | `bundle-20261214052815.json` | 0 | snapshot attempt failed; first-observation fallback PID 242692 running |

For each current file, one `apply_bundle_file` call has started **two
scheduler invocations**: one with `-db-snapshot -db-sink`, then one with
`-db-sink` after the logged snapshot failure. The latter is still running.
Retry counter zero is the wrapper's retry count, not the number of
scheduler invocations. It does not establish that all earlier bundles
were applied exactly twice.

At 07:12:23 UTC, both current scheduler command lines still had no
`-loop` flag and no `-db-snapshot` flag. Local/server worker-script
SHA-256 matched
`80e97ea3bb0cc0ff73ab1524358ab90a7423b3ba8aceb35db4e8c78e2ad4030e`.
Both processes' write-call counters increased from earlier probes;
their continued presence is not being mistaken for successful completion.

The retained worker-0 log also includes older pending retry numbers
reaching 3 and a stop after repeated failure, followed by interrupted/restarted
attempts. Old messages do not record the bundle pathname or per-attempt
timestamps consistently, so an exact historic per-file invocation count
cannot be recovered safely from these logs.

Counts from every completed JSON sink report in retained `apply.log`:

| Shard | Completed reports | `item.minted` conflict occurrences | `listing.created` conflict occurrences |
|---|---:|---:|---:|
| 0 | 37 | 61,820 | 1,177,495 |
| 1 | 16 | 11,022 | 26,900 |

These are **occurrences across reports/replays**, not distinct events,
lost-item counts, or the unfinished current invocations' final totals.
All recorded error classes in these completed reports are `conflict` on
those two event types. No conflict policy, IDs, payloads, pacing,
snapshot limits or workers were modified.

There is also replay **across different bundle files**: completed
collection journals are appended to each subsequent bundle's gifts and
listings in `ops/run_backfill.py` (lines 449 and 481–499). The
`--max-collections` bound counts newly processed collections, not all
previous journals replayed into the output. Local and server file SHA-256
both matched
`ed8babff871b4314edf2b0cf7bc34cc93a89d0deae1b0e7b154be4c887d11ec6`.
Thus repeated observation/conflict counts must not be interpreted as
that many invocations of the same bundle pathname.

## After-apply recount

A read-only foreground SSH observer started at 06:00:20 UTC. It tracks
both original pending bundle paths and scheduler processes, including
any replacement process for the same pending bundle. It will recount
distinct active / inactive-only / no-listing-row items in one read-only
repeatable-read snapshot after both original pending applies clear.

**Pending at this checkpoint:** both original bundles are still applying.
The earlier 9,240 no-listing-row count must not be presented as an
after-completion measurement.

No application/schema changes were made. Existing application test suites
were not rerun for a web-container stop and read-only operations. Remote
process states and external HTTP responses were verified directly.
