# Encryption news review: 2026-12-04

Reviewed on 2026-12-04 (Asia/Tashkent). Scope: the new AI/PQC announcements and
their concrete effect on the existing Phase 0 implementation. Original plan,
applied migrations, source fixtures and the AES-GCM envelope format are preserved.

## Separately assessed announcements

- **2026-12-02, NSA:** accelerated PQC migration, cryptographic dependency
  inventory and vendor readiness are urged, with NSS-specific CNSA 2.0
  requirements. The announcement refers to privately disclosed discoveries;
  it does not publish a practical attack that this repository can reproduce.
  [Official announcement](https://www.nsa.gov/Press-Room/Press-Releases-Statements/Press-Release-View/Article/4662430/nsa-advises-immediate-transition-to-post-quantum-cryptography-to-protect-nation/).
- **2026-12-02, joint vendor statement:** major vendors support accelerating
  migration to NIST PQC standards. This is a migration commitment, not a
  technical description of an attack. [Primary statement](https://www.anthropic.com/news/joint-statement-post-quantum-cryptography).
- **2026-12-01, updated 12-03, Cloudflare:** the separately published lattice
  research is theoretical and does not demonstrate a practical break of deployed
  ML-KEM/ML-DSA. It should not be conflated with the undisclosed discoveries in
  the later government announcement. [Technical assessment](https://blog.cloudflare.com/pq-is-still-safe/).
  The company separately accelerated its full PQC migration target to 2027;
  encryption/key agreement and authentication/certificates remain distinct
  deployment work. [2026-12-03 migration update](https://blog.cloudflare.com/project-quantum-leap).
- **NIST:** current AES key sizes can continue in use under its symmetric-key
  guidance. The published quantum analysis does not justify replacing this
  project's AES-256 data-encryption primitive with a custom construction.
  [PQC FAQ, AES section](https://csrc.nist.gov/projects/post-quantum-cryptography/faqs).
  Its October 2026 transition report provides a broader migration framework.
  [NIST announcement](https://www.nist.gov/news-events/news/2026/10/nist-report-provides-guidelines-transition-post-quantum-cryptography).

The NCSC PDF, NSA advisory PDF and CISA linked statement could not be opened by
the browser fetcher during this review. They are not treated as fully inspected
documents; conclusions above use the accessible primary pages. No rumor that
RSA, ECC, AES or deployed PQC was universally broken is accepted as a finding.

## Implementation decisions

1. **Apply supported patch updates.** The project used Go 1.26.5. Official release
   history and download metadata showed Go 1.26.11 as the current maintained 1.26
   patch, with 1.27.4 also available. Later 1.26 patches include TLS, X.509,
   HTTP and toolchain security fixes. Raise the module minimum, Docker builder
   and CI to 1.26.11. This is a compatible patch update; it is not evidence of
   an AES-GCM break. [Go release history](https://go.dev/doc/devel/release),
   [official download metadata](https://go.dev/dl/?mode=json).
2. **Own the Go source transport.** Use a dedicated transport requiring TLS 1.3,
   valid chains and hostname checks, retaining Go's maintained key-exchange
   defaults. No user-defined cipher or hand-built ML-KEM composition is added.
   Loopback tests observe X25519MLKEM768, reject TLS 1.2 and bad certificates,
   and distinguish a valid classical TLS 1.3 exchange. [Go 1.26 TLS changes](https://go.dev/doc/go1.26#crypto/tls).
3. **Do not infer negotiation.** Offering PQC is different from observing it;
   hybrid key agreement is different from PQ authentication. Actual provider
   handshakes, proxies, origin links and certificates need separate evidence.
   TLS 1.3 classical fallback remains interoperable for public asset reads;
   it is not labeled post-quantum. Sensitive broker transport remains gated.
4. **Retain the owner envelope.** AES-GCM, AAD binding, per-subject custody,
   nonce-use permits, deletion tombstones and default redaction remain required.
   No live KMS, durable identity, session store or production route is enabled.
5. **Scan known Go vulnerabilities.** Pin `govulncheck` v1.10.0 as a CI/developer
   tool. The tool uses the Go vulnerability database and the active platform/
   compiler; a clean result is limited to that database and build configuration.
   It is not an independent audit or a PQC proof. [Go vulnerability management](https://go.dev/doc/security/vuln/).
6. **Measure SSH key agreement.** Use the installed hybrid-capable Git OpenSSH
   for the authorized test-server verification, requiring only hybrid KEX and
   keeping strict known-host checking. An actual connection selected sntrup +
   X25519; the host signature remains Ed25519. Global SSH configuration, server
   daemon and authentication keys are unchanged. [OpenSSH PQC guidance](https://www.openssh.org/pq.html).

See [the crypto inventory](cryptography-inventory.md),
[ADR 0013](../decisions/0013-crypto-patch-and-transport.md) and
[verification evidence](../verification/2026-12-04-crypto-update.md).
