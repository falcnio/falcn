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

echo "extracting $ARCHIVE -> $SERVER_ROOT"
tar -xzf "$ARCHIVE" -C "$SERVER_ROOT"
cd "$SERVER_ROOT"

if [ "$DEPLOY_GATEWAY" = "true" ]; then
  echo "building gateway image falcn-gateway:$TAG"
  nice -n 15 sudo -n docker build --target gateway -t "falcn-gateway:$TAG" "$SERVER_ROOT" 2>&1 | tail -5
  echo "switching gateway"
  IMAGE="falcn-gateway:$TAG" python3 "$SERVER_ROOT/ops/deploy/switch_gateway.py"
fi

if [ "$DEPLOY_WEB" = "true" ]; then
  echo "building web image falcn-web:$TAG"
  nice -n 15 sudo -n docker build -t "falcn-web:$TAG" "$SERVER_ROOT/web" 2>&1 | tail -5
  echo "switching web"
  IMAGE="falcn-web:$TAG" PUBLIC_URL="$PUBLIC_URL" python3 "$SERVER_ROOT/ops/deploy/switch_web.py"
fi

echo "DEPLOY_OK tag=$TAG"
