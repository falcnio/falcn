# Phase 1 workers runbook (`workers` Compose profile)

Deployment composition for the Phase 1 workers: `migrate` (one-shot),
`projector-runner` (checkpointed loop), `scheduler` (offline-safe
single-pass DB smoke), and `custody-broker` (token-gated key custody
sidecar), plus the gateway's optional DB env passthrough.

**Every step in this runbook is SERVER-side** — run it on the dedicated
test server from `ops/server-testing.md`
(`ubuntu@18.192.122.16`, source dir `/home/ubuntu/lochin-testing`,
Compose project `lochin-testing`), **not** on a laptop/workstation.
All commands use `sudo docker compose -p lochin-testing` as documented
there. This runbook was written statically; do not claim any step passed
until its output has been recorded on the server.

Invariants that must hold throughout:

- Service ports stay bound to loopback; the workers publish **no** host
  ports at all except custody-broker's loopback-only
  `127.0.0.1:8091:8091` mapping (it otherwise lives only on the
  `internal: true` custody-internal network).
- Secrets (server `.env`, custody token, master-key file, SSH key) live
  **outside** the repo, outside the source archive, and outside version
  control. Never print them into logs or transcripts.
- **Never** `docker compose down -v`, never `volume rm`, never reset
  `postgres-data`/`custody-data`, and never edit an applied migration to
  make a run pass (AGENTS.md). Stop and report instead.
- Missing configuration must fail loud: empty `LOCHIN_DATABASE_URL`
  makes migrate/projector/scheduler exit 2 and custody-broker exit 2
  without a ≥32-char `LOCHIN_CUSTODY_TOKEN`. That is intended.

## 1. SERVER: prepare server-side secrets (before any `up`)

**SERVER** — edit the **server** `.env` (`/home/ubuntu/lochin-testing/.env`,
mode 0600; create it from the existing server values if absent, do not
overwrite `POSTGRES_PASSWORD`). Add/ensure:

```sh
cd /home/ubuntu/lochin-testing
umask 077
```

- `POSTGRES_PASSWORD=<existing server value>` (keep as-is).
- `LOCHIN_DATABASE_URL=postgres://lochin:<POSTGRES_PASSWORD>@postgres:5432/lochin?sslmode=disable`
  — substitute the server `POSTGRES_PASSWORD` in your editor. Hostname
  `postgres` is the Compose service DNS name (workers run in containers,
  not on the host loopback). `sslmode=disable` is only acceptable
  because traffic stays on the Compose-internal/loopback test stack
  (same pattern as the CI DSN in `.github/workflows/ci.yml`). If
  `POSTGRES_PASSWORD` ever changes, change this line in the same edit.
- Token (≥32 chars, no surrounding whitespace), appended without
  printing it — only if not already present:

```sh
grep -q '^LOCHIN_CUSTODY_TOKEN=' .env || printf 'LOCHIN_CUSTODY_TOKEN=%s\n' "$(openssl rand -hex 32)" >> .env
printf 'LOCHIN_CUSTODY_KEY_FILE_HOST=/home/ubuntu/lochin-secrets/custody-master.hex\n' >> .env
chmod 600 .env
```

- Master-key file (outside the repo; 64 hex chars = 32 bytes, the
  format `loadMasterKey` accepts):

```sh
install -d -m 700 /home/ubuntu/lochin-secrets
openssl rand -hex 32 > /home/ubuntu/lochin-secrets/custody-master.hex
chmod 600 /home/ubuntu/lochin-secrets/custody-master.hex
sudo chown 65532:65532 /home/ubuntu/lochin-secrets/custody-master.hex
# The chown is load-bearing: the broker container runs as USER 65532,
# so a 0600 ubuntu-owned key file fails with `custody master key
# unavailable` (observed on the test server 2026-12-12; chown to
# 65532:65532 with mode 600 preserved fixes it).
```

Never `cat` either secret, never copy them into the source archive.

**SERVER** — sync source with the allow-listed archive per
`ops/server-testing.md`. The archive must not contain a local `.env`
or secrets, and syncing must not overwrite the server `.env`,
`/home/ubuntu/lochin-secrets`, or any Docker volume.

## 2. SERVER: build and validate

**SERVER**:

```sh
cd /home/ubuntu/lochin-testing
sudo docker compose -p lochin-testing --profile workers config --quiet
sudo docker compose -p lochin-testing --profile workers build migrate projector-runner scheduler custody-broker
```

Notes: `config` is client-side validation only. The build stage runs
`go test ./...` (existing Dockerfile pattern) before compiling the
worker binaries, so first builds take minutes. Confirm in the rendered
config (`... --profile workers config`) that `custody-broker`'s only
`ports:` mapping is `127.0.0.1:8091:8091` (loopback-only host publish)
and that `LOCHIN_HTTP_ADDR=0.0.0.0:8091` is paired with
`LOCHIN_CUSTODY_ALLOW_NONLOOPBACK_BIND=1` before starting anything.

## 3. SERVER: migrate (one-shot)

**SERVER**:

```sh
sudo docker compose -p lochin-testing --profile workers run --rm migrate
```

Note: the migrate image contains only the binary; the migration SQL is
bind-mounted read-only from the server checkout (`./ops/postgres`)
because the `.dockerignore` allow-list excludes `ops/` from the build
context. Run this step from the synced checkout, not a bare image.

Expected: exit 0 and one line per migration (`<action> <version>
checksum=<...>`); a re-run is a checksum-checked no-op. Non-zero exit =
stop here, read the error, and do **not** reset the volume or edit a
migration. `projector-runner` and `scheduler` also declare
`depends_on: migrate (service_completed_successfully)`, so a plain
`up` re-runs this idempotent step first.

## 4. SERVER: start long-running workers

**SERVER**:

```sh
sudo docker compose -p lochin-testing --profile workers up -d gateway projector-runner custody-broker
sudo docker compose -p lochin-testing --profile workers ps
```

(`postgres` starts automatically as a healthy dependency. `scheduler`
is deliberately not started as a daemon: its Compose command is a
single offline pass — step 5. `up -d --profile workers` without a
service list would also run that one pass and exit 0.)

If the gateway log says coverage DB unreachable, its startup ping is
one-shot (2 s): once `postgres` is healthy, restart it once with
`sudo docker compose -p lochin-testing restart gateway`.

## 5. SERVER: scheduler DB-mode smoke (single pass)

**SERVER**:

```sh
sudo docker compose -p lochin-testing --profile workers run --rm scheduler
```

This runs the offline-safe default: synthetic recorded-fixture replay
(`-mode replay -fixture /fixtures/telegram-listings.json`) with
`-db-snapshot -db-sink` — the combination proven in
`docs/verification/2026-12-12-phase1-scheduler-db.md`. It is **not** a
live source: `telegram-live` is refused by the binary and `live-ton`
stays fail-closed. Expected evidence: one JSON object containing
`mode`, `report`, `events_emitted`, `sink` tallies and `db_snapshot`
info, with no DSN or payload content printed. The fixture is synthetic,
so it appends synthetic events to the **test** database; per-task
fixture-miss failures (e.g. `ErrNoFixtureData`) are honest outcomes,
not wiring failures — record the JSON as-is, including
`events_emitted: 0` if that is what the planner produced. Do not loop
this service against the test DB without checking the sink
emitted/deduped tallies first.

## 6. SERVER: verify the projector checkpoint advancing

**SERVER** — after step 5 appends events, the projector loop (1 s
default poll) drains them. Sample the checkpoint twice, ≥5 s apart:

```sh
sudo docker compose -p lochin-testing exec -T postgres psql -U lochin -d lochin \
  -c "SELECT projection, version, partition_key, last_seq, updated_at FROM projection_checkpoints ORDER BY projection, partition_key;"
sudo docker compose -p lochin-testing --profile workers logs --tail=20 projector-runner
```

Advancing = `last_seq` increased (or a checkpoint row appeared) between
samples, with projector logs showing applied batches and no repeated
errors. Honest baseline: on a freshly migrated DB with no events the
table may be empty or `last_seq = 0` — that is "not yet advancing", not
a pass. Record both samples.

## 7. SERVER: verify custody-broker (host loopback + cross-container)

**SERVER**:

```sh
sudo docker compose -p lochin-testing --profile workers logs --tail=20 custody-broker
sudo docker compose -p lochin-testing --profile workers ps custody-broker
```

Expected: a loud `WARN custody broker binding non-loopback address`
line (the `LOCHIN_CUSTODY_ALLOW_NONLOOPBACK_BIND=1` opt-in Compose
sets), then `custody broker starting` with `addr=0.0.0.0:8091` and
`auth=true` (token/key values are never logged), container `Up`, and
`ps` showing exactly one published port: `127.0.0.1:8091->8091/tcp`.

Why this is still loopback-protected: the broker is only on
`custody-internal` (`internal: true`, no external route) **and** its
only host publish is `127.0.0.1:8091` (never reachable off-host). The
`0.0.0.0` bind exists only inside that boundary so containers sharing
`custody-internal` can reach it as `custody-broker:8091`. Honest limit:
today the broker is the sole member of `custody-internal` (gateway /
projector / scheduler are not attached to it), so cross-container
calls need a future client container joined to that network; from the
host, use the loopback publish below.

Reachability + auth probe from the host (**SERVER**, token read into a
shell variable, never printed; `<subject_id>` is a synthetic
runbook-probe UUID, never a real subject):

```sh
cd /home/ubuntu/lochin-testing
TOKEN=$(sed -n 's/^LOCHIN_CUSTODY_TOKEN=//p' .env)
# No token -> 401 UNAUTHORIZED proves the listener and the auth gate.
curl -s -i -X POST http://127.0.0.1:8091/v1/forget \
  -H 'Content-Type: application/json' \
  -d '{"binding":{"scope":"runbook-probe","subject_id":"00000000-0000-0000-0000-000000000001"}}'
# With the token -> {"forgotten":true} for the synthetic probe subject.
curl -s -i -X POST http://127.0.0.1:8091/v1/forget \
  -H 'Content-Type: application/json' \
  -H "X-Custody-Token: $TOKEN" \
  -d '{"binding":{"scope":"runbook-probe","subject_id":"00000000-0000-0000-0000-000000000001"}}'
unset TOKEN
```

Placeholder form of the authenticated header (do not paste a real
token into transcripts):

```sh
curl -s -X POST http://127.0.0.1:8091/v1/forget \
  -H 'Content-Type: application/json' \
  -H 'X-Custody-Token: <LOCHIN_CUSTODY_TOKEN from server .env>' \
  -d '{"binding":{"scope":"runbook-probe","subject_id":"00000000-0000-0000-0000-000000000001"}}'
```

Troubleshooting: exit 2 = token missing/<32 chars/surrounding
whitespace (checked first, before any bind decision), or empty
key-file/dir env, or a non-loopback addr without
`LOCHIN_CUSTODY_ALLOW_NONLOOPBACK_BIND=1`, or a malformed addr. Exit 1
`custody master key unavailable` = host key file missing, unreadable,
or not 32 raw bytes / 64 hex chars. If the broker starts but a client
gets `503 UNAVAILABLE` on first protect, check volume ownership
first (`sudo docker volume ls | grep custody`), and only then fix it
server-side with
`sudo docker run --rm -v lochin-testing_custody-data:/data alpine chown -R 65532:65532 /data`
(confirm the exact volume name from `docker volume ls`).

## 8. SERVER: stop without deleting data

**SERVER**:

```sh
sudo docker compose -p lochin-testing --profile workers down
```

No `-v`: containers and networks are removed, `postgres-data`,
`redis-data` and `custody-data` volumes are retained for later runs.

## What this does not prove

- No live Telegram/TON ingestion (fixture replay only; live pieces
  remain fail-closed), no TLS/domain/production deployment.
- Custody-broker is reachable from the host via `127.0.0.1:8091` and
  from future containers joined to `custody-internal` as
  `custody-broker:8091`; no existing worker is attached to that
  network yet, and a server-side HTTP probe (above) is still required
  evidence — the bind change itself is unit-tested only in this lane.
- Scheduler smoke appends **synthetic fixture** events to the test DB;
  it is wiring evidence, not market data.
- Nothing here was executed locally; server outputs must be recorded
  as evidence before claiming this passed (AGENTS.md).
