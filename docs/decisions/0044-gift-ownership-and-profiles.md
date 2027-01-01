# ADR 0044: Finding gift owners, and profiles

Status: **proposed**. Nothing here is built. The project owner has to agree to
the profile rules before any of it starts.
Date: 2027-01-01. Plan: §3.2, §6.2–6.4, §6.10, §7.2, §12, §16.

## What was asked

Make on-chain data the main source for gifts, take their history from Fragment,
find the owner wallet and the Telegram owner, and give each owner a profile with
their wallet, gifts, prices and total value.

## Measured

- Chill Flame: 68,287 of 451,842 issued gifts are on-chain, 15.1% (TonAPI
  enumeration and `t.me/nft/ChillFlame-337`, 2027-01-01). It was 12.9% on
  2026-12-11. One collection only.
- Live coverage: 898,583 of 12,229,474 issued gifts known, 7.35%, over the 117
  collections that have a denominator.
- Owners, with server account 1 (`ops/measure_gift_coverage.py`, counts only):
  of 560 gifts none carried a Telegram account id, 490 carried a wallet address
  and 70 only a display name. Public `t.me/nft` pages showed a name or an
  address, no account link, on 9 sampled gifts.

So the chain alone cannot be the source, and an owner's Telegram profile cannot
be reached from a gift.

## Finding gifts and owners

A gift is `(collection, number)`, with numbers from 1 to the issued count, so
what is missing is always known. Chain first, then the resale sweep, then every
missing number one by one (plan §6.9.1). Reading profiles to speed this up is
not possible: there is no account to read.

## History

For on-chain gifts, `fragment.com/gift/<slug>` shows the owner wallet and the
ownership history, as username pages do. Other gifts have only what we observe.

Update, 2027-01-01: the owner approved this step alone and it is built
([ADR 0045](0045-fragment-gift-history.md)). Measured since: a page carries only
the newest five changes, not every one.

## Value

- Estimate: the highest floor among the gift's collection, model, backdrop and
  symbol, each floor counted only with at least three live listings.
- Show the last sale and Telegram's own estimate beside it, never mixed in.
- A profile total sums the estimates and says how many gifts have none. A
  missing price is not zero. No machine learning.

## Profiles

A gift gives a display name at most, so a profile cannot start from a gift's
owner. It can start from the person or from a username.

| | Looked up by @username | Claimed profile |
|---|---|---|
| Who | any public username a visitor types | the owner, signed in with Telegram and proving the wallet with TON Connect |
| Gifts | those Telegram shows on that profile, read on demand | those, plus everything the proven wallets hold |
| Wallet | only beside a hosted gift, where Telegram itself gives it | the proven addresses |
| Total | of the displayed gifts | of everything |
| Visible to | signed-in visitors; the person can hide it | only the owner, unless they publish it |

We do not work out a stranger's wallet from their usernames or hosted gifts, or
list that wallet's other holdings under their name.

Nothing about the person is stored for a lookup. Anything kept for a claimed
profile is encrypted through `private_subjects` (`AGENTS.md`). Gift senders,
recipients and messages are never read.

## Order of work

1. Every number one by one (built; needs deploying and enabling).
2. Gift history and owner wallet from Fragment for on-chain gifts.
3. Claimed profiles, then lookup by username, with the value estimate.

## Risks

Telegram may limit or ban the account that reads profiles, and its terms on this
have not been reviewed. Fragment may block the server. Both need the §16 review.
