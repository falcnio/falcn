# Fragment purchase boundary verification

Date: 2026-12-04 (Asia/Tashkent). Baseline: `0dbf2ba` plus the existing
release-auction worktree changes. The baseline passed Go vet/tests and all 95
Python contracts before this slice. Existing changes and original requirements
were preserved; the complete plan was read before implementation.

## Scope and source evidence

Phase 0 synthetic/offline parser validation for `fragment.getCollectibleInfo`.
Reread plan §6.2.1, §6.6, §7.2–7.3, §16, §18 and §20.2/§20.4 after the piece.
Official method, constructor and Fragment-flow documentation were reviewed on
2026-12-04; links and unit/visibility decisions are in
[ADR 0011](../decisions/0011-fragment-purchase-facts.md).

No live Telegram request, login, personal fixture, public route or database/event
publication was added. The three synthetic records keep exact source fiat/crypto
units. Crypto scale/formatting remain null. The existing protocol and fiat pins,
recorded fixtures, original plan and applied migrations are unchanged.

## Windows checks

```powershell
go vet ./...
go test -count=1 -cover ./...
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify --watchlist api/upstream/telegram-auction-watchlist.json --pin api/upstream/telegram-auction-schema-pin.json
.\.venv\Scripts\python.exe -m unittest discover -s tests/contract -q
go test ./libs/sources -run '^$' -fuzz '^FuzzCollectiblePurchaseJSON$' -fuzztime 5s -parallel 2
git diff --check
git diff --exit-code -- lochin-project-plan.md ops/postgres
```

All passed, including 105 Python tests and the actual HTTP/OpenAPI suite.
Source-library statement coverage: 85.3%. A two-worker fuzz smoke run completed
2,179 executions without failure; it is limited smoke evidence. Five batches of
1,000 replays with a reused adapter averaged 0.0486, 0.0569, 0.0658, 0.0695 and
0.0585 ms per synthetic replay on Windows AMD64 / Python 3.12.10 / 12 logical
CPUs. This is in-memory fixture processing, not source latency or an SLO.

Checks cover exact signed-64 integers, known/unknown fiat scales, zero versus
missing values, source crypto units without alias/scale guesses, canonical
request identifiers, missing/future/invalid dates, method/input/response IDs,
extra/private/duplicate/case-aliased nested JSON, type/digest/pin/dataset tampering,
poisoned SDK private properties and safe offline CLI output. Synthetic labels
cannot be changed to recorded/live labels by the replay tool.

## Dedicated Ubuntu source package

The allow-listed archive contains 151 source files and no `.env`, key, session,
tool environment or prior verification log. SHA-256:
`df83e1d4c255dad0b176665bbc24d19e22de77ecdc82de877007cd77b55475b1`.
The [runner](2026-12-04-telegram-collectibles-server.sh) validates the archive and
every source-file hash before testing the isolated `lochin-testing` stack.
Evidence-only documentation is added after packaging; parser/fixture source is
unchanged. Host verification stays enabled and the temporary owner-only SSH-key
copy stayed outside source archives, containers and version control.

Dedicated Ubuntu verification exited **0** at `2026-12-04T12:00:52Z` on two
CPUs / approximately 8 GiB RAM. All 105 Python contracts passed, including a
temporary real HTTP gateway and all three offline purchase replays. The runner's
network-disabled Go SDK container passed `go vet ./...` and
`go test -race -count=1 ./...` against read-only source mounts. Full Docker builds,
rollback-only existing-database integrity, fresh-database migration replay and
deployed source fixture checks passed. All eight services were running with
published ports bound only to loopback. No volume reset or applied migration
change was performed. This verifies an isolated test stack, not production.

The [complete output](2026-12-04-telegram-collectibles-server.txt) and exact
runner are retained. The temporary public SDK and owner-only SSH-key copy were
removed after verification; the original user key stayed outside the repository.
No remote CI run, commit, PR publication or live Fragment integration is claimed.

## Remaining gates

No live compatibility, sustained source budget, cryptographic chain-sale proof,
production freshness, name coverage, encrypted identity lifecycle or MVP/Phase 0
completion is claimed. Runtime quarantine/source metrics/alerts, public-visibility
policy and all complete source/media/filter/compliance spike gates remain open.
