#!/usr/bin/env bash
# Runs ON the test server (invoked by .github/workflows/deploy.yml over
# SSH with stdin). Builds candidate images from the synced checkout and
# switches traffic only after candidate health/search checks pass in
# ops/deploy/switch_gateway.py / switch_web.py (with rollback).
#
# Env required: ARCHIVE TAG DEPLOY_WEB DEPLOY_GATEWAY PUBLIC_URL
set -euo pipefail

SERVER_ROOT="${SERVER_ROOT:-/home/ubuntu/falcn}"
: "${ARCHIVE:?ARCHIVE is required}"
: "${TAG:?TAG is required}"
IMAGES_ARCHIVE="${IMAGES_ARCHIVE:-}"
WEB_AUTH_ENV="${WEB_AUTH_ENV:-}"
DEPLOY_WEB="${DEPLOY_WEB:-false}"
DEPLOY_GATEWAY="${DEPLOY_GATEWAY:-false}"
DEPLOY_FX="${DEPLOY_FX:-false}"
PUBLIC_URL="${PUBLIC_URL:-https://lochin.trqsh.uz}"

BUILD_DIR="$(mktemp -d "/tmp/falcn-build-${TAG}-XXXXXX")"
trap 'rm -rf "$BUILD_DIR" "$ARCHIVE" ${IMAGES_ARCHIVE:+"$IMAGES_ARCHIVE"} ${WEB_AUTH_ENV:+"$WEB_AUTH_ENV"}' EXIT
if [ -n "$WEB_AUTH_ENV" ] && [ -f "$WEB_AUTH_ENV" ]; then
  chmod 600 "$WEB_AUTH_ENV"
fi

uptime || true
df -h / || true

echo "extracting $ARCHIVE -> $BUILD_DIR"
tar -xzf "$ARCHIVE" -C "$BUILD_DIR"

echo "syncing tracked sources -> $SERVER_ROOT"
mkdir -p "$SERVER_ROOT"
rm -rf "$SERVER_ROOT/web/app"
tar -xzf "$ARCHIVE" -C "$SERVER_ROOT"
cd "$SERVER_ROOT"

PREBUILT=false
if [ -n "$IMAGES_ARCHIVE" ] && [ -f "$IMAGES_ARCHIVE" ]; then
  echo "loading prebuilt images from $IMAGES_ARCHIVE"
  gzip -dc "$IMAGES_ARCHIVE" | sudo -n docker load
  PREBUILT=true
fi

if [ "$DEPLOY_FX" = "true" ]; then
  if [ "$PREBUILT" != "true" ]; then
    sudo -n docker build --target fx-ingest -t "falcn-fx:$TAG" "$BUILD_DIR"
  fi
  # Probe from the actual image without a database, then use the normal
  # checksum-checked migration runner against the production Compose DB.
  # A single successful feed is insufficient for the initial rollout.
  for attempt in 1 2 3; do
    quotes=$(sudo -n docker run --rm --read-only --cap-drop ALL "falcn-fx:$TAG" -source=spot -once -dry-run) || quotes=""
    if [[ "$quotes" == *'"currency":"GRAM"'* && "$quotes" == *'"currency":"USDT"'* ]]; then
      echo "FX probe confirmed both currencies"
      break
    fi
    if [ "$attempt" = 3 ]; then
      echo "FX probe did not return both currencies" >&2
      exit 1
    fi
    sleep 2
  done
  fx=(sudo -n env "FX_IMAGE_TAG=$TAG" docker compose -p falcn -f compose.yaml -f ops/compose.fx.yaml)
  # bash -s reads the deployment script from stdin. Compose must never
  # forward the remaining script to the migration container.
  "${fx[@]}" run --rm -T --no-deps --entrypoint /migrate \
    -v "$BUILD_DIR/ops/postgres:/migrations:ro" fx-spot -dir /migrations </dev/null
fi

if [ "$DEPLOY_GATEWAY" = "true" ]; then
  if [ "$PREBUILT" != "true" ]; then
    echo "building gateway image falcn-gateway:$TAG on server"
    sudo -n docker build --progress=plain --target gateway -t "falcn-gateway:$TAG" "$BUILD_DIR"
  fi
  echo "switching gateway"
  IMAGE="falcn-gateway:$TAG" python3 -u "$BUILD_DIR/ops/deploy/switch_gateway.py"
fi

if [ "$DEPLOY_FX" = "true" ]; then
  "${fx[@]}" up -d --no-deps --no-build fx-spot
  "${fx[@]}" ps --format '{{.Name}} {{.Status}}' fx-spot
fi

if [ "$DEPLOY_WEB" = "true" ]; then
  if [ "$PREBUILT" != "true" ]; then
    echo "building web image falcn-web:$TAG on server"
    sudo -n docker build --progress=plain -t "falcn-web:$TAG" "$BUILD_DIR/web"
  fi
  echo "switching web"
  IMAGE="falcn-web:$TAG" PUBLIC_URL="$PUBLIC_URL" EXTRA_ENV_FILE="$WEB_AUTH_ENV" python3 -u "$BUILD_DIR/ops/deploy/switch_web.py"
fi

echo "DEPLOY_OK tag=$TAG"
