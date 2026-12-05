#!/usr/bin/env bash
set -euo pipefail
cd /home/ubuntu/lochin-testing
log="$PWD/verify-auction-capture-20261205.log"
exec > "$log" 2>&1
sdk_dir=''
sdk_container=''
finish() {
  code=$?
  if [ -n "$sdk_container" ]; then sudo docker rm "$sdk_container" || true; fi
  case "$sdk_dir" in /tmp/lochin-auction-capture-sdk.*) sudo rm -rf -- "$sdk_dir" ;; esac
  printf 'Completed: '; date -u +%FT%TZ
  printf 'Exit code: %s\n' "$code"
  printf '%s\n' "$code" > "$PWD/verify-auction-capture-20261205.exit"
}
trap finish EXIT
printf 'Source: baseline 0dbf2ba plus preserved source/privacy work plus block-bound numeric auction getter capture\n'
printf 'No source credentials uploaded; replay only, no provider calls\n'
printf 'Started: '; date -u +%FT%TZ
nproc
free -m
printf 'fa414e304f7e20dabe21b6dfefef250bde4e899037d553e0ed325c3e45aedb24  /tmp/lochin-auction-capture-20261205.tar.gz\n' | sha256sum --check --strict
tar -xzf /tmp/lochin-auction-capture-20261205.tar.gz -C /home/ubuntu/lochin-testing
.venv/bin/python - <<'PY'
import hashlib,json
from pathlib import Path
manifest=json.loads(Path('/tmp/lochin-auction-capture-20261205.manifest.json').read_text())
root=Path.cwd()
for name, expected in manifest.items():
    path=(root/name).resolve()
    assert path.is_relative_to(root) and hashlib.sha256(path.read_bytes()).hexdigest()==expected, 'Source manifest mismatch'
print({'verified_source_files':len(manifest)})
PY
.venv/bin/python ops/verify_ton_abi.py
.venv/bin/python ops/telegram_schema_watch.py verify
.venv/bin/python ops/telegram_schema_watch.py verify --watchlist api/upstream/telegram-auction-watchlist.json --pin api/upstream/telegram-auction-schema-pin.json
sdk_dir=$(mktemp -d /tmp/lochin-auction-capture-sdk.XXXXXX)
sdk_container=$(sudo docker create --network none golang:1.26.11-bookworm)
sudo docker cp "$sdk_container:/usr/local/go" "$sdk_dir/go"
sudo docker rm "$sdk_container"
sdk_container=''
export PATH="$sdk_dir/go/bin:$PATH"
export GOTOOLCHAIN=local
go version
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -version
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
.venv/bin/python -m unittest discover -s tests/contract -v
for fixture in tests/fixtures/ton-auction-capture/*.json; do
  go run ./services/ton-ingest/cmd/ton-sample -replay-auction-capture "$fixture"
done
go run ./services/ton-ingest/cmd/ton-sample -replay-auction-capture tests/recorded/ton-auction-capture/2026-12-05-nft-auction.json
sudo docker run --rm --network none \
  -v "$PWD/go.mod:/src/go.mod:ro" -v "$PWD/api:/src/api:ro" \
  -v "$PWD/libs:/src/libs:ro" -v "$PWD/services:/src/services:ro" \
  -v "$PWD/tests:/src/tests:ro" -w /src \
  golang:1.26.11-bookworm sh -ec 'go vet ./...; go test -race -count=1 ./...'
sudo docker compose -p lochin-testing --profile platform --profile fixtures config --quiet
sudo docker compose -p lochin-testing --profile platform --profile fixtures up -d --build --wait --wait-timeout 180
sudo bash ops/check-foundation.sh lochin-testing
.venv/bin/python ops/check-source-fixtures.py
sudo docker compose -p lochin-testing --profile platform --profile fixtures ps --format json | .venv/bin/python -c 'import sys,json; rows=[json.loads(line) for line in sys.stdin if line.strip()]; assert len(rows)==8 and all(row["State"]=="running" for row in rows); assert all(p["URL"]=="127.0.0.1" for row in rows for p in (row.get("Publishers") or []) if p.get("PublishedPort",0)>0); print({"running_services":len(rows),"published_ports_loopback_only":True})'
