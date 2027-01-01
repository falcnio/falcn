# ADR 0047: Recording gifts first seen on chain

Status: **accepted** by the project owner, 2027-01-01. Built, not deployed.
Plan: §6.3.4, §6.9.1, §7.7.

## Problem

The chain walk reads every NFT of every gift collection but dropped any whose
address was not already on an item, so a gift Telegram had not shown us stayed
unknown. Plan §6.9.1 makes the chain the first step of covering every number.

## What the chain gives

An NFT's metadata has the gift number ("Chill Flame #353717"), a media address
with the collection's prefix in lower case, and the model, symbol and backdrop
names. `item.minted` also needs rarity, sticker documents and backdrop colors.
Some metadata carries the original sender, recipient and message; the reader
does not decode that field.

## Decision

1. `ton-gifts-indexer -mint` stores an NFT that is not on record. It is off
   unless asked for, and `-mint-limit` bounds one run.
2. The number must agree between the name and the media address. The slug uses
   the collection's observed prefix.
3. Rarity and art come from the trait names already stored for the collection,
   which Telegram gave us. A gift with a name we have not stored is left out and
   counted; it is recorded once a Telegram read has supplied the trait.
4. A model with a rarity tier means a crafted gift. On production this matched
   Telegram's flag on every one of 963,260 gifts (2027-01-01).
5. The event is the existing `item.minted`, source `ton`, with an id from the
   NFT address and slug. Its holder is recorded by the same sweep.
6. A gift already stored stays one row. A later mint only adds the chain address
   of a gift stored without one, and only when all three traits agree. A later
   Telegram read of a gift recorded from the chain lands on that row.

No new event type, schema change or migration.

## Rejected

Making rarity and art optional in `item.minted`. It would also record gifts with
trait names never seen, but needs projector and API changes and leaves trait
rows without art.

## Consequences

- Deploy the projector before running with `-mint`. The old one ignores a mint
  for a stored gift, and the same event is not sent twice, so an address would
  never be added.
- The Telegram gap reader takes its missing numbers from its own sweep and
  journal, not the database. It still reads gifts recorded from the chain until
  it is changed to skip them.
- Every sweep reads the sale contracts of the gifts on record again, so more
  gifts on record make each sweep longer.
