# Phase 1 Round-4 Lane 1: custody-broker cross-container bind (verification)

Date: 2026-12-12. Branch: `phase1-round3` (uncommitted, per lane directive).
Scope: light verification only — unit tests + YAML parse. **No Docker
builds/runs, no DB clusters were executed in this lane.** Nothing here
claims a container, server, or HTTP probe passed.

## Files changed (this lane only)

- `services/custody/cmd/broker/main.go` — pure `validateBindAddr` policy,
  `LOCHIN_CUSTODY_ALLOW_NONLOOPBACK_BIND=1` opt-in (exact `"1"` only),
  loud WARN (addr + env name only, no secrets), startup order preserved.
- `services/custody/cmd/broker/main_test.go` — `TestValidateBindAddrPolicy`
  table (25 cases) alongside the existing loopback/token tests.
- `compose.yaml` — `custody-broker` bind/publish wiring (below) + workers
  header note; token/key-file env and `workers` profile unchanged.
- `ops/runbooks/phase1-workers.md` — broker §7 rewritten (host loopback +
  `custody-broker:8091` cross-container name), invariants/§2/dry-run notes
  updated to the single loopback publish.
- This evidence doc.

Other uncommitted files in the tree belong to sibling lanes and were not
touched.

## Broker bind policy (`validateBindAddr`, main.go)

Checks run in the existing startup order and are unit-testable without
starting a server:

1. **Token gate first.** `tokenDigest` must pass (≥32 chars, no
   surrounding whitespace) — for loopback and non-loopback alike, opt-in
   or not. `main()` still exits 2 on the token before any bind check.
2. **Unambiguous parse.** `net.SplitHostPort` must succeed; port must be
   decimal digits in 1–65535; host must be an IP literal, `localhost`
   (case-insensitive), or empty (wildcard). A DNS hostname is refused
   **even with the opt-in** (resolution could make it loopback or not —
   stricter than the minimum spec; documented here so it is not a surprise).
3. **Loopback** (127.0.0.0/8, `::1`, `localhost`) always allowed.
   **Non-loopback — including wildcards `""`, `0.0.0.0`, `::`** — refused
   by default; allowed only with opt-in `=1`, and then `main()` logs
   `WARN custody broker binding non-loopback address` (addr + env name
   only; never the token or key).

| # | Addr | Token | Opt-in | Result |
|---|------|-------|--------|--------|
| 1 | `127.0.0.1:8091` | valid | – | OK, loopback |
| 2 | `localhost:8091` | valid | – | OK, loopback |
| 3 | `[::1]:8091` | valid | – | OK, loopback |
| 4 | `127.0.0.1:8091` | valid | `1` | OK, loopback |
| 5 | `10.0.0.5:8091` | valid | – | **refused** |
| 6 | `0.0.0.0:8091` | valid | – | **refused** (wildcard = non-loopback) |
| 7 | `:8091` | valid | – | **refused** (wildcard) |
| 8 | `[::]:8091` | valid | – | **refused** (wildcard) |
| 9 | `10.0.0.5:8091` | valid | `1` | OK, non-loopback |
| 10 | `0.0.0.0:8091` | valid | `1` | OK, non-loopback |
| 11 | `:8091` | valid | `1` | OK, non-loopback |
| 12 | `[::]:8091` | valid | `1` | OK, non-loopback |
| 13 | `0.0.0.0:8091` | short | `1` | **refused** (token first) |
| 14 | `10.0.0.5:8091` | missing | `1` | **refused** |
| 15 | `127.0.0.1:8091` | missing | – | **refused** |
| 16 | `127.0.0.1:8091` | whitespace-padded ≥32 | – | **refused** |
| 17 | `127.0.0.1` (no port) | valid | `1` | **refused** (malformed) |
| 18 | `` (empty) | valid | `1` | **refused** |
| 19 | `127.0.0.1:` | valid | `1` | **refused** |
| 20 | `127.0.0.1:abc` | valid | `1` | **refused** |
| 21 | `127.0.0.1:0` | valid | `1` | **refused** |
| 22 | `127.0.0.1:99999` | valid | `1` | **refused** |
| 23 | `127.0.0.1:8091:extra` | valid | `1` | **refused** |
| 24 | `example.com:8091` | valid | – | **refused** |
| 25 | `example.com:8091` | valid | `1` | **refused** (ambiguous hostname) |

Default behavior is identical to before: no opt-in → only loopback binds
start. The pre-existing `isLoopback` helper is kept (existing
`TestBrokerLoopbackGuard` still passes); `localhost` matching is now
case-insensitive in both.

## Compose diff summary (`compose.yaml`, custody-broker only)

- `LOCHIN_HTTP_ADDR: 127.0.0.1:8091` → `0.0.0.0:8091`
- added `LOCHIN_CUSTODY_ALLOW_NONLOOPBACK_BIND: "1"`
- added `ports: ["127.0.0.1:8091:8091"]` (host side loopback-only)
- comments now state **both** protections that remain: (1) sole network
  `custody-internal` with `internal: true`, (2) host publish bound to
  `127.0.0.1` only. Token/key-file/dir env, volumes, hardening
  (`read_only`, `cap_drop`, `no-new-privileges`, `mem_limit`) unchanged;
  service stays `profiles: [workers]`-only. No secrets in compose
  (token remains `${LOCHIN_CUSTODY_TOKEN:-}` passthrough).
- Workers-section header + bottom network comment updated ("publish no
  host ports" → except broker's loopback publish), plus an fx-ingest
  omission note (below). No other service touched.

Honest limitation recorded for the main agent/runbook: the broker is
today the **sole member** of `custody-internal`, so `custody-broker:8091`
resolves only for future containers that join that network; existing
workers (gateway/projector/scheduler) are not attached to it. Host
access via `127.0.0.1:8091` works through the publish regardless. This
lane did not attach other services (out of the stated item-2 scope).

## fx-ingest: deliberately NOT wired (no Dockerfile stage)

Checked `Dockerfile`: the `build` stage compiles gateway, source-fixture,
projector, scheduler, migrate, custody-broker only, and there is no
`fx-ingest` stage — although `services/fx-ingest/cmd/fx-ingest/main.go`
exists (round-3 Lane 4). Per the directive's final clause for this case
("If Dockerfile stage missing leave service out and flag snippet
precisely"), no `fx-ingest` service was added: a service referencing a
missing target would break every `workers` build. **Main agent: add
both snippets below together, then add the service.**

### Snippet A — Dockerfile (main agent only; NOT edited by this lane)

In the `build` stage `RUN` chain (line 11), append before the
`mkdir -p /custody-store` segment:

```
&& go build -ldflags="-s -w" -o /fx-ingest ./services/fx-ingest/cmd/fx-ingest
```

Then add the final stage:

```dockerfile
FROM scratch AS fx-ingest
WORKDIR /
COPY --from=build /fx-ingest /fx-ingest
USER 65532:65532
ENTRYPOINT ["/fx-ingest"]
```

### Snippet B — compose.yaml service (add together with Snippet A)

Note the real flags (read from `cmd/fx-ingest/main.go`): the file flag is
`-file` (env `FX_FEED_FILE`), **not** `-feed`; `-once` is the default but
is stated explicitly; `-allow-single-source` is included because the
default aggregation requires ≥2 distinct sources per tick
(`DefaultMinSources = 2`) — drop it if the mounted recording carries
≥2 sources per `(currency, observed_at)`.

```yaml
  fx-ingest:
    profiles: [workers]
    build:
      context: .
      target: fx-ingest
    # One-shot replay of a sealed JSON-lines recording; missing/unreadable
    # feed file fails loud (exit 2). Operator mounts the recording via
    # FX_FEED_FILE_HOST (outside the repo); never bake feeds into images.
    command: [-once, -source=file, -file, /run/fx/feed.jsonl, -allow-single-source]
    environment:
      LOCHIN_DATABASE_URL: "${LOCHIN_DATABASE_URL:-}"
    volumes:
      - "${FX_FEED_FILE_HOST:-/opt/lochin-fx/feed.jsonl}:/run/fx/feed.jsonl:ro"
    depends_on:
      postgres: {condition: service_healthy}
      migrate: {condition: service_completed_successfully}
    restart: "no"
    read_only: true
    cap_drop: [ALL]
    security_opt: [no-new-privileges:true]
    mem_limit: 128m
```

## Test evidence (light verification only)

Broker unit tests (existing + new bind-policy table):

```
go vet ./services/custody/cmd/broker/...   # exit 0
go test ./services/custody/cmd/broker/... -count=1
ok  github.com/lochin-app/lochin/services/custody/cmd/broker  1.508s
--- PASS: TestBrokerSidecarProtectProjectForget
--- PASS: TestBrokerSidecarSessionProtectProjectForget
--- PASS: TestBrokerLoopbackGuard
--- PASS: TestValidateBindAddrPolicy
--- PASS: TestCustodyTokenDigestRequiresStrongToken
--- PASS: TestBrokerFailClosedWithoutConfiguredToken
```

Compose YAML check (python `yaml.safe_load`, comparing against
`git show HEAD:compose.yaml`; script kept outside the repo):

```
default:           OK  orig=['gateway','postgres','redis'] == new
platform:          OK  orig=new=['clickhouse','gateway','postgres','redis','redpanda','typesense']
fixtures:          OK  orig=new=['fake-telegram','fake-ton','gateway','postgres','redis']
platform+fixtures: OK  orig=new (8 services)
workers: orig=['custody-broker','gateway','migrate','postgres','projector-runner','redis','scheduler'] == new
worker custody-broker: ports=['127.0.0.1:8091:8091']
worker migrate/projector-runner/scheduler: ports=None
broker env LOCHIN_HTTP_ADDR=0.0.0.0:8091, LOCHIN_CUSTODY_ALLOW_NONLOOPBACK_BIND=1,
  LOCHIN_CUSTODY_TOKEN=${LOCHIN_CUSTODY_TOKEN:-} (unchanged)
RESULT: PASS
```

The check also asserts: no service in any profile publishes a
non-loopback host port; `custody-internal.internal is True`;
`fx-ingest` absent until Snippet A+B land.

## What this does not prove

- No Docker build/run, no server-side `curl`, no cross-container call
  was executed in this lane (directive: light verification only). The
  runbook §7 probe is written but unverified until run on the test server.
- ADR 0038/legal posture unchanged: token gate remains mandatory and
  checked first; the opt-in only ever widens the bind *inside* the
  internal network + loopback publish boundary. Legal/privacy sign-off
  (Spike E) remains open per ADR 0038.
- fx-ingest remains unwired until the main agent lands Snippets A+B.
