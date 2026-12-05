# ADR 0018: Provider block-bound account code evidence

Status: accepted for Phase 0 evidence capture; no cryptographic deployment proof.
Date: 2026-12-05. Plan: §6.3, §7.2–7.3/§7.7, §16, §18, §20.2/§20.4.

The pinned TON catalog establishes reference provenance. A getter response alone
does not bind that reference to code deployed at an account or block. Add a
separate bounded account-code sample before connecting live auction getters.

Capture makes exactly two reads at the fixed Toncenter origin: v3 masterchain
head, then v2 `getAddressInformation` with the canonical account and that head's
`seqno`. The returned masterchain workchain, shard, sequence and root must agree.
Missing or mismatched coordinates fail without a current-state fallback. V2 does
not echo the account; the account remains request context, not a verified response
identity. One provider's agreement is not a consensus, state or inclusion proof.

Select only account state, suspension, code and block fields. Discard account
storage, balances, transaction bodies and all owner/bidder identities. Only an
explicit active, nonsuspended state permits code hashing. Persist code hash,
bounded graph statistics and optional catalog metadata; never raw code or storage.
Missing facts remain null/unavailable, and unknown code hashes remain unrecognized.

Compute TON representation hashes, not SHA-256 of serialized BOC bytes. Support
one complete root, ordinary level-zero cells and exact type-2 library-reference
cells, indexed/unindexed encodings and optional verified CRC32C. Reject other
exotic/level/cache forms. Bound bytes (256 KiB), cells (2,048) and depth (1,024)
before expensive work; traverse the forward-reference DAG without recursion.
Keep the root cell hash distinct from a contained library target hash. Never fetch
or resolve a library, or claim library availability or successful execution.

Use 32 independent `@ton/core` 0.63.1 vectors from synthetic cells and one public
code-only catalog fixture. The development oracle is installed outside source,
with install scripts disabled; no runtime dependency is added. The pinned MIT
license is retained. Malformed graph/CRC tests, fuzz smoke tests and private-field
poisoning supplement those vectors.

Closed Go/JSON contracts require `deployment_verified=false` and
`outcome=unavailable`. Offline replay validates shape, catalog lookup, coordinates,
call order/timing, digest and derived facts. Since raw code is intentionally absent,
replay cannot recompute its representation hash. The snapshot digest detects
accidental changes; it is not a signature or authentic provider evidence.

One live public catalog NFT sample matched the requested masterchain block and a
catalog code hash. This establishes narrow response compatibility only. No live
auction getter, canonical event, public route, schema migration, ownership link,
freshness claim or automated polling is introduced. Proof verification, library
resolution, full lifecycle decoding and remaining Spike B gates stay open.

Sources: [Toncenter v2 account information](https://docs.ton.org/api/v2/rpc/get-address-information),
[BOC](https://docs.ton.org/foundations/serialization/boc),
[cells](https://docs.ton.org/foundations/serialization/cells),
[libraries](https://docs.ton.org/foundations/serialization/library),
[canonical BOC TL-B](https://github.com/ton-blockchain/ton/blob/master/crypto/tl/boc.tlb).
See [the runbook](../../ops/runbooks/ton-account-code.md) and
[verification](../verification/2026-12-05-ton-code.md).
