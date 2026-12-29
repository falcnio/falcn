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
DEPLOY_WEB="${DEPLOY_WEB:-false}"
DEPLOY_GATEWAY="${DEPLOY_GATEWAY:-false}"
PUBLIC_URL="${PUBLIC_URL:-https://lochin.trqsh.uz}"

BUILD_DIR="$(mktemp -d "/tmp/falcn-build-${TAG}-XXXXXX")"
trap 'rm -rf "$BUILD_DIR" "$ARCHIVE"' EXIT

echo "extracting $ARCHIVE -> $BUILD_DIR"
tar -xzf "$ARCHIVE" -C "$BUILD_DIR"

echo "syncing tracked sources -> $SERVER_ROOT"
mkdir -p "$SERVER_ROOT"
rm -rf "$SERVER_ROOT/web/app"
tar -xzf "$ARCHIVE" -C "$SERVER_ROOT"
cd "$SERVER_ROOT"

if [ "$DEPLOY_GATEWAY" = "true" ]; then
  echo "building gateway image falcn-gateway:$TAG"
  nice -n 15 sudo -n docker build --target gateway -t "falcn-gateway:$TAG" "$BUILD_DIR" 2>&1 | tail -40
  echo "switching gateway"
  IMAGE="falcn-gateway:$TAG" python3 "$BUILD_DIR/ops/deploy/switch_gateway.py"
fi

if [ "$DEPLOY_WEB" = "true" ]; then
  echo "building web image falcn-web:$TAG"
  nice -n 15 sudo -n docker build -t "falcn-web:$TAG" "$BUILD_DIR/web" 2>&1 | tail -40
  echo "switching web"
  IMAGE="falcn-web:$TAG" PUBLIC_URL="$PUBLIC_URL" python3 "$BUILD_DIR/ops/deploy/switch_web.py"
fi

echo "DEPLOY_OK tag=$TAG"
