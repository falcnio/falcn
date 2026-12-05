# Bounded Telegram budget measurements

## Multi-collection campaign (next Spike A measurement)

The original short baseline below stays replayable and unchanged. The next
tool, `ops/measure_telegram_campaign.py`, prepares a longer mixed workload on
one transient dedicated session. On 2026-12-05 the owner accepted the recorded
baseline with the one available dedicated account. Additional accounts are not
required for the current scope; see [ADR 0025](../../docs/decisions/0025-single-account-telegram-budget.md).

First inspect the request budget offline:

```powershell
.\.venv\Scripts\python.exe ops/measure_telegram_campaign.py --plan
```

The default is **600 seconds at 1 request/s**, five observed collections, two
selected items per collection and resale first pages requested with `limit=100`.
The hard read cap is **606**, including the initial catalog and five discovery
pages. The callback deadline is 696 seconds; login, the initial catalog read and
logout are outside that deadline. RPCs have a 15-second timeout. OS suspension
can delay timers/cancellation, so recorded elapsed time is not clamped to the
configured deadline. Do not suspend the workstation during a trial.

Use the existing external credentials and stable workstation egress. Sign in
only through hidden terminal prompts; do not enter account data in chat:

```powershell
.\.venv\Scripts\python.exe ops/measure_telegram_campaign.py --output docs/verification/2026-12-05-telegram-campaign-1rps.json
```

The output must be new. No session file/string, account identifier, owner,
original gift details, bidder, raw response or gift identity is retained.
Memory-only login, disabled entity/update persistence, safe errors and attempted
logout reuse the existing helper. A timeout, auth failure, malformed response or
flood wait stops the entire campaign, including later rate stages. Respect any
reported wait; do not switch accounts or retry automatically.

Discovery uses the first five distinct catalog entries with observed resale
stock, not guessed slugs or issued supply. Each page must supply at least two
distinct valid items; insufficient data ends the run without silently reducing
the requested cohort. Measured calls interleave catalog, resale, detail and
value info. Catalog reads alternate full and conditional hashes. Resale reads
rotate collections; detail/value reads rotate the exact discovered items. Only
the first page is read, with no pagination sweep or media request.

The report retains aggregate per-method timings/counts, per-stage elapsed time,
achieved overall start rate, minimum start spacing and actual distinct targets
successfully measured. Requested page size and observed min/max returned sizes
are separate. A selected ten-item cohort does not assert that every item was
successfully measured before a stop. Successful RPC percentiles use nearest rank
and exclude pacing/validation; absent samples stay null. Single-error partial
reports preserve the actual profiled read count.

```powershell
.\.venv\Scripts\python.exe ops/measure_telegram_campaign.py --check docs/verification/2026-12-05-telegram-campaign-1rps.json
```

This is offline shape/semantic validation, not proof of the observations. Rates
are bounded to increasing integers 1–3, stages to 60–1800 seconds and the planned
combined stage window to one hour. Higher stages are opt-in and never start
after a failure; inspect the default trial before choosing a subsequent trial.
The default mixed workload is preliminary, not representative of every production
method frequency, collection or traffic condition.

The owner accepts the recorded campaign as the current single-account Spike A
planning baseline. Use one active session, one in-flight read and a shared
configured 1-rps cap across the four profiled methods. This is a development
policy, not measured safe capacity. Additional accounts and further live trials
are not prerequisites for this scope acceptance. If the sole account receives a
wait, stop and respect it; unavailable data stays delayed/unavailable.

Historical `safe_rate_rps`/`required_session_count` remain null and
`spike_a_complete` remains false in the raw experiment report. Production
headroom/demand, higher-rate or multi-account claims require separate evidence.
KMS-backed session custody is still required before persistent sessions. No new
account, authorization session or egress rotation may manufacture extra capacity.

The current Telethon stable session/error documentation was reviewed on
2026-12-05; it identifies itself as 1.45.0, while this checkout pins 1.46.0.
Offline tests therefore also use actual installed 1.46.0 SDK objects. References:
[session persistence](https://docs.telethon.dev/en/stable/concepts/sessions.html),
[flood waits](https://docs.telethon.dev/en/stable/concepts/errors.html) and the
[official resale method](https://core.telegram.org/method/payments.getResaleStarGifts).

## Original short baseline

This is a partial Phase 0 Spike A experiment for plan §6.2.2 and §20.2. It
measures four official read methods on one transient dedicated session. It does
not establish safe production capacity, provision encrypted persistent sessions,
or infer a required session count. The original four-session prerequisite was
superseded by ADR 0025; the historical measurement reports remain unchanged.
The plan's proposed
session rates remain estimates until representative sustained measurements exist.

## Run once from the workstation

Use the protected external development configuration described in
[source checks](source-checks.md). Keep credentials, phone, login code and 2FA
password out of command arguments and chat. From `D:\repos\lochin`:

```powershell
.\.venv\Scripts\python.exe ops/measure_telegram.py --output docs/verification/2026-12-03-telegram-budget.json
```

Enter the dedicated account's login details only at the hidden terminal prompts.
Use a stable network egress throughout the experiment; the operator is
responsible for this. Do not rotate IPs, switch accounts to bypass a wait, or
create accounts automatically. The tool does not discover or record your public
IP and cannot verify stable egress.

The output path must be new. Existing evidence and credentials cannot be
overwritten, and output beneath `api/` or `ops/` is refused. A later authorized
run needs a different report filename. Do not repeatedly rerun this command to
force a successful outcome.

The terminal prints a short aggregate summary. Share only that summary when
requested. The report is a closed aggregate JSON object: method counts, timing,
rate configuration, safe failure codes, wait duration, schema/currency pin
digests, client layer, machine OS/architecture/CPU count and logout status. No
raw TL frames, gift facts, slugs, gift identifiers, account or owner identities,
original sender/recipient/message data, credentials or session strings are
written. Response compatibility is checked with the existing public-field
adapters before successful calls count toward the latency sample.

## Bounds and workload

| Setting | Default and meaning |
|---|---|
| Target rates | `1,3` requests/s, increasing stages; a single session gate applies across all four methods |
| Samples | 20 calls per method at each rate, with methods measured sequentially |
| Read-call cap | 162: one catalog discovery call, one resale discovery call, then `4 × 2 × 20` measured calls |
| Callback window | 180 seconds after the initial catalog discovery returns; includes resale discovery and pacing |
| Measurement RPC timeout | 15 seconds, shortened to the remaining callback window |
| Initial catalog timeout | 30 seconds, outside the callback window |
| Session | One `MemorySession`; no exported or persistent session, entity persistence or incoming updates |
| Retry behavior | No automatic request retry, reconnect or flood-wait sleep; the experiment stops on a failure |

The read-call count covers only the four profiled source methods. Connection,
authentication, protocol housekeeping and logout RPCs are outside that count.
Login prompts and logout are outside the callback window, so 180 seconds is
not a total process-duration guarantee.

Discovery makes a full `payments.getStarGifts(hash=0)` read, selects one observed
collection with resale stock, and requests its first resale page with `limit=1`.
The exact observed gift slug supplies the detail and value-info requests; no
slug prefix, gift number or identifier is guessed. The fixed measured workload
is:

- `payments.getStarGifts`: conditional hash from the most recent catalog
  response; a constructor-checked not-modified response is valid.
- `payments.getResaleStarGifts`: the same collection, first page, `limit=1`,
  `attributes_hash=0`; the first listed gift can change during the run.
- `payments.getUniqueStarGift`: the exact item selected during discovery.
- `payments.getUniqueStarGiftValueInfo`: that same exact observed slug.

No subsequent resale pages, broad inventory scan or media downloads are made.
Catalog checks may mostly return not-modified; this does not measure full-catalog
transfer cost. Resale pages of one item do not model production pages of 100.

Optional arguments are deliberately bounded: `--rates` accepts one to three
distinct increasing integers from 1 through 3; `--samples` accepts 2 through 20;
`--duration` accepts 10 through 300 seconds. The cap is always
`2 + 4 × rate_count × samples`. Even a permitted configuration may end at its
deadline before every row runs. These settings do not implement the production
adaptive scheduler, token-bucket pool, session reassignment or listener sessions.

## Interpret the aggregates

Each report row is one method at one target rate. The shared monotonic gate
spaces request starts by at least `1 / target_rps`; it does not accumulate
credits or issue catch-up bursts after a slow call. Calls remain sequential, so
network latency can prevent the target rate from being reached.

The tool uses the monotonic high-resolution `perf_counter` clock and rechecks
the required start time after every wake, since an operating-system timer can
wake early. The first recorded `2026-12-03-telegram-budget.json` baseline predates
that correction and used a 15.625 ms-resolution Windows clock. Its nominal rates
and quantized timings are retained as observed, with no claim of strict spacing.

- `achieved_start_rps` is `(attempts - 1) / (last_start - first_start)` and is
  null with fewer than two attempts.
- `successes_per_second` is successful calls divided by the entire row's elapsed
  time, including pacing and validation. It is distinct from the start rate.
- `success_latency_ms` measures successful RPC duration, excluding pacing and
  subsequent adapter validation. p50, p95 and p99 use nearest rank: the sorted
  value at `ceil(percentile × success_count)`. `max` is the largest success
  duration; all four values are null when there are no successful samples.
- `attempts`, `successes` and `errors` preserve partial work. Later rows remain
  `not_run` after the first stop. A failed response or timeout contributes an
  error, not a successful latency observation.
- Discovery timings are separate from measured rows. UTC timestamps identify
  the run; the monotonic clock drives pacing and elapsed durations.

With only 20 successful observations, p99 is the observed maximum. These are
small-sample descriptive statistics, not stable tail-latency estimates. Compare
configured and achieved rates before interpreting any result.

## Stops, cooldown and cleanup

The first flood wait, authentication failure, timeout, invalid response or
deadline stops further profiled reads. The report retains the active method,
partial counts and allow-listed error code. Known wait errors retain their
reported seconds. Respect the entire wait plus jitter before any new attempt;
the tool neither sleeps and retries nor resumes the experiment automatically.
Login rate-limit codes without a numeric duration also require stopping and
reviewing account status rather than repeatedly requesting codes.

An `auth_quarantined` outcome means the operator must resolve authorization or
account health before a new experiment. No account is recreated or replaced
automatically. A deadline is a bounded incomplete experiment, not a successful
rate test. Generic failure reports intentionally omit exception text because it
can contain private request or response data.

After successful authentication, cleanup attempts logout with a 15-second
timeout, then disconnects. `logout=confirmed` means Telegram acknowledged
logout. `unconfirmed` means cleanup was attempted without confirmation; review
the dedicated account's active sessions through Telegram before using it again.
`not_needed` means successful authentication was not reached. Memory-only
storage does not prove remote authorization was revoked when logout is
unconfirmed.

## Validate a saved report offline

```powershell
.\.venv\Scripts\python.exe ops/measure_telegram.py --check docs/verification/2026-12-03-telegram-budget.json
```

This makes no provider requests and needs no login. It checks the closed schema,
configuration bounds, row ordering and count consistency. It validates report
structure, not the truth of an externally edited report or source availability.
The live command exits 0 only when its bounded experiment completed; partial
or failed live outcomes exit 2. Offline validation exits 0 for a structurally
valid report even when its recorded experiment was incomplete.

One workstation, account, collection and detail/value item cannot establish
per-account versus per-IP limits, sustained safe capacity, production freshness,
multi-session scaling, inventory completeness or a session-count decision.
Zero observed flood waits at these settings supplies no upper-limit evidence.
`safe_rate_rps` and `required_session_count` remain null, and
`spike_a_complete` remains false in every report. Longer representative tests,
the encrypted persistent session lifecycle and the remaining Phase 0 gates are
still required.

References: [Telegram errors and required waits](https://core.telegram.org/api/errors),
[Telethon client retry and timeout settings](https://docs.telethon.dev/en/stable/modules/client.html),
[Telethon RPC errors and variable limits](https://docs.telethon.dev/en/stable/concepts/errors.html),
[memory sessions and entity persistence](https://docs.telethon.dev/en/stable/concepts/sessions.html),
[catalog](https://core.telegram.org/method/payments.getStarGifts),
[resale](https://core.telegram.org/method/payments.getResaleStarGifts),
[detail](https://core.telegram.org/method/payments.getUniqueStarGift), and
[value info](https://core.telegram.org/method/payments.getUniqueStarGiftValueInfo).
