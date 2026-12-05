# ADR 0019: Block-bound numeric auction getter capture

Status: accepted for bounded Phase 0 evidence only.
Date: 2026-12-05. Plan: §6.3, §7.3/§7.7, §16, §18, §20.2/§20.4.

The immutable catalog, numeric getter decoder and account-code sample are separate
boundaries. Connecting them requires exact request/block binding and privacy
filtering before a live response can be written. Provider assertions must remain
distinct from cryptographic deployment/state proof and lifecycle evidence.

Add an opt-in capture mode that first uses the existing two-read code capture.
If code is unavailable, inactive, suspended or unknown to the pinned catalog,
return unavailable facts and skip the getter. Otherwise make exactly one
`runGetMethod` call with the same canonical account, the catalog's fixed
`get_telemint_auction_state` method, an empty argument stack and the requested
masterchain sequence. No polling, retries, redirects, arbitrary method selection
or unanchored fallback is added.

Require the getter's returned workchain, shard, sequence and root to match the
code sample's masterchain block. If both responses provide a file hash, require
agreement too. Missing or mismatched block evidence fails closed. The API does
not echo the account or method, so those remain request context. Block agreement
does not authenticate the provider or prove what code executed.

Reuse the numeric-only decoder: never decode, hash or copy bidder slot zero.
Keep exact uint120 amount strings, uint32 timestamps and raw deadline sentinels.
On exit 219 or other getter failure, every numeric field remains null. Exit 219
means only `no_auction_reported`; it cannot remove a listing, identify a winner,
establish sold/cancelled/active status, or create an event. Currency units and
fees/FX remain outside this boundary.

The closed bundle nests the normalized code record, optional getter block/state
and only the additional getter call metadata. Require two total calls when
skipped and three when attempted. Dataset labels follow the nested code record;
the older unattributed getter sample cannot be relabelled recorded. Validate
both snapshot digests, exact catalog metadata, block relationships, call order and
derived facts. Digests provide normalized integrity, not signatures; discarded
raw code/stack cannot be independently rehashed or reexecuted on replay.

Always retain `deployment_verified=false` and `outcome=unavailable`. Exclude raw
code, storage, balance, transaction identity, bidder, sender/recipient/message,
owner and profile data. Offline replay initializes no client and reads no credentials.
CLI summaries omit public NFT addresses and block/code hashes as well.

Nine synthetic states cover success, observed zero, no auction, failure and five
code-skip conditions. One bounded public catalog NFT sample returned code/getter
block agreement and exit 219. Successful live numeric output and other contract
families remain unmeasured. No public route, storage migration or canonical event
is introduced. Full Spike B and Phase 0 remain open.

Source: [official runGetMethod contract](https://docs.ton.org/api/v2/run-method/run-get-method)
and the [pinned catalog](../../api/upstream/ton-telemint/pin.json).
See [runbook](../../ops/runbooks/ton-auction-capture.md) and
[verification](../verification/2026-12-05-ton-auction-capture.md).
