#!/usr/bin/env bash
set -euo pipefail
cd /home/ubuntu/lochin-testing
log="$PWD/verify-auctions-20261204.log"
exec > "$log" 2>&1
finish() { code=$?; printf 'Completed: '; date -u +%FT%TZ; printf 'Exit code: %s\n' "$code"; printf '%s\n' "$code" > "$PWD/verify-auctions-20261204.exit"; }
trap finish EXIT
printf 'Source: baseline 0dbf2ba plus worktree archive; no live credentials or provider calls\n'
printf 'Archive SHA-256: 5d84924b1168bd09917c67d99974b1a66882a83bfd1cfbd1f39b1b70e7c5a1b5\n'
printf 'Started: '; date -u +%FT%TZ
nproc
free -m
df -h /
printf '5d84924b1168bd09917c67d99974b1a66882a83bfd1cfbd1f39b1b70e7c5a1b5  /tmp/lochin-auctions-20261204.tar.gz\n' | sha256sum --check --strict
tar -xzf /tmp/lochin-auctions-20261204.tar.gz -C /home/ubuntu/lochin-testing
.venv/bin/python - <<'PY'
import hashlib,json
from pathlib import Path
manifest=json.loads(Path('/tmp/lochin-auctions-20261204.manifest.json').read_text())
root=Path.cwd()
for name, expected in manifest.items():
    path=(root/name).resolve()
    assert path.is_relative_to(root) and hashlib.sha256(path.read_bytes()).hexdigest()==expected, 'Source manifest mismatch'
print({'verified_source_files':len(manifest)})
PY
.venv/bin/python ops/telegram_schema_watch.py verify
.venv/bin/python ops/telegram_schema_watch.py verify --watchlist api/upstream/telegram-auction-watchlist.json --pin api/upstream/telegram-auction-schema-pin.json
# Extract the existing public SDK image to a temporary path so the real HTTP
# contract suite can build its temporary gateway on the host without installation.
sdk_dir=$(mktemp -d /tmp/lochin-auction-sdk.XXXXXX)
sdk_container=$(sudo docker create --network none golang:1.26.5-bookworm)
sudo docker cp "$sdk_container:/usr/local/go" "$sdk_dir/go"
sudo docker rm "$sdk_container"
export PATH="$sdk_dir/go/bin:$PATH"
export GOTOOLCHAIN=local
go version
.venv/bin/python -m unittest discover -s tests/contract -v
for fixture in tests/fixtures/telegram-auctions/*.json; do
  .venv/bin/python ops/capture_telegram_auction.py --replay "$fixture"
done
sudo docker run --rm --network none \
  -v "$PWD/go.mod:/src/go.mod:ro" -v "$PWD/api:/src/api:ro" \
  -v "$PWD/libs:/src/libs:ro" -v "$PWD/services:/src/services:ro" \
  -v "$PWD/tests:/src/tests:ro" -w /src \
  golang:1.26.5-bookworm sh -ec 'go vet ./...; go test -race -count=1 ./...'
sudo docker compose -p lochin-testing --profile platform --profile fixtures config --quiet
sudo docker compose -p lochin-testing --profile platform --profile fixtures up -d --build --wait --wait-timeout 180
sudo bash ops/check-foundation.sh lochin-testing
.venv/bin/python ops/check-source-fixtures.py
sudo docker compose -p lochin-testing --profile platform --profile fixtures ps --format json | .venv/bin/python -c 'import sys,json; rows=[json.loads(line) for line in sys.stdin if line.strip()]; assert len(rows)==8 and all(row["State"]=="running" for row in rows); assert all(p["URL"]=="127.0.0.1" for row in rows for p in (row.get("Publishers") or []) if p.get("PublishedPort",0)>0); print({"running_services":len(rows),"published_ports_loopback_only":True})'
# The temporary SDK contains public tools only; it is outside the source tree.
case "$sdk_dir" in /tmp/lochin-auction-sdk.*) sudo rm -rf -- "$sdk_dir" ;; *) exit 2 ;; esac
