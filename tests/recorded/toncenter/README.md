# Public Toncenter NFT samples

Only `ton-sample` output belongs here. It keeps NFT/collection asset identifiers,
transaction/message hashes, logical time, execution flags and provider-reported
masterchain inclusion. It never retains owner wallets, message destinations that
do not match the NFT, source wallets, payloads/comments, address books or metadata.

This is a typed wire projection, not a raw provider response or signed chain
proof. Index 0 is the application's explicit inbound-message convention and is
assigned only after matching the transaction, NFT account, non-bounced message
and TEP-62 transfer opcode. Missing evidence stays null. No pending observation
is invented from absent finality data.

The sample is a generic NFT transfer. It has not been linked to a Telegram gift,
sale contract, collectible name or venue. No ownership event is published; that
still requires the typed encrypted ownership payload and durable event path.
