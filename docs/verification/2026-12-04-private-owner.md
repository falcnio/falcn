# Private owner encryption boundary verification

Date: 2026-12-04 (Asia/Tashkent). Baseline: `0dbf2ba` plus preserved local
auction/Fragment changes. Scope: offline Phase 0 owner privacy library,
internal contracts and synthetic key-custody tests.

## Implementation and source review

Reread plan §6.2.2, §7.5/§7.7, §8.8, §15.6, §16, §18 and §20.2/§20.4 before
and after implementation. The complete plan was read in the preceding source
checkpoint and is preserved. See [ADR 0012](../decisions/0012-private-owner-encryption-boundary.md).

Official Go AES/random-nonce GCM APIs and local Go 1.26 docs were reviewed. All
cryptographic operations use the standard library, with no user nonce or custom
mode. Envelopes bind scope, subject, key reference, algorithm and version; callers
also supply independent expected context. Closed typed payloads contain only
public owner/host identity facts after caller visibility checks. Plain identity/
key objects refuse JSON and redact formatting/structured logs.

The library is not connected to a source, database or public route. No production
custody implementation, sidecar, session store or key provisioning is supplied.
The test backend generates synthetic keys in memory only. A committed zero-filled
ciphertext validates wire shape but deliberately provides no authenticated data
and resolves as unavailable. No live personal data or key material is archived.

## Windows checks

```powershell
go vet ./...
go test -count=1 -cover ./...
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify --watchlist api/upstream/telegram-auction-watchlist.json --pin api/upstream/telegram-auction-schema-pin.json
.\.venv\Scripts\python.exe -m unittest discover -s tests/contract -q
go test ./libs/privacy -run '^$' -bench BenchmarkProtectAndApprovedProjection -benchtime 200x
go test ./libs/privacy -run '^$' -fuzz '^FuzzEncryptedEnvelopeJSON$' -fuzztime 5s -parallel 2
git diff --check
git diff --exit-code -- lochin-project-plan.md ops/postgres
```

All passed: 111 Python contracts including actual HTTP/OpenAPI, both source pins
and all Go packages. Privacy statement coverage: 91.6%. The two-worker short
fuzz smoke completed 151,952 executions without failure. This is limited fuzz
evidence. A 200-iteration synthetic protect/approved-project benchmark measured
27,016 ns/op, 8,253 B/op and 128 allocs/op on Windows AMD64 / Intel i5-12400 /
12 logical CPUs. No remote custody, disk, production load or SLO is measured.

Security tests exercise modified nonce/body/tag and authenticated metadata,
wrong expected context, payload/private-field rejection, missing/rotated/deleted
keys, multi-generation deletion, subject isolation, tombstones, atomic concurrent
seal permits, active lease draining, quota exhaustion, cancellation, custody
failures and default redaction with zero key reads. JSON tests reject malformed,
extra, duplicate, case-aliased, oversize and missing/null fields. The pre-JSON
byte limit and strict schema end anchors include whitespace regressions.

## Dedicated Ubuntu package

The explicit source allow-list contains 164 files. Archive SHA-256:
`6bc726cb1342b6b68fa81bcf82290f573c629b7099fe9057c7a538aad1e5a9cb`.
No key, `.env`, persisted session, tool environment or previous verification log
is included. The [runner](2026-12-04-private-owner-server.sh) checks the archive
and each file hash, then verifies the isolated `lochin-testing` project. No data
volume reset or applied migration change is authorized/performed by the runner.
The owner-only temporary SSH-key copy stays outside archives/containers, with
strict known-host verification. Temporary SDK copies contain only public tools.

Dedicated Ubuntu verification exited **0** at `2026-12-04T12:20:29Z`, on two
CPUs / approximately 8 GiB RAM. All 111 Python contracts passed, including a
temporary real HTTP gateway and private wire contracts. A network-disabled SDK
container passed `go vet ./...` and `go test -race -count=1 ./...`, including
the synthetic custody/concurrency tests, against read-only source mounts.
Docker builds, existing-database rollback-only integrity, fresh-database migration
replay, deployed source fixture checks and all eight loopback-bound services
passed. No test data volume was reset or applied migration changed.

The [complete server output](2026-12-04-private-owner-server.txt) and exact runner
are retained. Temporary public SDK and owner-only SSH-key copies were removed;
the original user key remained outside the repository. Source hashes still match
the verified package; later changes are evidence-only documentation. No remote
CI run, commit, PR publication, production deployment or live KMS is claimed.

## Remaining limitations

The ephemeral store demonstrates contract behavior, not durable KMS deletion,
backup erasure or an independent cryptographic audit. Go cannot guarantee erasure
of every plaintext/key/expanded-key copy. Previously disclosed plaintext cannot
be withdrawn by deleting a key. Durable custody/counters/tombstones, authenticated
broker isolation, visibility/entitlements, cache/export revocation, restore drills,
session encryption, audit/metrics/alerts and legal approval remain integration
gates. Live personal ingestion and Phase 0/MVP completion remain unclaimed.
