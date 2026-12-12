# Phase 1 TG live-trial runner — offline evidence (2026-12-12, Lane 3)

Status: **code-complete and offline-tested; NOT executed live.** No Telegram
auth, broker call or network occurred in this session (owner directive:
offline tests only, dry-run default). The runner is executed later, on the
dedicated server, by an operator after the prerequisites below are met.

## Files

| File | Change |
|---|---|
| `ops/run_telegram_trial.py` | NEW bounded trial runner (dry-run default) |
| `tests/contract/test_tg_live_trial.py` | NEW offline contract tests (12 tests) |
| `services/tg-ingest/lochin_tg_ingest/resale_adapter.py` | **unchanged** — no contract fix was required; `ResalePageSource`, `TokenBucket`, `MemorySessionProvider`/`BrokerSessionProvider` already expose everything the runner needs |

Work is left uncommitted on `phase1-live-wiring` for lane integration.

## Behaviour

- **Default (no `--live`):** prints the exact plan JSON (bounded collections,
  limits, 1 rps/one-in-flight pacing, session mode, snapshot presence) and
  exits 0. No client is constructed and no network is touched; importing the
  runner does not import Telethon (tested in a subprocess).
- **`--live`:** refuses with exit 2 and static reasons (zero network, factory
  spy-verified) unless every guard in the table passes. On success it pages
  each collection sequentially through `ResalePageSource` (adapter sanitizes;
  shared 1 rps bucket, one in flight), accumulating **aggregates only**:
  per-collection pages/listings/distinct counts, typed error counts
  (`flood_wait`/`timeout`/`protocol`/`sanitization`/`validation`/`source`),
  coverage inputs, elapsed seconds and achieved rps. Listings themselves are
  never written; no session material, token, API secret or raw TL payload can
  enter the report (all diagnostics are static strings).
- A flood wait stops the **whole trial** with outcome `flood_wait_stopped`
  (provider seconds recorded, no retry). Other errors are isolated per
  collection. `--max-pages` (per collection), `--max-listings` (trial-wide)
  and `--max-seconds` are hard stops. SIGINT / injected stop still writes the
  summary (`interrupted`).
- Coverage: with `--snapshot` (completeness shape, see below) the report
  carries `issued`, snapshot-known distinct, observed distinct,
  known-after distinct and a gap estimate mirroring `libs/completeness`
  (in-supply filtering only; `availability_remains` is never a denominator).
  Without a snapshot entry, or with `issued: null`, the status is
  `denominator_unavailable` and the gap stays null — never invented.

Exit codes: `0` dry-run plan or live `completed`; `2` refused before any
network (guards, connect failure, unwritable output); `3` live trial stopped
early (flood wait, interruption, time/listings cap) with report written.

## Guard table (--live requires ALL)

| Guard | Requirement | Failure |
|---|---|---|
| Confirm | env `LOCHIN_TRIAL_CONFIRM=1` exactly | exit 2 |
| Session explicit | `--session broker\|memory` | exit 2 |
| Broker binding | `--broker-url` loopback http origin (`127.0.0.1`/`localhost`/`::1`, no userinfo/query/fragment), `--subject-id` UUIDv4, `--envelope-path` given | exit 2 |
| Custody token | env `LOCHIN_CUSTODY_TOKEN`, 32–512 chars, no whitespace/control (re-validated by `BrokerSessionProvider`) | exit 2 |
| Memory session | session string from env `LOCHIN_TELEGRAM_SESSION_STRING` or `--session-string-file` **outside the checkout**; the runner never logs in interactively | exit 2 |
| API credentials | `LOCHIN_TELEGRAM_API_ID`/`LOCHIN_TELEGRAM_API_HASH` env, or `--credentials-file` (probe shape, outside checkout) | exit 2 |
| Bounds explicit | `--max-collections` (1..1000) and `--max-pages` (1..1000) on the CLI; `--max-listings`/`--max-seconds` default 20000/900 but always hard caps; `--page-size` ≤ adapter cap 200 | exit 2 |
| Collections | ≥1 valid `{gift_id, slug_prefix}` (observed prefix, case preserved; duplicates refused) from `--collections-file` and/or repeatable `--collection GIFT_ID:PREFIX` | exit 2 |
| Output | `--output` inside `--results-dir`, new file (exclusive create) | exit 2 |
| Snapshot (optional) | strict shape below; malformed input fails closed before network | exit 2 |

Snapshot JSON: `{"schema_version":1,"collections":[{"gift_id":"…","issued":int|null,"known_nums":[int]}]}`.

## Exact operator sequence (dedicated server; NOT run here)

Prereqs staged **outside** the checkout (e.g. `~/lochin-secrets`, mode 0700):
sealed envelope, `collections.json`, optional `snapshot.json`, credentials.
Results dir outside the checkout, e.g. `/home/ubuntu/lochin-trial-results`.

```sh
cd /home/ubuntu/lochin-testing
mkdir -p /home/ubuntu/lochin-trial-results

# 1) Dry-run first: prints the plan, constructs no client, exits 0.
.venv/bin/python ops/run_telegram_trial.py \
  --session broker --broker-url http://127.0.0.1:8091 \
  --subject-id <UUIDv4> \
  --envelope-path /home/ubuntu/lochin-secrets/session-envelope.json \
  --api-id-env LOCHIN_TELEGRAM_API_ID --api-hash-env LOCHIN_TELEGRAM_API_HASH \
  --collections-file /home/ubuntu/lochin-secrets/collections.json \
  --snapshot /home/ubuntu/lochin-secrets/snapshot.json \
  --max-collections 2 --max-pages 3 --max-listings 500 --max-seconds 300 \
  --results-dir /home/ubuntu/lochin-trial-results \
  --output /home/ubuntu/lochin-trial-results/trial-$(date +%Y%m%d-%H%M%S).json

# 2) Live: same command plus --live, secrets only via environment.
LOCHIN_TRIAL_CONFIRM=1 LOCHIN_CUSTODY_TOKEN='<from secret store, >=32 chars>' \
LOCHIN_TELEGRAM_API_ID='<id>' LOCHIN_TELEGRAM_API_HASH='<hash>' \
.venv/bin/python ops/run_telegram_trial.py --live [same args as step 1]
# exit 0 = completed, 3 = stopped early (report written), 2 = refused (no network)
```

Memory-mode alternative: replace `--session broker …` with `--session memory`
plus env `LOCHIN_TELEGRAM_SESSION_STRING` (or `--session-string-file` outside
the checkout); no broker is contacted in that mode. Broker default address
`127.0.0.1:8091` is `services/custody/cmd/broker`’s default — confirm the
deployed broker address and pass it explicitly via `--broker-url`.

## Test evidence (offline, this session)

```
.venv\Scripts\python.exe -m unittest tests.contract.test_tg_live_trial tests.contract.test_tg_resale_adapter
Ran 37 tests in ~1.0s — OK   (12 new trial tests + 25 resale-adapter tests)
.venv\Scripts\python.exe -m py_compile ops\run_telegram_trial.py tests\contract\test_tg_live_trial.py  (clean)
```

New coverage: dry-run exits 0 with spy factory never called; `--live` without
confirm / without explicit bounds / with short token / with non-loopback broker
/ with output outside results dir exits 2 with zero constructions; fake
multi-page two-collection aggregates (pages/listings/distinct, achieved rps
1.0 at fake-clock 1 s spacing); flood-wait stop (no retry, next collection
`not_run`); snapshot gap estimate (issued 10, known {1,2,3}, observed {1,2,4}
→ gap 6) and `denominator_unavailable` paths; page/listings/time caps;
per-collection error isolation; stop-requested interruption; malformed
collections/snapshot fail closed; end-to-end live `main` writes an exclusive
report and a rerun to the same path is refused. Reports were asserted free of
`PRIVATE_SECRET_*` sentinels (sender/recipient/message/owner/host/bidder
poisoned fakes), listing slugs, the fake session string and the API hash.
Manual CLI checks: dry-run printed the plan (exit 0); `--live` without
confirm/env printed refusal reasons and exited 2.

Method note: achieved-rps spacing is sampled at page return (the bucket may
sleep inside `resale_page`, so pre-call sampling understates spacing; with
instantaneous fakes the two coincide, and live fetch durations are reported
only as this aggregate, not as start timestamps).

## Remaining prerequisites (not done here)

- Deployed custody broker on server loopback with the subject provisioned.
- Sealed Telegram session envelope (operator provisioning; custody before
  persistence — this runner only projects it into memory via the adapter).
- Custody token (≥32 chars) and API credentials available to the operator
  environment on the server only; never in the checkout/container/image.
- `collections.json` from observed slug prefixes (no guessed prefixes) and,
  optionally, a completeness snapshot with real `issued` denominators.
- **Explicit owner approval** for the live run (`LOCHIN_TRIAL_CONFIRM=1` is
  set by the operator at run time; nothing in this lane authorizes live use).
- Results directory outside the checkout with space for the aggregate report.

No live compatibility, rate ceiling, coverage completeness or deployment is
claimed by this lane; those remain operator-measured on the server run.
