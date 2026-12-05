# ADR 0012: A broker-side owner encryption boundary

Date: 2026-12-04. Status: accepted for the offline Phase 0 library slice.
Plan: §6.2.2, §7.5/§7.7, §8.8, §15.6, §16, §18 and §20.2/§20.4.
Prerequisite: [ADR 0002](0002-data-integrity-and-privacy.md).

## Decision and scope

Add `libs/privacy`, with a closed typed Telegram owner/host identity, opaque
subject/environment binding, authenticated storage envelope and explicit
history/export owner projection. It is broker-side code; no ingest worker,
public gateway or live source is wired to it. There is no production key store,
sidecar endpoint, database adapter or key provisioning path in this slice.

The identity has only peer kind, exact positive signed-64 peer ID and nullable
public display name. Caller visibility/consent checks must precede construction.
There are no gift original-details, bidder, phone, session or arbitrary payload
fields. Identity/key objects refuse JSON serialization and redact fmt/slog
output. Only an explicit approved-public projection can serialize personal facts.

Use standard-library AES-256-GCM with `cipher.NewGCMWithRandomNonce`. The nonce
is generated and prepended by Go; there is no caller nonce or alternate cipher
mode. Every envelope field participates in domain-separated authenticated data:
payload version/domain, algorithm, scope, subject and key reference. A caller
must supply the expected binding independently of the stored envelope. There
is no plaintext fallback or private error detail on failure.

The existing `private_subjects` table can eventually store the envelope JSON as
its `encrypted_identity` bytes and the validated opaque key reference separately.
The library exposes those routing references without key bytes. No migration
or storage write is introduced. The envelope contains no wrapped DEK: storing a
recoverable wrapped subject key beside immutable data under a retained global
master key would not by itself establish deletion of that subject's history.

## External custody contract

`KeyStore` belongs only inside the future isolated key broker. It provides
per-subject key material through callbacks, retains read generations on rotation,
and atomically reserves an encryption permit before a seal attempt. Random GCM
nonces require at most 2^32 encryptions per key. Permits survive restarts and
failed attempts; rotation uses a new independent key and opaque reference.

Destroying a subject must prevent new leases, wait for existing key callbacks,
erase every generation and retain a tombstone. Unknown/deleted subjects cannot
be automatically provisioned. Backups, disaster recovery, replicas and key
wrapping must honor tombstones and usage counters. Missing, exhausted or failed
custody always fails closed. Production implementations require separate review.

Only a mutex-protected, random, ephemeral implementation exists in `_test.go`.
Its tests cover quota concurrency, retained read generations, leases and
tombstones. They do not prove durable KMS deletion or backup erasure. Go clears
temporary plaintext/key arrays where possible but cannot guarantee removal of
all copies or AES expanded-key state. Production process isolation remains
required. Previously disclosed or decrypted plaintext cannot be revoked; cache
purge, export revocation and in-flight disclosure policy remain integration work.

## Projection and wire behavior

The zero disclosure policy returns `redacted` with null personal fields and no
key lookup. Explicit approved disclosure can yield `available`; absent/deleted
keys, custody errors or authentication/typed-payload failures yield `unavailable`
with null fields. No ownership freshness or visibility is inferred from decryption.
Views and envelopes are closed, bounded JSON contracts; duplicates and case
aliases are rejected. `ParseEnvelope` checks the original 4 KiB byte budget
before JSON whitespace trimming. Crypto/payload bounds are checked separately.

The committed ciphertext fixture is an unauthenticated zero-filled structural
placeholder, with no key or plaintext. It must resolve as unavailable. Real
synthetic encryption tests generate disposable keys in memory. No live personal
data or credential is persisted or uploaded.

## Evidence and remaining gates

Official Go API documentation and local Go 1.26 docs were checked on 2026-12-04:
[random-nonce GCM](https://pkg.go.dev/crypto/cipher#NewGCMWithRandomNonce),
[AES key sizes](https://pkg.go.dev/crypto/aes#NewCipher).
This supplies no external KMS integration or independent cryptographic audit.

Remaining: reviewed durable custody/KMS backend, authenticated broker sidecar,
caller entitlements and public-visibility proof, session-specific encryption,
transactional privacy/event integration, revocation propagation through caches
and exports, deletion audit/restore drills, retention/legal approval and the
complete Phase 0 spike gates. The original plan remains unchanged. Live ingestion
and durable personal data remain disabled.
