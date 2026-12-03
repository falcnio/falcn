# ADR 0008 — Bind an observed gift to indexed NFT and parent addresses

Date: 2026-12-03. Status: accepted for the bounded Phase 0 discovery slice.
Plan: §6.3.2, §6.3.4, §16, §18 and Spike B (§20.2).

Start chain discovery from the exact `gift_address` and case-sensitive slug
already observed in a sanitized Telegram resale/detail capture. Telegram
documents `gift_address` as the NFT address for chain-backed gifts. Export a
small public reference only after replaying that source capture and checking
resale/detail agreement on item ID, gift ID, slug, number and normalized NFT
address. Preserve a missing address as null; do not search for a substitute or
derive a slug prefix from the display title.

The reference retains the detail title/time, client layer, schema selection
digest, validated records digest and SHA-256 of the complete source file. These
digests provide local replay provenance, not upstream signatures. Reference
export is offline and does not create or load a Telegram session.

Query Toncenter's indexed NFT endpoint for that exact address, then query the
reported parent collection only when an explicitly initialized item and parent
are present. Both returned addresses must equal their requested normalized
addresses. There are at most two bounded application GET calls to the fixed
Toncenter HTTPS host, using its API key header and protected external config.
No content/metadata URI or media is fetched. A null reference address requires
zero provider calls, and absent provider evidence stays unavailable.

Persist only closed typed public asset projections: NFT/collection addresses,
nullable initialization, exact index strings, optional code/data hashes and
transaction logical times. Keep NFT item index as an unsigned uint256 decimal
string, independent of Telegram gift number. Collection `next_item_index` allows
an unsigned uint256 decimal string or the exact `"-1"` sentinel that TEP-62 uses
for non-sequential collections. Preserve missing values as null and never turn
the sentinel into unsigned zero, supply or a count. This slice uses neither
index field as a measured coverage denominator. Code hashes are observations;
this slice does not establish contract ABIs or approve a contract implementation.

Compare a supplied `content.name` in memory against the exact observed Telegram
`title + " #" + num`, then retain only a nullable boolean. Missing names yield
null; different observed names yield false. Never retain the raw metadata name,
arbitrary metadata, descriptions, URLs, owners, wallets, address books, original
gift sender/recipient/message or bidder identities. A name match is a diagnostic
for this already-bound item, not a general name-to-slug parser. A different name
does not invent an alternative slug or replace the address binding.

Label matching item and collection relationships `provider_reported`. An indexed
parent pointer and a separate collection lookup do not establish independent
collection membership. TON's verification procedure additionally obtains the
item's index and compares its address with the result of the collection's
`get_nft_address_by_index(index)`. Those getter checks and proof verification
remain open. This slice publishes no ownership/finality event and makes no
production collection mapping write.

Allow the existing transfer sampler to target that same observed NFT through
an optional canonical raw `-nft-address`. Filter the transfer query by the API's
`item_address` parameter, require the returned `nft_address` to equal it, then
retain the existing exact transaction and masterchain-head checks. This remains
a separate three-call sample with the original closed transfer bundle format.
Link its public NFT address back to the saved reference; this CLI mode does not
embed or independently validate the full reference provenance. The terminal
uses `filtered_nft_sample_only` and contains no source address. Default generic
capture and its `generic_nft_sample_only` scope remain unchanged. Filtered
capture, discovery and the two offline replay selectors are mutually exclusive.

Write immutable new reference/bundle files and support credential-free closed
replay with digest and derived-fact verification. Preserve the existing generic
transfer sample format and CLI behavior. The terminal exposes aggregate binding
facts only; fixture timestamps and durations belong to the actual captured
evidence. No live success, timing, production SLO or completed Spike B is claimed
by this decision.

One observed binding cannot establish complete collections, exported-item counts,
on-chain share, provider limits or TonAPI/Toncenter agreement. Broader mapping
compatibility, independent membership verification, sale/auction/P2P ABI evidence
and all remaining Phase 0 gates remain open. Operational commands and failure
semantics are in [the discovery runbook](../../ops/runbooks/gift-discovery.md).

Primary references:

- [Telegram unique gift fields](https://core.telegram.org/constructor/starGiftUnique)
- [Toncenter NFT items](https://docs.ton.org/api/v3/nfts/get-nft-items)
- [Toncenter NFT collections](https://docs.ton.org/api/v3/nfts/get-nft-collections)
- [Official Toncenter Swagger, observed version 1.2.6](https://toncenter.com/api/v3/doc.json)
- [Independent NFT collection verification](https://docs.ton.org/contracts/standard/tokens/nft/verify)
- [TEP-62 collection data and non-sequential index sentinel](https://github.com/ton-blockchain/TEPs/blob/master/text/0062-nft-standard.md)
