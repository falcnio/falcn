# Phase 0 measurement register

Source: plan §20.2. All spikes below remain open. Foundation smoke tests do not
replace measurements on upstream sources or the target datasets.

The first normalized source contracts and synthetic Telegram/TON fixture servers
are implemented. They support credential-free contract/failure tests, not live
budget or protocol measurements. Current Telegram docs were observed at layer
225; see [ADR 0003](decisions/0003-source-contracts-and-fixtures.md). The schema
watch pins official metadata. The adapter slice captures a sanitized catalog,
one resale gift and exact-slug detail for Python/Go replay. Remaining methods,
larger compatibility samples and sale/auction TON decoding are still required. The pin
does not invent a layer number absent from the JSON source.

| Spike | Evidence required for completion | Current state / prerequisite |
|---|---|---|
| A — Telegram budget | Per-method throughput, flood waits, stable session rate, safe polling budget and required session count | Bounded workstation experiment: 162 reads / 160 measured successes, 119.750 s, no observed flood waits, logout confirmed. At target 3 rps, achieved starts were 2.951 catalog / 1.390 resale / 2.828 detail / 2.909 value. This single-item/collection experiment does not establish safe ceilings; encrypted persistent sessions and representative sustained trials remain open |
| B — TON | Provider latency/limits, collection addresses, transfer and sale fixtures, contract code hashes/ABIs, slug mapping, on-chain share, currency units | One observed Telegram gift address binds to its indexed NFT/parent; gift-specific transfer decodes with provider-reported final inclusion. Exact uint256 indexes and non-sequential -1 sentinel retained; no name-derived slug or count inferred. Independent membership, general name mapping, sale/auction/P2P ABIs, budgets, provider comparison and share remain open; TonAPI key still needed |
| C — Media | What official renders contain, one full render, renderer decision, CPU/storage cost and licensing position | Not run; hotlink default, no mirrored or transformed artwork yet |
| D — Filters | Typesense/bitmap/ClickHouse results on 12 M realistic and 50 M synthetic items, load mix and facet-floor cost | Not run; dependencies prepared, no custom engine decision or latency claim |
| E — Compliance | Current terms review, data inventory, media rights, brand checks and privacy decisions | Initial data-boundary ADR written; legal/media and external name checks remain open |
| F — Competitive teardown | Review actual public Swagger docs, record depth, filters, freshness, history and media evidence | Not run; do not infer capabilities from marketing claims |

Every result should record UTC time, source URL or fixture hash, API/schema
version, method and dataset, machine resources, commands, measured percentiles,
errors, limitations and the specific plan estimate it replaces. Keep credentials,
sessions, personal identifiers and account-specific responses out of reports.

Before implementing snapshots, resolve the plan's sequence/time ambiguity:
ingestion order is not event-time order, and late events can arrive after a UTC
cut. Define a consistent commit watermark, an event-time cutoff, late-arrival
policy and catalog-wide events before promising snapshot replay equivalence.

Next development sequence: extend source contracts with sanitized wire fixtures;
measure A/B with authorized credentials; establish normalization, transactional
sequence allocation and idempotent projectors; connect catalog/item coverage;
then proceed to the Phase 1 search/API/web slice. Reread the relevant plan
sections at each checkpoint and update the implementation progress log.
