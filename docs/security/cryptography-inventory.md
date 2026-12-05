# Lochin cryptographic dependency inventory

Reviewed: 2026-12-04 (Asia/Tashkent). Source: current repository, observed local
tool versions and [the primary-source news review](2026-12-04-crypto-review.md).
This is a Phase 0 inventory, not a completed PQC migration or assurance audit.

| Surface | Current evidence | Migration / remaining gate |
|---|---|---|
| Owner identity at rest | `libs/privacy`: AES-256-GCM, random nonce, AAD-bound environment/subject/key/schema, closed typed payload; synthetic custody only | Durable reviewed broker/custody, permit counters, tombstone/backup erasure, entitlements and restore drills before live personal data |
| Go runtime / builder | Module, CI and Docker moved from 1.26.5 to supported 1.26.11; patched SDK used for new verification | Continue supported patch review and pinned known-vulnerability scans; earlier evidence retains its actual historical compiler |
| Go Toncenter HTTPS | Owned transport, TLS 1.3 minimum, normal certificate/hostname verification; Go hybrid defaults retained; local hybrid and classical handshakes distinguished | Actual provider/proxy/origin negotiation unmeasured; TLS 1.3 or supported curves alone do not prove PQC; no live API request in this update |
| Python Toncenter probe | Workstation Python 3.12.10 / OpenSSL 3.0.16; default context minimum observed as TLS 1.2; no TLS change applied to this opt-in probe | Review Python/OpenSSL patching and verified TLS/PQC negotiation separately; do not label it protected by the Go transport change |
| Telegram SDK source | Memory-only opt-in Telethon login; original gift details and bidder identities discarded by constructor-checked public adapters | Upstream protocol cryptography/PQC is outside this patch and unmeasured; no active persistent session or new login |
| Server administration | Strict known-host verification and external owner-only temporary key copies; system Windows OpenSSH 9.5p2 lists no hybrid KEX; installed Git OpenSSH 10.2p1 supports ML-KEM and sntrup; one real server connection negotiated `sntrup761x25519-sha512@openssh.com` with `ssh-ed25519` host authentication | New verification commands restrict KEX to compatible hybrid schemes; host authentication remains classical. This does not establish PQ signatures, a fully updated SSH stack or protection of previous sessions |
| Public gateway | Loopback HTTP in isolated test Compose; no public TLS endpoint | Reviewed edge/origin TLS, certificate/key lifecycle, observed key exchange and authentication before publication |
| Event IDs / fixture integrity | SHA-256 with domain-separated identity and content digests | Hashes supply integrity/identity consistency, not signatures, secrecy or upstream authenticity |
| Daily manifest signatures | Ed25519 is in the unchanged plan; no signer or published snapshot exists | Record PQ signature agility/dual-signature decision before shipping long-lived signing; changing the plan's signer requires a separate reviewed decision |
| Partner authentication / webhooks | OAuth2/mTLS and HMAC are planned; no live partner keys or feed | Inventory key establishment, PKI, JWT signatures and HMAC secrets independently when implemented |
| TON / venue protocol | Public asset facts through fixed-provider adapters; Lochin holds no wallet keys | Chain and venue signatures are external dependencies; do not claim this repository upgrades their consensus/protocol cryptography |

No secret values, personal identifiers, private keys, tokens or source credentials
belong in this inventory. Version/capability observations are scoped to the
workstation/date. Current remote key exchange and final test results belong in
the linked verification record, not in assumptions about all future connections.
