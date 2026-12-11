# Dedicated server verification — 2026-12-11

Host: `ubuntu@18.192.122.16` (fresh Ubuntu 24.04.1, 2 CPU, 7.6 GiB RAM),
supplied by the owner as the current test server; the previously documented
host `63.185.87.94` was unreachable (ping/TCP 22 timeouts) on this date.
Workdir `/home/ubuntu/lochin-testing`, Compose project `lochin-testing`.
The SSH key stayed on the workstation; host verification was enabled
(first-use ED25519 pin recorded in the workstation `known_hosts`).

Setup performed on the fresh host: Docker Engine 29.1.3 + Compose 2.40.3
from Ubuntu packages, gcc 13.3, Go 1.26.11 tarball, and a server-local
Python venv (`requirements-dev.txt` + `requirements-probes.txt`).
Source arrived as an explicitly listed archive built from
`git ls-files --cached --others --exclude-standard` (425 files, no `.venv`,
`.env`, `.git` or credential/session paths). No provider credentials were
synced and no live source requests were made; volume resets were not used.

## Results

| Check | Result |
|---|---|
| `go vet ./...` | passed |
| `go test -count=1 ./...` | all packages passed, incl. `libs/events` and `libs/normalize` |
| `go test -race -count=1 ./...` (Linux, gcc 13.3) | all packages passed |
| Python contracts (`tests/contract`) | 199 passed in 27.3 s (real HTTP/OpenAPI included) |
| Telegram schema pins (both) | `verified` (38 and 10 symbols) |
| TON ABI reference verifier | `verified`, `deployment_verified: false` unchanged |
| Docker platform build + up (gateway image runs `go test ./...`) | 6 services up; postgres/redis/clickhouse/gateway/redpanda healthy, typesense running; all published ports on loopback |
| `ops/check-foundation.sh lochin-testing` | passed: HTTP probes, existing-database constraint checks, fresh-database migration replay (001+002) |

This closes the local race-detector gap recorded in the event-payload
checkpoint: the full race suite now has a Linux pass on 2026-12-11. It does
not change any Spike B–F state, prove production capacity, or exercise live
sources. Containers were left running on the isolated test stack.
