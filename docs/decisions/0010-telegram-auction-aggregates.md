# ADR 0010 — Release-auction aggregates before persistence

Date: 2026-12-04. Status: accepted for the bounded Phase 0 source slice.
Plan: §6.2.1, §6.5, §7.7, §16, §18 and §20.2.

The next remaining Telegram method family is release auctions. Add a Python
SDK boundary, a closed normalized JSON Schema, a Go consumer and synthetic
replay fixtures for `payments.getStarGiftAuctionState`. This does not publish
an `auction.updated` event, apply a cache, or open a public route.

Select only the observed gift ID and public auction state. Keep exact whole
Stars as decimal strings, sparse bid positions and amounts, round segments and
their extension parameters, timing, counts and the source version. Never read
or retain `top_bidders`, `user_state`, `users`, `chats`, bidder dates, media,
gift issuer/recipient fields or the finished state's Fragment URL. The global
minimum bid is retained; the session's personal minimum is excluded.

Keep three distinct response shapes. `active_or_pending` describes the source
constructor without inferring that bidding is active at observation time.
`finished` contains only the final aggregate fields; missing counts stay null.
`not_modified` requires a nonzero requested version and contains no replacement
state. It alone is insufficient to establish cached facts or refresh their age.
Old active versions remain evidence, even if below the requested version. A
future projector must apply only increasing active versions, and treat finished
state as irreversible; that projector is outside this slice.

Round entries describe segments, starting at `num` until the next segment, not
necessarily individual rounds. Bid checkpoints preserve their sparse positions.
Neither `last_gift_num`, `gifts_left` nor catalog stock becomes an issued
collectible supply denominator or an item-existence assertion. Positive signed
32-bit UTC timestamps and bounded nonnegative counters are currently supported;
unsupported pending-state sentinels fail closed until documented evidence exists.

Use a separate ten-symbol auction watchlist/pin. The original 38-symbol gift
selection and existing fixtures are unchanged, preserving their provenance.
Both selections are verified offline and checked by separate nightly matrix
jobs. The auction pin was selected from the official schema at
`2026-12-04T01:57:41Z`; its selection SHA-256 is
`ae1ad74d97ada21e8d7540090970e2333594ef2472eaa435496b732dc436d961`.
The existing selection was unchanged in that same response. No schema layer is
invented where the machine-readable document does not provide one.

An optional capture uses the existing memory-only login/logout helper. It reads
the catalog once, selects an actually observed gift with the auction flag, and
makes at most one auction request with a 30-second deadline and no retry. An
explicit gift ID must match that catalog. Conditional reads require an explicit
gift ID and version. Unknown candidates make zero auction calls. Only the closed
auction projection is eligible for a newly created file. No live auction sample
or polling/session budget has been measured in this checkpoint.

Primary references reviewed on 2026-12-04:

- [Official auction flow and version semantics](https://core.telegram.org/api/auctions)
- [Auction method](https://core.telegram.org/method/payments.getStarGiftAuctionState)
- [Active/pending state](https://core.telegram.org/constructor/starGiftAuctionState)
- [Official machine-readable schema](https://core.telegram.org/schema/json)
