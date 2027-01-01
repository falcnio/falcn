# ADR 0043: Store and serve Fragment's username and number data

Status: accepted (project owner, 2027-01-01). Implemented for usernames; numbers
are not yet collected.
Date: 2027-01-01. Plan: §6.1, §6.4, §6.6, §16.

## Decision

The owner asked that everything available from Fragment be stored and hosted by
our own API. The gateway reads Fragment's public market lists and username
pages, stores what they show (state, prices, auction end, bids, sales,
transfers, offers, and the TON wallet and domain beside each) and serves it.

This changes two earlier rules: no bulk HTML reading, and never storing bidder
identities. Both now have this one exception. Bidders in Telegram release
auctions (§6.5) and gift senders and recipients stay unstored.

## Limits

- No private Fragment interface, token or login. A page carries only the newest
  ten entries of each history, so older ones are known only if they were read
  while still shown. Rebuilding them from the TON blockchain is not done.
- One shared limit of reads a minute; the background collector leaves room for
  visitors.
- Wallets are never joined to Telegram accounts.
- Stored facts carry the time they were read. They are not labelled fresh.

## Risks

Fragment has no official API. It may change its pages, which reads as
unavailable rather than empty, or block the server. Its terms have not been
reviewed for this use; that review belongs to plan §16.
