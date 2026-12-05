# ADR 0013: Patch the crypto runtime and verify transport negotiation

Date: 2026-12-04. Status: accepted for Phase 0.
Plan: §5.1, §6.3.1, §15.6, §16.2–16.4, §18 and §20.2/§20.4.

The user requested a current encryption-news review while continuing the build.
The [source review](../security/2026-12-04-crypto-review.md) distinguishes the
new migration announcements from the separately published theoretical lattice
research. AES-GCM data encryption and PQ key establishment have different roles.

Raise Go's minimum and CI/Docker patch from 1.26.5 to 1.26.11, the maintained
1.26 patch observed in the official release/download metadata on this date.
Do not edit old verification scripts/logs to suggest they used the new compiler.
Pin `govulncheck` v1.10.0 in current checks; external advisory/database availability
is required for that step and a failed lookup must not become a clean scan.

The Go Toncenter client must own an independent `http.Transport` instead of
inheriting process-global mutable TLS configuration. Require TLS 1.3 and normal
certificate/hostname validation. Preserve standard Go key-exchange preferences
so maintained hybrid defaults remain available. No weaker protocol retry,
certificate bypass, redirect or custom crypto mode is introduced.

Tests use loopback TLS peers and the SDK's public test certificate. They observe
an actual X25519/ML-KEM handshake and distinguish classical TLS 1.3. They reject
TLS 1.2, unknown roots and wrong hostnames. Test-only client factory injection
keeps the no-prerequisite CLI path unable to make an upstream request without
depending on a process-global transport hook.

The source transport intentionally still interoperates with a verified TLS 1.3
peer using classical exchange for public asset reads. It supplies no PQC claim
without observed negotiation. An eventual personal-data broker requires its own
reviewed transport, authentication and disclosure gate. No source/owner payload
or stored envelope format changes, and live personal ingestion remains disabled.

Keep a dated inventory spanning data encryption, runtimes, source protocols,
SSH, TLS, hashes, signatures and future partners. Changing an existing signer,
provider protocol or public deployment is outside this slice. Original plan and
applied migrations remain unchanged.
