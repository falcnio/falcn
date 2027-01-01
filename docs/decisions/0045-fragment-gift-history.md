# ADR 0045: Read gift history from Fragment's gift pages

Status: accepted (project owner, 2027-01-01). Implemented.
Date: 2027-01-01. Plan: §6.1, §6.4, §16. Step 2 of ADR 0044.

## Decision

The owner allowed the gateway to read `fragment.com/gift/<slug>` and to keep the
wallet and ownership history the page shows:

- A page is read only when someone opens that gift, and only for a gift we have
  seen on the TON blockchain. There is no collector and no bulk fill.
- Gift pages and username and number reads share one limit of 20 a minute.
- A page is held for ten minutes before it is read again. Every answer carries
  the time the page was read.
- Served at `GET /v1/items/{slug}/fragment` and shown on the gift page.

The approval was given in the session that coordinated this work ("yes, allow it
and pass that on") and relayed to the session that built it. It covers this
scope, not merging or deploying.

## Privacy

- Wallets are never linked to Telegram accounts.
- A wallet's domain is kept only when it ends in `.ton`. A `.t.me` domain is a
  Telegram username, so it is dropped.
- Some pages have a "Gifted to <name>" line. That is the original recipient.
  The parser never reads it, and no page HTML is stored.

## Measured

Nine real gift pages and two gifts without one, read by hand on 2027-01-01.

- The URL takes the slug in lower case. A gift without a page is redirected
  (302) to `https://fragment.com/`. Seen for a number past the supply and for a
  gift whose `t.me/nft` page shows only a display name.
- The page shows the owner wallet twice (attributes and sale box). Both equalled
  the buyer of the newest history row on all nine.
- The history has one row per change: "Minted", "Transferred" or a price, the
  date and the receiving wallet.
- **It carries only the newest five rows.** Older ones sit behind Fragment's
  private interface, which is not used. Two of the nine pages were cut off.
- The sale box says "Minted on <time>", or a price and "Purchased on <time>" for
  a gift last sold on Fragment, which then shows no mint unless the history
  still reaches it. One page showed a mint time of 1970-01-01, so a time before
  2024 is treated as unknown.
- The label "Sold" stood on all nine, including gifts never sold. It means only
  that Fragment is not selling the gift, so it is not stored.
- While a gift is listed on another marketplace, the owner is that
  marketplace's sale contract, not the seller (one gift, compared with TonAPI).

Not measured: a gift listed for sale or auction on Fragment itself, and a row
with a price in the history.

## Consequences

- The mint and early changes are missing for a gift that has moved often. What
  was read while still shown accumulates; changes between two reads can be lost.
  The API reports `more_ownership` and the web page says so.
- A full history could be rebuilt from the chain instead. That is a separate
  source and is not built.
- The API's `owner` is what the page shows. It can differ from the item's
  `owner` from our own chain reads, which has its own check time.

## Risks

Fragment has no official API and its terms have not been reviewed for this use
(plan §16). If it blocks the server, username and number reads stop too. A
visitor with an API key can use the shared budget by opening many gifts.
