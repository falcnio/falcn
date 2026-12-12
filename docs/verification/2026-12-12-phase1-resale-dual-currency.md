# Phase 1 Telegram resale dual-currency fix — verification (2026-12-12)

Uncommitted (per lane instruction; not committed by this lane).
Files changed by this lane only:

- `services/tg-ingest/lochin_tg_ingest/adapter.py` (`sanitize_listing` + docstring only)
- `tests/contract/test_tg_resale_adapter.py` (new cases)
- `docs/verification/2026-12-12-phase1-resale-dual-currency.md` (this doc)

`resale_adapter.py`, Go code and shared docs were not edited. Note on
tree state: this lane ran in-tree in `D:\repos\lochin` as found on
branch `fix/compose-broker-publish` (HEAD `fd1abac`); the spawning lane
stated `phase1-round4`. `phase1-round4` is an ancestor of the as-found
HEAD and the two files above are identical between the branches
(`git diff phase1-round4..HEAD` on them is empty), so the uncommitted
change applies unchanged to `phase1-round4`. This lane did not switch
branches.

## Problem (server diagnostic, 2026-12-12)

Live Telegram resale gifts carry `resell_amount` with **two** entries on
every gift: one `StarsAmount` and one `StarsTonAmount` — e.g. 459 STARS
alongside 9_000_000_000 nanoGRAM, 396 vs 7_770_000_000, 509 vs
10_000_000_000 (a consistent ~51 STARS/TON ratio). These are the same
offer expressed in both currencies (dual representation), not two
offers. (Amounts quoted here are public listing amounts from the trial
diagnostic, cited as dual-representation evidence only; no personal
data of any kind is recorded — no sender/recipient/message, bidder or
owner identities were or are persisted.)

The previous `sanitize_listing` failed closed unless
`len(amounts) == 1`, so every live page failed sanitization (trial:
`pages_fetched=0`, sanitization error).

## Fix semantics (`adapter.Adapter.sanitize_listing`)

Burned check and `sanitize_gift` run first, unchanged; the emitted wire
shape/keys are unchanged (the downstream `normalize_listing` closed
shape still applies). Only the `resell_amount` handling changed:

| Input | Result |
|---|---|
| `resell_amount` is `None` or `[]` | `[]` (not listed; no fabricated price) |
| exactly one `StarsAmount` | STARS wire (existing behavior preserved) |
| exactly one `StarsTonAmount`, no `StarsAmount` | GRAM wire |
| one `StarsAmount` + one `StarsTonAmount` (either order) | single STARS wire — deterministic StarsAmount preference; entry order is never used |
| 2x `StarsAmount` or 2x `StarsTonAmount` | `AdapterError` (ambiguous duplicate) |
| any unknown entry type, anywhere in the list | `AdapterError` (fail closed, schema discipline) |
| non-list `resell_amount` | `AdapterError` |

**Validation-before-preference:** every entry is fully validated before
the preference is applied — constructor id via `expect()` against the
schema pin, integer amount range (`±2^62`), `amount >= 1`, and
`nanos == 0` for `StarsAmount` — including the non-chosen entry. This
is deliberately at least as strict as the minimum considered
(constructor + `amount >= 1` for the non-chosen entry): a corrupt dual
fails closed rather than passing on the chosen entry alone. In the
dual case the validated STARS entry is chosen; the validated TON entry
is not emitted, so `resale_adapter.py` needs no change — its
duplicate-within-page check (key `slug + market`) stays correct because
sanitize returns at most one wire per gift.

## Tests added (`tests/contract/test_tg_resale_adapter.py`)

Direct `Adapter.sanitize_listing` cases (`SanitizeListingDualCurrencyTests`,
real Telethon TL types via the existing `make_gift` fake builder):

- dual entries `[StarsTonAmount(9_000_000_000), StarsAmount(459)]` and
  reversed order -> one STARS wire, `price_native="459"`
- only `StarsTonAmount` -> GRAM wire; only `StarsAmount` -> STARS wire
- `None` and `[]` -> `[]`
- duplicate 2x `StarsAmount` and 2x `StarsTonAmount` -> `AdapterError`
- unknown entry type alongside a valid entry -> `AdapterError`
- dual with corrupt non-chosen entry (wrong `CONSTRUCTOR_ID` on the
  `StarsTonAmount`) -> `AdapterError` (validation-before-preference)

Source-level cases (`ResalePageSourceTests`, existing style):

- dual-currency gift through a page -> exactly one STARS listing
- duplicate `StarsAmount` through a page -> `ResaleSanitizationError`
  (typed, no secret leakage)

## Test evidence (2026-12-12, this workstation)

Interpreter: `.venv` Python 3.12.10, Telethon 1.46.0 (pinned). Offline
fakes only — no network/live calls, no DB.

- Baseline (pre-change): `Ran 37 tests … OK` for
  `tests.contract.test_tg_resale_adapter tests.contract.test_tg_live_trial`.
- Post-change:
  `.venv\Scripts\python.exe -m unittest tests.contract.test_tg_resale_adapter tests.contract.test_tg_live_trial`
  — **Ran 46 tests OK** (34 resale-adapter incl. the 9 new cases +
  12 live-trial). Resale file alone: `Ran 34 tests … OK`.

NOT RUN by this lane: any live Telegram request (the fix is proven
against the server diagnostic numbers via offline TL fakes; a bounded
live trial re-run is the integrating lane's step), Go tests/vet
(no Go touched).

## Remaining step

Re-run the bounded live trial on the server: pages should now fetch
and sanitize (one STARS listing per listed gift) instead of failing at
`pages_fetched=0`. If a future upstream shape adds a third amount type,
this sanitizer fails closed on it by design until the pin/schema is
deliberately extended.
