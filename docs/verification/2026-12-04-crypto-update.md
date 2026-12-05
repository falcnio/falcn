# Crypto patch and transport verification

Date: 2026-12-04 (Asia/Tashkent). Baseline: `0dbf2ba` plus preserved local
auction, Fragment and owner-privacy work. Scope: primary-source research,
Go 1.26.11 patch floor, known-vulnerability check and verified Go TLS 1.3 transport.

## Encryption-news check

The [dated review](../security/2026-12-04-crypto-review.md) records primary sources,
publication dates, interpretations and fetch limitations. The original plan and
applied migrations remain unchanged. No new cryptographic construction, personal
data, public route, live source request or source/envelope format is introduced.
The inventory distinguishes data encryption, key exchange, authentication,
hashes, upstream protocols and unimplemented integrations.

## Windows / Go transport check

The project auto-selected Go 1.26.11 without a global SDK setting change.
The [retained commands/output](2026-12-04-crypto-update-windows.txt) record:

```text
go version
go vet ./...
go test -count=1 -cover ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -version
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
```

All exited 0. The known-vulnerability database metadata was
`2026-11-24T15:56:00Z`; the scanner reported no vulnerabilities for this build
configuration. This database result does not establish absence of unknown
vulnerabilities or assess unpublished cryptanalytic discoveries.

Both Telegram pins verify offline; actionlint v1.7.12, formatting/whitespace,
unchanged-plan and unchanged-migration checks passed. All 111 Python contracts,
including the actual HTTP/OpenAPI gateway suite, passed on the new toolchain.

Go loopback TLS tests observed `TLS 1.3` with `X25519MLKEM768` and nonempty
verified certificate chains, and independently observed classical `X25519`.
TLS 1.2, unknown roots and wrong hostnames were rejected. Per-client TLS policy
cannot inherit the deliberately weakened global transport in the regression test.
The TLS peers use SDK-public synthetic certificates. These tests do not connect
to Toncenter, prove provider capabilities or supply a handshake latency budget.

## Authorized SSH check

The workstation system client (`OpenSSH_for_Windows_9.5p2`) listed no hybrid KEX.
The existing Git client (`OpenSSH_10.2p1`, OpenSSL 3.5.5) lists ML-KEM and sntrup
hybrids. A real authorized server connection, restricted to hybrid KEX and strict
known-host validation, selected `sntrup761x25519-sha512@openssh.com`.
Both directions selected `chacha20-poly1305@openssh.com`. The host signature
was `ssh-ed25519`; this does not prove PQ authentication.

[Safe metadata](2026-12-04-crypto-update-ssh.json) is retained. Full debug output
is kept only in the external owner-only temporary key directory and is removed
after verification. No SSH daemon/global setting/authentication key changes,
private-key uploads or host-verification bypasses were performed. Later upload
and test commands restrict KEX to the same supported hybrid set.

## Dedicated Ubuntu package and checks

The explicit allow-list archive contains 168 source files. SHA-256:
`ec3e450f41caa96942d137057bf0deac34d59daf544864b4ca98d0e334836594`.
Every file hash is validated by the
[runner](2026-12-04-crypto-update-server.sh). Archives exclude `.env`, private
keys, sessions, tool environments and previous verification logs. Temporary SDKs
contain public tools only. This runner uses `golang:1.26.11-bookworm`; previous
checkpoint scripts retain their historical versions.

Dedicated Ubuntu verification exited **0** at `2026-12-04T12:44:49Z` on two
CPUs / approximately 8 GiB RAM. The new public SDK image was
`golang:1.26.11-bookworm`, recorded digest
`sha256:ea47ee45f1284d60f9cc09cb2c3bb4f508c256b640bd8bb30342ff13d1adcb52`.
Host commands confirmed Go 1.26.11 and govulncheck v1.10.0 with the same
`2026-11-24T15:56:00Z` database metadata and no known vulnerabilities found.

All 111 Python contracts including actual HTTP/OpenAPI passed. A network-disabled
SDK container passed Go vet/race on source-only read-only mounts, including TLS
handshake, privacy and concurrency checks. Full Docker builds using the patched
Alpine builder, rollback-only existing-database integrity, fresh-database migration
replay and deployed fixture checks passed. All eight services were running with
published ports bound only to loopback. No volume reset or applied migration
change was performed.

The [complete server output](2026-12-04-crypto-update-server.txt) and exact runner
are retained. Source-file hashes match the verified package; later changes are
evidence-only documentation. Temporary public SDK, source-package and owner-only
SSH-key/debug copies were removed after verification. No remote CI execution,
PR publication, live source request or production deployment is claimed.

The original local Git SSH client kept its connection open after the remote
runner had recorded completion/exit 0. That specific client process was closed
after the completed server log was retrieved; its local wrapper returned -1.
This local connection cleanup is distinct from the retained remote test result.

## Remaining gates

Go's supported/hybrid defaults do not establish negotiated PQC for an external
peer. Actual provider/proxy/origin negotiation, PKI/PQ authentication, maintained
Python/OpenSSL and upstream Telegram cryptography need separate validation.
The public gateway remains loopback HTTP in isolated tests. Production KMS,
authenticated broker sidecar, session encryption and legal/restore/privacy gates
remain open. No full PQC migration, independent audit, production SLO or Phase 0
completion is claimed.
