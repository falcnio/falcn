#!/usr/bin/env bash
# Nightly logical dump of the production database. Writes on this host only;
# an off-host copy is a separate step (ops/runbooks/backup.md).
set -euo pipefail
umask 077

DIR="${FALCN_BACKUP_DIR:-/home/ubuntu/falcn-backups}"
KEEP="${FALCN_BACKUP_KEEP:-5}"
MIN_FREE_KB="${FALCN_BACKUP_MIN_FREE_KB:-8388608}"

mkdir -p "$DIR"
exec 9>"$DIR/.lock"
flock -n 9 || { echo "another backup is running" >&2; exit 1; }

free_kb="$(df -Pk "$DIR" | awk 'NR==2 {print $4}')"
if [ "$free_kb" -lt "$MIN_FREE_KB" ]; then
  echo "not enough disk: ${free_kb} KB free, need ${MIN_FREE_KB}" >&2
  exit 1
fi

pg() { sudo docker exec -i falcn-postgres-1 "$@"; }

out="$DIR/falcn-$(date -u +%Y%m%d-%H%M%S).dump"
tmp="$out.partial"
trap 'rm -f "$tmp"' EXIT

pg pg_dump -U lochin -d lochin --format=custom --compress=6 >"$tmp"
# A readable table of contents rejects empty and truncated headers. Only a
# restore (restore-test.sh) proves the data.
# grep must read to the end: an early exit kills the writer under pipefail.
pg pg_restore --list <"$tmp" | grep 'TABLE DATA public events ' >/dev/null
mv "$tmp" "$out"
(cd "$DIR" && sha256sum "${out##*/}" >"${out##*/}.sha256")

# Retention applies only after a new dump succeeded.
ls -1 "$DIR"/falcn-*.dump | sort -r | tail -n +"$((KEEP + 1))" | while read -r old; do
  rm -f "$old" "$old.sha256"
done
echo "backup ok: ${out##*/} $(stat -c %s "$out") bytes"
