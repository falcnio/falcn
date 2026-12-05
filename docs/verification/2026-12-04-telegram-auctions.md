# Release-auction aggregate verification

Date: 2026-12-04. Baseline: `0dbf2ba` plus the local auction worktree changes.
Scope: Phase 0 public aggregate parser/contracts and bounded opt-in tooling.
No live Telegram auction request, login or sustained experiment was performed.

The complete requirements plan was read. Relevant sections reread after this
piece: §6.2.1, §6.5, §7.7, §16, §18, §20.2 and §20.4. The original plan,
existing recorded fixtures, original schema pin and applied SQL migrations are
unchanged. No public route or database/event publication is added.

The official machine-readable schema was fetched once at
`2026-12-04T01:57:41Z`. The original 38-symbol selection was unchanged; the new
ten-symbol auction selection is
`ae1ad74d97ada21e8d7540090970e2333594ef2472eaa435496b732dc436d961`.
Its source document digest and retrieval time are in
[`telegram-auction-schema-pin.json`](../../api/upstream/telegram-auction-schema-pin.json).

Windows verification passed:

```text
go vet ./...
go test -count=1 -cover ./...
python ops/telegram_schema_watch.py verify
python ops/telegram_schema_watch.py verify --watchlist api/upstream/telegram-auction-watchlist.json --pin api/upstream/telegram-auction-schema-pin.json
python -m unittest discover -s tests/contract -q
go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
go test ./libs/sources -run '^$' -fuzz '^FuzzGiftAuctionJSON$' -fuzztime 5s -parallel 2
git diff --check
git diff --exit-code -- lochin-project-plan.md ops/postgres
```

All 95 Python contracts passed, including the actual HTTP/OpenAPI suite. Go
source-library statement coverage was 84.2%. The fuzz smoke run completed
324,952 executions with two workers. It provides limited fuzz evidence only.
Active-fixture in-memory replay averaged 0.073–0.079 ms per replay in five
1,000-iteration batches with a reused adapter, on Windows AMD64 / Python 3.12.10 /
12 logical CPUs. Those averages are not RPC percentiles, a source budget,
full-universe performance or a production SLO.

Security/semantic checks cover constructor and request IDs, exact signed-64
Stars, three state variants, null versus zero, version preservation, sparse
ranking and round segments, bounded vectors, duplicate/mixed-case JSON fields,
identity mismatch, timeouts/cancellation, zero/one auction request limits,
exclusive output and digest/type tampering. Poisoned private SDK properties
raise on access, proving the adapter does not traverse them. Synthetic data
remains explicitly labeled. No cached auction is updated by these tools.

The source archive for dedicated-server verification contains 158 explicitly
allow-listed source files; `.env`, keys, sessions and tool environments are
excluded. Archive SHA-256:
`5d84924b1168bd09917c67d99974b1a66882a83bfd1cfbd1f39b1b70e7c5a1b5`.
The runner checks that hash and every source-file hash before testing.
Later evidence-only documentation changes do not change the verified parser.

Dedicated Ubuntu verification exited 0 at `2026-12-04T02:11:39Z`, on two CPUs
and approximately 8 GiB RAM. All 95 contracts passed, including a temporary real
HTTP gateway built by a temporary copy of the public Go 1.26.5 SDK. A separate
network-disabled Go SDK container ran `go vet ./...` and
`go test -race -count=1 ./...` against read-only source mounts. Full image builds,
the isolated `lochin-testing` Compose stack, rollback-only existing/fresh database
integrity checks and deployed synthetic fixture checks passed. All eight services
were running with published ports bound only to loopback. No data volume was
reset or applied migration changed. SSH used strict known-host verification;
the temporary owner-only key copy and public SDK copy were removed.

The exact [runner](2026-12-04-telegram-auctions-server.sh) and
[server output](2026-12-04-telegram-auctions-server.txt) are retained. The server
used sanitized/synthetic public fixtures, not source credentials or live personal
data. This validates the isolated test stack, not a production deployment or SLO.

Live auction compatibility, pending-state sentinels outside the supported
ranges, actual drift-PR publication, production quarantine/alerts, monotonic
projection transitions, encryption lifecycle and complete Phase 0 gates remain
open. See [the runbook](../../ops/runbooks/telegram-auctions.md).
