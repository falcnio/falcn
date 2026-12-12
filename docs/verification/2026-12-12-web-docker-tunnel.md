# Web v0 — Docker + Cloudflare Tunnel server run (2026-12-12)

Scope: `web/` slice from PR #32 (`b55a683`) deployed on the dedicated
test server (`ubuntu@18.192.122.16`, `ops/server-testing.md`) and
exposed via a Cloudflare remote-managed tunnel. **No tunnel token,
key, or secret appears in this document or in git.**

## Local Docker note

This workstation has no Docker installation, so the image was built
with Docker on the test server (same `web/Dockerfile`). The earlier
`next start` fixture smoke remains the local runtime evidence.

## Server evidence (executed, 2026-12-12 ~08:13–08:14 UTC)

- Preflight: gateway/postgres/redis/clickhouse/redpanda/typesense/
  custody-broker containers healthy; compose network
  `lochin-testing_default` present; host port 3000 free.
- Source sync: `git archive HEAD` zip (tracked files only — verified
  no `.env`, no `node_modules`) extracted over
  `/home/ubuntu/lochin-testing`; server `.env` and all volumes
  untouched.
- Build: `docker build --build-arg LOCHIN_API_URL=http://gateway:8080
  -t lochin-web:v0 web/` — succeeded (Next 16.5.1 production build,
  standalone runner, non-root `lochin` user).
- Run: `lochin-web` container on `lochin-testing_default`,
  `-p 127.0.0.1:3000:3000`, `LOCHIN_API_URL=http://gateway:8080`,
  `--restart unless-stopped`. Logs: Next Ready on 0.0.0.0:3000.
- HTTP checks on server loopback: `GET /` → 200 (title
  `Lochin — Telegram collectibles`), `GET /coverage` → 200.
- Container→gateway probe: `GET http://gateway:8080/v1/status` from
  inside `lochin-web` → 200, but the long-running server gateway is
  still in foundation mode (`features.coverage/search: false`,
  `live_ingestion: false`) — it was started before DB env wiring, so
  data routes honestly render the unavailable state until the
  gateway is (re)started with `LOCHIN_DATABASE_URL` per
  `ops/runbooks/phase1-workers.md`. Recorded, not papered over.

## Cloudflare Tunnel evidence

- `cloudflare/cloudflared:latest` pulled and started as container
  `cloudflared` with `--restart unless-stopped`, token supplied via
  `TUNNEL_TOKEN` env from a 600 server-side file (file deleted after
  start; local copy deleted; token never committed or logged here).
- Logs: 4 tunnel connections registered (fra03/fra07/fra10/fra19,
  QUIC), connectivity pre-checks all PASS (DNS, UDP, TCP, API
  reachable), "Environment is healthy".
- Public hostname behaviour depends on the ingress configured in the
  Cloudflare dashboard for this tunnel (remote-managed). The UI
  listens on server `127.0.0.1:3000`; the dashboard origin must point
  there (`http://127.0.0.1:3000`) for the public URL to serve it.
  Public-URL verification from here was not possible without the
  hostname; tunnel health itself is evidenced above.
- **Owner action:** the tunnel token was shared in chat — rotate it
  in the Cloudflare dashboard and update the container env
  (`docker rm -f cloudflared` + rerun with the new token) when
  convenient. Until rotation, treat the old token as exposed.

## Tunnel origin fix — `localhost` inside the cloudflared container (2026-12-12)

First public test returned Cloudflare 502: cloudflared (own
container netns) dialed `[::1]:3000` — itself, not the host — while
`lochin-web` publishes on the host's `127.0.0.1:3000`. Dashboard
ingress was already correct (`lochin.trqsh.uz → http://localhost:3000`,
seen in cloudflared's applied config). Fix applied server-side with
no dashboard change: `cloudflared` recreated with `--network host`
(token recovered from the existing container's env on-server, value
never printed; only its length, 184, was reported). After restart:
4 connections re-registered (fra08/10/16/23), and
`curl https://lochin.trqsh.uz/` **from the server** and **from the
workstation with Cloudflare IP forced** both return **200** with a
valid certificate and the Lochin title. The workstation's default
resolver (router DNS) intermittently returns a non-Cloudflare IPv4
for this name, which bypasses the tunnel and produces
`ERR_SSL_PROTOCOL_ERROR` in that browser — a local-DNS issue, not a
tunnel/server fault (authoritative DNS via 1.1.1.1 returns only
Cloudflare anycast addresses; a browser DNS-cache flush or
1.1.1.1 DNS resolves it).

## Data enablement on the test server (same day, owner-approved)

Root cause of the earlier "unavailable" UI state: the long-running
gateway container predated its `LOCHIN_DATABASE_URL` env (foundation
mode, `features.coverage/search: false`, data routes 404). The
server `.env` already carried the DSN and the DB already held
migrations 001–006 plus a projected catalog. Applied, in order:
added `LOCHIN_ALLOW_INSECURE_NO_AUTH=1` to the server `.env`
(documented dev opt-out; gateway stays loopback-only), rebuilt the
gateway image from synced source (cached layers), recreated the
gateway container, ran the idempotent migrate service (all skip),
scheduler fixture pass (0 new events — already projected), and
projector drain (0 applied — checkpoint current). Result:
`/v1/status` → `features.coverage/search: true`; DB holds
151 collections / 20 items / 20 listings / 2171 events (recorded
catalog sample; `issued` denominators null, shown as unavailable —
never fabricated). Public verification: home page contains real
collection titles (e.g. Sakura Flower) with no unavailable text;
item `ChillFlame-28811` et al. resolve via the API; `/coverage`
renders the per-collection table. This is recorded-sample data, not
live ingestion — `live_ingestion` remains false and live backfill
stays gated on operator/server steps.

## Not claimed

No production deployment, no TLS/domain ownership claim, no data
backfill, no SLO. Server gateway DB wiring, remaining §19.1 pages,
and token rotation remain follow-ups.
