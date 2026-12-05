# Private owner identities: offline library checks

Phase 0 only. See [ADR 0012](../../docs/decisions/0012-private-owner-encryption-boundary.md).
There is no production store, live source, sidecar, database adapter or private
data CLI to enable. Do not replace a missing key service with an in-process
fallback or add a live identity/session to a test fixture.

## Check

```powershell
go test -count=1 -cover ./libs/privacy
.\.venv\Scripts\python.exe -m unittest discover -s tests/contract -p test_private_identity.py -v
go test ./libs/privacy -run '^$' -bench BenchmarkProtectAndApprovedProjection -benchtime 200x
```

On Linux also run `go test -race ./...`. Follow the README for full Go and real
HTTP/OpenAPI contracts, and use the isolated test server for Docker checks.
Keys are generated in test memory only. The benchmark measures one synthetic
protect/project operation; it does not include remote custody, disk or an API.

## Internal use contract

1. Establish public visibility/consent outside this library. Construct only the
   typed public owner/host identity. Original gift details and bidder identities
   have no accepted payload fields.
2. Give the isolated broker the trusted environment scope and opaque UUIDv4
   subject reference. Worker code must not receive a `KeyStore` or `KeyMaterial`.
3. Encrypt using the broker and persist only a validated envelope and opaque
   references. Future readers must use `ParseEnvelope`, then independently
   supply the expected context. No storage writer is implemented yet.
4. Default history/export projection uses `RedactPersonal` and never reads keys.
   `RevealApprovedPublic` requires prior authorization and visibility checks.
5. When custody is missing, deleted, exhausted or fails, stop/reject writes and
   return unavailable personal fields for approved reads. Never use cached
   plaintext, a guessed key, automatic provisioning or an old generation as a
   fallback. This library keeps no key/identity cache and retries nothing.

## Custody, rotation and deletion requirements

Before implementation of a durable backend, review all of these together:

- Independent per-subject keys and a strict broker-only access path; no DEK in
  event logs, snapshots, containers, source or general worker configuration.
- Atomic, durable nonce-usage permits (at most 2^32 encryptions per key), including
  failed attempts. An exhausted generation must be explicitly rotated.
- Retained read generations during authorized rotation; all generations erased
  on deletion. New key leases stop and existing callbacks drain before deletion
  is acknowledged. No automatic recreation after a tombstone.
- Backup/restore and replica behavior that cannot recover deleted keys or reset
  counters; bounded request deadlines, audited failures and deletion evidence.
- Purge/revocation across projections, caches and export consumers. Previously
  disclosed plaintext cannot be withdrawn by this primitive. Go cannot guarantee
  complete process-memory erasure; the deployment must preserve broker isolation.

`Forget` delegates destruction to the external store and returns a safe error
if it fails. A successful synthetic test is not evidence that a real provider,
backup or retained wrapped key was deleted. No live deletion action is executed
by this runbook. Production metrics, alerts, audit storage and feature gates
will be added with the broker service; the library is not wired into services.
