# Working on Falcn

- Read `lochin-project-plan.md` carefully before implementing. It is the project
  requirements source. Use `docs/implementation-progress.md` to find the current
  checkpoint; do not assume the whole phase is done because a foundation runs.
- After each logical piece, reread the relevant plan sections, verify the work,
  and update the progress log. Work in phase order and keep unmeasured assumptions
  explicit. Preserve the original plan unless an actual plan change is requested.
- Stay API-first and event-sourced. Do not build a production custom index before
  the Typesense benchmark gate. Add public routes with their OpenAPI contract.
- Preserve exact money, observed case-sensitive gift prefixes, distinct-item
  coverage and pending/final event identity. Missing data must be unavailable,
  not fabricated or labeled fresh.
- Do not persist original gift sender/recipient/message or bidder identities.
  The exceptions are the public TON wallets on Fragment's username and number
  pages (ADR 0043) and gift pages (ADR 0045). Never link them to Telegram
  accounts. A gift page's "Gifted to" line is never read.
  Typed payloads, encryption and privacy checks must precede live personal data.
  No machine learning on Telegram-sourced data, unofficial venue tokens or HTML
  bulk crawls, other than the rate-limited Fragment username and number reads of
  ADR 0043. A Fragment gift page is read only when someone opens that on-chain
  gift (ADR 0045), never in bulk. Media stays hotlink-only until rights are
  resolved, except the plain-gift, model and pattern sticker copies the owner
  approved hosting on 2026-12-31.
- The authorized test server is documented in `ops/server-testing.md`. Use its
  isolated Compose project for Docker testing. Keep service ports on loopback.
  Keep SSH keys, sessions, `.env` and other secrets outside source archives,
  containers and version control. Use known-host verification.
- Run `go vet ./...`, `go test ./...`, and the real HTTP contract suite described
  in `README.md`. On Linux, run the race detector. Storage changes need the
  rollback-only database integrity checks on the dedicated test database.
- Never reset a data volume or alter an applied migration to make a test pass.
  Do not claim a spike, production SLO, external integration or deployment passed
  without recording evidence and limitations.
