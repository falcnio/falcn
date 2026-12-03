# ADR 0005 — Public gift facts before serialization

Date: 2026-12-03. Status: accepted for the bounded Phase 0 adapter slice.
Plan: §6.2, §7.2, §7.7, §16, §18 and the Phase 0 source compatibility prerequisites.

The connection checks proved that authentication and a catalog request can work.
They did not validate a parser. Add a small MTProto boundary in
`services/tg-ingest/lochin_tg_ingest` and a user-run three-method capture: catalog,
one resale gift in a collection observed to have resale stock, and that gift's
exact observed slug through the unique-detail method.

Extract fields into fixed dictionaries before serializing anything. Never call
SDK `to_dict`, serialize an entire response, traverse users/chats, or inspect
original sender/recipient/message fields. Entire original-details attributes are
dropped. Owner/host/bidder identities, document access hashes/references and media
content are absent. Private data cannot enter replay/quarantine files through a
generic payload. Unsupported required constructors fail closed with a sanitized
error; a production quarantine topic and alerts are still future work.

Used object constructor IDs must match the checked-in schema pin. Known optional
SDK fields outside the allow-list are ignored. Unknown attribute kinds, duplicate
visual attributes, invalid ranges and missing required facts fail. Slug case,
decimal-string IDs, rarity variants and false/true flags are preserved. Friendly
TON gift addresses are converted only after tag and CRC validation; no owner
address is read. No document or artwork is downloaded.

`starGift.availability_remains` means unsold base gifts, and its `availability_total`
is initial base supply. These do not establish the issued collectible count from
`starGiftUnique.availability_issued`. The normalized catalog therefore records
`issued: null`. Title/total can also be unavailable. Make these explicit nullable
facts in the source contract while requiring the keys, so missing fields cannot
silently become zero. Existing synthetic known counts remain unchanged. The
gateway stays disconnected, and future projectors must resolve unavailable facts
before applying a database table that requires them.

The fixture is a versioned public wire projection plus expected normalized
observations, with source method, timestamp, client layer and content digests.
It is not a raw MTProto recording. Python replays the projection; Go validates
the resulting normalized contract. Live and synthetic datasets are labeled
separately. This is a sample compatibility check, not the plan's full 24-hour
replay, full inventory, resale pagination or budget spike.

Credentials stay external and login uses memory-only sessions with logout
attempted. Persistent sessions still require the planned encryption lifecycle.
No personal-data store, durable event publication, public route or migration is
introduced in this slice. Toncenter transfer enrichment must likewise supply
real message coordinates and finality before emitting canonical events; the
transfer-list smoke check is not evidence for those missing facts.

Primary references reviewed:

- [Base gift fields and stock semantics](https://core.telegram.org/constructor/starGift.md)
- [Unique gift identity and collectible supply](https://core.telegram.org/constructor/starGiftUnique.md)
- [TON internal/friendly address formats](https://docs.ton.org/foundations/addresses/formats)
