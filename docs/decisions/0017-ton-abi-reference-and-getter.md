# ADR 0017: Pin catalog identity before decoding auction getter numbers

Date: 2026-12-05. Status: accepted for Phase 0 reference/replay work.
Plan: §6.3, §7.3/§7.7, §16, §18.2 and §20.2/§20.4. The plan is unchanged.

Previous indexed sale/auction/telemint slices did not pin deployed ABI references.
The [official TON ABI catalog](https://github.com/ton-blockchain/abis) publishes
source metadata, code hashes and typed interfaces. Public Git `ls-remote`
resolved revision `7dc57067d85c95dc25c09ccaaf108eaba62f6303`; four selected raw
files were fetched at that exact revision, with SHA-256 recorded in
[the pin](../../api/upstream/ton-telemint/pin.json). This successful retrieval
supersedes the earlier retrieval limitation for this reference only; historical
records retain their actual outcomes.

## Decision

Retain the original MIT license, telemint metadata and two typed interfaces.
Select `TelemintNftItem` and `TelegramGiftNftItem` with three catalog code hashes.
An offline verifier checks exact bytes, metadata selection, five-slot getter
layout, method and known exit code. CI runs it. Go validates a compiled pin
digest and embedded source-file digests, and exposes immutable local lookup
results. Unknown/malformed hashes cannot select an invented family or method.
Reference changes require reviewed pin/code/schema/fixture updates; they are
never accepted automatically.

Add numeric projection of `get_telemint_auction_state` only. Drop slot zero
(bidder) without decoding, hashing, pseudonymizing or serializing it. Select
bid/min-bid as exact unsigned 120-bit integer strings and bid-time/deadline as
raw uint32 values. Preserve zero and the maximum uint32 sentinel. No deadline
arithmetic, winner, bid count, settlement, current listing or finality is inferred.
Failure results retain an exit code and nullable unavailable numeric fields;
catalog exit 219 is reported as `no_auction_reported`, never a removal event.

A supplied code hash matching this catalog does not prove the code running at
any account/height. Samples therefore require `deployment_verified=false` and
an unavailable lifecycle outcome. Input provenance is `unattributed`, unless a
fixture is explicitly synthetic. A recorded/live dataset claim is rejected.
The helper makes no RPC calls; the CLI only adds offline replay. There is no
account/height/proof assertion, public route, canonical event or storage change.

Closed normalized JSON rejects private/extra/missing/alias fields and forged
reference metadata. Source parsing rejects malformed/duplicate/aliased input
while ignoring private/error stacks. No original gift details, bidder/owner
identities, media, profile linking or machine learning is introduced. Raw
source response bodies are not retained. The pinned protocol declarations
contain field names, not personal response data.

## Boundaries and verification

Six synthetic examples cover the three known hashes, zero values, the raw gift
deadline sentinel, no-auction and other getter failure. Tests cover catalog/file
tampering, rehashed layout drift, exact bounds, private-slot omission, immutable
lookup copies, reference/provenance forgery and credential-free CLI replay.
See [verification](../verification/2026-12-05-ton-abi-getter.md) and
[the runbook](../../ops/runbooks/ton-abi-getters.md).

Anchored account/code verification, real getter compatibility, code-cell/hash
proofs, live sanitized fixtures, complete ABI/event decoding, currency/lifecycle
evidence, P2P, source metrics/alerts/dashboard and sustained production budgets
remain open. Catalog retrieval or reference recognition does not complete Spike B.
