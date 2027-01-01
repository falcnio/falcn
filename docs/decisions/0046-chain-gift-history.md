# ADR 0046: Read a gift's full ownership history from the TON blockchain

Status: accepted (project owner, 2027-01-01). Implemented, not deployed.
Date: 2027-01-01. Plan: §6.3, §7.7, §8. Follows ADR 0045.
Measurement: [verification](../verification/2027-01-01-ton-gift-history.md).

## Context

Fragment's gift page carries only the newest five changes. The chain has all of
them, and on the three gifts compared Fragment's rows are the chain's rows.

## Decision

The owner approved this design in the session that coordinated the work ("Yes,
build it"), relayed to the session that built it. It covers building, not merging
or deploying.

1. **Source: Toncenter v3.** TonAPI's per-item history is deprecated, groups by
   trace, mixes in other NFTs and does not give the item's transaction hash.
2. **Read on demand**, when someone opens a gift seen on chain; no backfill now.
   The first read takes two calls: the transfers, and the creating transaction,
   which also names the first owner (the recipient of its
   `nft_ownership_assigned` message; 6 of 6 measured). Later reads ask only for
   transfers after the last stored `lt`, at most every ten minutes.
3. **Store in the event log.** The mint and every transfer become final
   `item.owner_changed` events with the usual identity (transaction hash, `lt`,
   message index 0, finality). A new `basis: "history"` marks them: the projector
   records nothing from them, so an old transfer never replaces a newer holder,
   also on rebuild. The mint has no `from_wallet`. The payload keeps only facts
   that cannot change: the wallets, the transaction and the trace id. Transfer
   payloads and comments are never decoded.
4. Migration `020` adds one operational table, `gift_chain_reads`: when each gift
   was last read, up to which `lt`, and what the index said about the addresses
   (wallet, sale, auction or Telegram custody, and a `.ton` domain). Those can
   change, so they are not in the events, where they would break redelivery.
5. **API:** new `GET /v1/items/{slug}/ownership` with the mint, the holder and
   every change of holder. The events keep every transfer; those of one trace are
   answered as one change (a listing is not two owners). It carries `observed_at`, and `stored` when the
   chain could not be read. A change gets a price when a stored Fragment row has
   the same second and wallet; this causes no Fragment read. `/fragment` is
   unchanged.
6. **Web:** the ownership table comes from the chain. The Fragment read stays for
   its sale price, and its five rows are the fallback when the chain cannot be
   read.
7. **Limit:** `LOCHIN_TONCENTER_API_KEY` takes a free Toncenter key (10 a
   second). Without one the gateway sends a request every 1.5 s and shares the
   server's limit with the owner sweep. A read that would wait over 6 s answers
   429.
8. Remove `ton-gifts-indexer -mode history`, which records other gifts'
   transfers (see the measurement).

## Alternative: backfill every gift

For the 232,640 on-chain gifts known on 2026-12-31: about 2,300 calls for
transfers at 100 gifts each, plus one call a gift for mint times (about four days
without a key, seven hours with a free one). About 900,000 events, then thousands
a day for a large collection alone. The counts extrapolate one batch of one
collection, and disk use is unmeasured. Plan §6.3.4 still calls for this; the
decision only puts it later, where it can reuse the same reader.

## Consequences

- A gift nobody has opened has no stored history.
- The projector must be updated before the gateway: an older one quarantines the
  new basis.
- Chain history also appears in `/v1/items/{slug}/history`, ordered by the time it
  was recorded, not by the time of the transfer.
- `AGENTS.md`'s wallet exception names Fragment's pages only. Chain wallets were
  already stored by the owner sweep; naming them there is still to be agreed.
- A listing's price is not read from the chain, so a change has one only where a
  stored Fragment row matches.
