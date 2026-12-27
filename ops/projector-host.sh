#!/usr/bin/env bash
# Host projector loop for the server (ADR 0042): drains bundle events
# continuously. The server .env DSN uses the Compose DNS name
# (postgres:5432); host binaries must use loopback. Builds the binary
# once if missing/stale. Secrets never printed.
set -eu
cd "$(dirname "$0")/.."
export PATH="/usr/local/go/bin:$PATH"
BACKFILL_HOME="${BACKFILL_HOME:-$HOME/lochin-backfill}"
BIN="$BACKFILL_HOME/bin"
mkdir -p "$BIN"
if [ ! -x "$BIN/projector" ] || [ services/projector/replay.go -nt "$BIN/projector" ]; then
  go build -o "$BIN/projector" ./services/projector/cmd/projector
fi
if [ -n "${LOCHIN_DATABASE_URL:-}" ]; then
  LOCHIN_DATABASE_URL="$(LOCHIN_DATABASE_URL="$LOCHIN_DATABASE_URL" python3 - <<'PY'
import os
from urllib.parse import urlparse, urlunparse
u = urlparse(os.environ["LOCHIN_DATABASE_URL"])
if u.hostname == "postgres":
    u = u._replace(netloc=u.netloc.replace("postgres:", "127.0.0.1:", 1))
print(urlunparse(u))
PY
)"
  export LOCHIN_DATABASE_URL
fi
exec "$BIN/projector" "$@"
