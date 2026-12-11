# ADR 0038: Durable custody file store and loopback broker sidecar

Status: accepted for Phase 0 Spike E (engineering slice; legal sign-off
remains outstanding — see [legal checklist](../legal-checklist.md)).
Date: 2026-12-11. Plan: §6.2.2, §8.8, §15.6, §16, §20.2 Spike E.

`libs/privacy.FileKeyStore` implements the broker-only `KeyStore` contract
durably: one JSON file per subject (0600, dir 0700) holding per-generation
DEKs wrapped by a caller-supplied master key (AES-256-GCM, AAD
subject+ref). Seal permits are incremented and fsynced (temp+rename) before
key material is exposed; generations rotate when permits exhaust; tombstones
erase wrapped DEKs and permanently block resealing/reads for the subject.
Scope mismatch, corruption, wrong master, and destroyed subjects all fail
closed as unavailable — never a fallback or replacement key.

`services/custody/cmd/broker` is the authenticated sidecar: loopback-only
bind (refuses non-loopback addresses), optional `X-Custody-Token` (compared
as SHA-256 digests), typed protect/project/forget JSON endpoints delegating
to `privacy.Broker`. Workers hold no key material; the master key file lives
outside the repo/containers (env-pointed path). This replaces the ephemeral
test-only backend from ADR 0012 for local/dedicated-server operation.

Limits (recorded, not hidden): single-process file locking only (no
multi-process NFS safety), master key custody is operator-supplied (cloud
KMS integration remains future work), no backup/restore drill has been run,
and session-string custody for Telegram sessions uses this same broker
boundary only after live-integration review — no persisted Telegram session
exists yet. Legal/privacy sign-off (Spike E) remains open.
