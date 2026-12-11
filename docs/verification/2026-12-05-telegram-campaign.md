# Telegram multi-collection campaign — 2026-12-05

Scope: Phase 0 Spike A, source implementation `3924faa` on
`codex/spike-a-session-lifecycle`. Prerequisite source/privacy checkpoint:
[PR #10](https://github.com/lochin-app/lochin/pull/10), commit `98834dd`.
Campaign implementation: [PR #11](https://github.com/lochin-app/lochin/pull/11).
PR #10 was observed merged as `89341b7` during the evidence follow-up; PR #11
was then retargeted to `main`. This work did not merge either PR.

## Live run

The operator confirmed one dedicated account, signed in at hidden prompts in a
separate workstation PowerShell terminal and shared the aggregate completion
summary. Phone/code/2FA stayed outside chat, source and reports. The helper used
one transient memory session, with entity/update persistence disabled, and
confirmed logout. No session file/string or source payload was persisted.

Command:

```powershell
.\.venv\Scripts\python.exe ops/measure_telegram_campaign.py --output docs/verification/2026-12-05-telegram-campaign-1rps.json
```

The report window is `2026-12-05T16:11:23Z`–`16:21:53Z`, including interactive
login/catalog setup and logout. The measured callback lasted **605.924925 s**;
the mixed stage lasted **600.002691 s**. Windows AMD64, 12 logical CPUs,
Python 3.12.10, Telethon 1.46.0/client layer 233; Go checks used 1.26.11.
Stable egress was an operator instruction, not independently measured.

The [closed aggregate report](2026-12-05-telegram-campaign-1rps.json) has SHA-256
`c3a28221f6666dc9fe7935dddd74a357923af947d444e3eab61dfac925663721`.
The terminal's separate exit record was **0**, with `logout=confirmed`.
No repeat source request was made during report validation.

| Observation | Result |
|---|---|
| Target shared start rate | 1 request/s |
| Actual overall start rate | 0.886528 request/s |
| Minimum observed start spacing | 1.000006 s |
| Total profiled source reads | 538 of the 606-read cap |
| Discovery | 1 catalog + 5 successful resale pages |
| Measured reads | 532; 133 successful reads per method |
| Observed source/schema errors or flood waits | 0 |
| Selected and successfully exercised cohort | 5 collections; 10 detail items; 10 value-info items |
| Requested and actual resale page sizes | requested 100; observed min/max 100/100 |
| Measured catalog modes | 67 full reads; 66 conditional reads |

Successful RPC duration excludes pacing and subsequent public-field validation:

| Method | n | p50 ms | p95 ms | p99 ms | max ms |
|---|---:|---:|---:|---:|---:|
| Catalog (full/conditional mixed) | 133 | 490.976 | 1291.932 | 2998.515 | 3307.285 |
| Resale (first page, limit 100) | 133 | 994.460 | 2612.630 | 6208.841 | 6549.821 |
| Unique gift | 133 | 174.637 | 1158.767 | 4452.395 | 4935.383 |
| Value info | 133 | 164.436 | 890.267 | 1492.351 | 1973.684 |

Quantiles are nearest-rank descriptions of these 133 successful calls, not
production tail estimates. Interleaving and requests slower than one second
prevented the sequential client from sustaining the configured start rate.
Zero observed flood waits does not establish an upstream ceiling. Conditional
and full catalog timings are combined, not a full-catalog-only distribution.

## Verification

Offline `--check` passed for the actual saved report, including closed shape,
pin digests, configured bounds, call accounting, balanced interleaving, stage
spacing/rate, cohort counts and explicit incomplete-Spike-A conclusions.
An independent calculation checked the 538 = 1 + 5 + 4 × 133 read accounting
and the achieved start rate from first/last starts. The source report is
unsigned; hashing/replay validate integrity/consistency, not authenticity.

Local Go vet/unit, all 198 Python contracts (including actual gateway
HTTP/OpenAPI and 14 new campaign tests), Telegram/TON reference checks and
whitespace passed before the live run. The evidence follow-up adds one test
that replays saved campaign reports; its final suite count is recorded in the
progress log. The staged tool publication Gitleaks scan found no leaks.

Source `3924faa` passed
[PR CI](https://github.com/lochin-app/lochin/actions/runs/47540706987) and
[push CI](https://github.com/lochin-app/lochin/actions/runs/47540662006):
Windows and Ubuntu contracts/unit checks, Linux race detector and the isolated
full-platform job. The platform includes HTTP, rollback-only PostgreSQL
constraints, fresh-database migration replay and deployed synthetic-source
checks. These are CI results; no new dedicated-server run is claimed here.
The original plan, applied migrations, baseline report and Go source are unchanged.

## Remaining Spike A gates

This is one ten-minute, 1-rps, single-account, single-workstation trial on five
catalog-order resale-eligible collections and ten detail/value items. It does
not represent the complete catalog, multi-page sweeps, all production method
frequencies, different traffic periods, multiple accounts or stable-IP proof.
There is no KMS-backed session custody or persistent session pool.

Required next evidence: repeated representative trials, reviewed higher-rate
stages with first-wait stopping, measured polling demand/headroom, safe-budget
and session-count decision, persistent encrypted session lifecycle and the
planned four dedicated sessions/account-versus-IP assessment. Do not multiply
this account's measured throughput by an assumed session count. All complete
Phase 0 gates remain open; safe rate/session count stay null and
`spike_a_complete=false` is preserved.

## Subsequent scope decision

After reviewing this result, the owner accepted one dedicated account as
sufficient for current Phase 0 planning. [ADR 0025](../decisions/0025-single-account-telegram-budget.md)
and the amended plan remove additional accounts and further trials as
prerequisites for accepting this baseline. The limitations above describe what
the trial measured; they remain valid. The raw report and its hash are unchanged.
Production capacity and persistent-session security are still unverified work.
