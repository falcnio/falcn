# Production deployment via GitHub Actions

Deploys are run by `.github/workflows/deploy.yml` (**Actions → Deploy
production → Run workflow**), never by hand over SSH. The workflow
builds on a GitHub runner, ships a tracked-files archive (`git
archive`) to the test server, builds candidate images there, and
switches traffic only after candidate checks pass
(`ops/deploy/switch_gateway.py`, `ops/deploy/switch_web.py`, driven by
`ops/deploy/remote-deploy.sh`). Previous containers/images are retained
(`falcn-web-prev-<tag>`, `falcn-gateway:prev-<tag>`) for instant manual
rollback.

## Required GitHub configuration

Settings → Secrets and variables → Actions:

| Kind | Name | Value |
|---|---|---|
| Secret | `DEPLOY_SSH_KEY` | Private SSH key accepted for the deploy user on the server |
| Secret | `DEPLOY_KNOWN_HOSTS` | Pinned `known_hosts` lines for the server host (optional; falls back to `ssh-keyscan` TOFU with the fingerprints printed in the run log) |
| Secret | `AUTH_GITHUB_ID` | Optional GitHub OAuth App client ID injected into `falcn-web` via a `0600` temp file (deleted on exit) |
| Secret | `AUTH_GITHUB_SECRET` | Optional GitHub OAuth App client secret (requires `AUTH_GITHUB_ID` + `AUTH_SECRET`) |
| Secret | `AUTH_SECRET` | Optional random Auth.js encryption secret (>= 32 chars); `AUTH_URL` is derived from `DEPLOY_PUBLIC_URL` |
| Var | `DEPLOY_HOST` | Server host/IP (**required**) |
| Var | `DEPLOY_USER` | SSH user (default `ubuntu`) |
| Var | `DEPLOY_PUBLIC_URL` | Public base URL (default `https://lochin.trqsh.uz`) |
| Var | `DEPLOY_SERVER_ROOT` | Checkout directory on the server (default `/home/ubuntu/falcn`) |

The server must accept SSH from GitHub-hosted runners (its security
group must allow port 22 from the runner egress range in use) and the
deploy user needs passwordless `sudo docker` (the documented test
server setup). Container env values (including `LOCHIN_API_KEY` and
`LOCHIN_DATABASE_URL`) are copied server-side into `0600` temp env
files by the switch scripts and are never printed or uploaded.

## What a run does

1. Preflight: fail fast listing any missing secret/var.
2. Package `git archive HEAD` (tracked files only — no `.env`,
   `node_modules`, or local sessions). When the target server is
   `x86_64`, build `falcn-gateway:<tag>` and/or `falcn-web:<tag>` on
   the GitHub runner and `scp` the gzipped image tarball alongside the
   source archive (avoiding heavy builds on a busy server).
3. On the server (`remote-deploy.sh`): extract into a clean temp build
   directory (and sync the checkout without stale `web/app` routes),
   `docker load` the prebuilt images (or fall back to streaming server
   `docker build` on non-`x86_64` hosts).
4. Gateway: start a candidate on `127.0.0.1:18080` with the running
   container's env/network; require health + a signed empty-search
   answer, then retag and recreate only the gateway Compose service.
5. Web: start a candidate on the next port with the running
   container's env; require `/` and `/status` 200 plus `/search` 200 or
   307 (auth redirect), then stop/rename the old container and start
   the new one.
6. Verify `PUBLIC_URL/` and `PUBLIC_URL/status` return 200 and
   `PUBLIC_URL/search` returns 200 or 307 from the runner. Any failed
   final check rolls back automatically.

For the first spot-rate release, select all three services. The opt-in
`deploy_fx` input defaults to false. It probes Binance and Kraken from the
worker image, runs the checksum-checked migrations, then starts `fx-spot`
after the gateway switch. The worker uses the existing database connection,
publishes no ports and polls every 1.1 seconds. Check that `/status` and an
authenticated `/api/v1/fx?currency=GRAM,USDT` return recent observations.
If the feeds stop, the last ticks become stale after five minutes.

Inputs `deploy_gateway` / `deploy_web` (default `true`) allow
single-service runs. Concurrent runs are serialized
(`concurrency: production-deploy`, never cancelled mid-switch).

## Rollback

Automatic on failed final checks. Manual: rename/start the retained
previous container (`falcn-web-prev-<tag>`), or for the gateway retag
`falcn-gateway:prev-<tag>` to `:latest` and
`docker compose -p falcn up -d --no-deps gateway` in the server
checkout. Old images/containers are never deleted by the workflow;
prune them deliberately when no longer needed.
