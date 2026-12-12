# Spike B (TON) completion pass — 2026-12-12

Scope: finish every Spike B step completable from recorded/public bounded
evidence (plan §6.3–6.4, §20.2 Spike B). HEAD at start: `343270b`, tree dirty;
this pass edits only `ops/measure_onchain_share.py`,
`libs/toncenter/gift_name_test.go`, and this document. Nothing is committed.
`deployment_verified` remains `false` everywhere; nothing below upgrades it.

## Measured vs still open

| Spike B step | Status after this pass | Evidence |
|---|---|---|
| On-chain share, Chill Flame | **Measured** (bounded): 58,188 / 450,477 = **12.917%** | Exhaustive TonAPI enumeration 2026-12-11 (59 pages, `exhausted=true`) replayed today with the new `--share` mode; denominator `availability_issued=450477` observed 2026-12-03T12:27:09Z. Denominator is **8.2693 days** older than the numerator, so the true same-instant share is slightly **below** 12.917% (issued and exports are both non-decreasing). |
| On-chain share, other collections | **Open** — attempted and honestly not measured | See "Extension attempt" below: no other collection in-repo has both an exact recorded issued denominator and an obtainable exhaustive count. |
| Slug mapping rule | **Implemented + test-verified**; one live sample | `ChillFlame-337` ↔ `chillflame-337` (ADR 0028) is still the only live pair. Expanded tests (below) cover the rule and 25+ negative cases. Multi-collection live samples remain **open** — no second collection has both an independent Telegram-observed slug and a chain token name in-repo; a chain-only name would be circular evidence. |
| Getgems sale/auction decoding | **Pinned + one live V3R3 replay re-verified** | Offline pin verifier passes (12 contracts / 12 hashes); recorded auction capture replays and schema-validates (`tests/contract/test_ton_getgems_catalog.py`, 6 tests OK). V4R1 auction decoding remains synthetic-only (no catalog known address). |
| Fragment / telemint decoding | **Pinned**; layout decoding partial | Telemint pin (2 contracts / 3 hashes) and Fragment pin (4 contracts / 4 hashes, incl. confirmed +888 collection `EQAOQdwd…5N`) verify offline. Full storage/message layout and lifecycle proof remain open. |
| Telegram P2P contracts (ABIs, code hashes) | **Open — external blocker** | No Telegram P2P sale/offer entry exists in the pinned official catalog (below). Getgems offer contracts in that catalog are marketplace contracts, not Telegram P2P. No ABI is invented here. |
| Currency units / fees | **Partial** | Decoders retain exact native (nano-Gram) decimal strings; no float money. Unit/fee lifecycle proof from decoded state remains open. |
| Provider latency / rate limits | **Bounded evidence only** | Prior 60-round series stands (see `2026-12-05-ton-provider-series.md` addendum). Today's handful of reads hit HTTP 429 twice on a rapid burst, then succeeded sequentially — an anecdote, not a budget. Sustained/production budget certification remains **open**. |
| Deployment proof | **Open everywhere** | All pins and today's reads are provider-reported at a block; that is not cryptographic deployed-code/state proof. `deployment_verified=false` unchanged. |

## On-chain share extension attempt (2026-12-12, live bounded reads)

Question: can the Chill Flame method extend to the other already-pinned
collections — Fragment usernames (`EQCA14o1-VWhS2efqoh_9M1b_A9DtKTuoqfmkn83AbJzwnPi`),
Fragment numbers (`EQAOQdwdw8kGftJCSFgOErM1mBjYPe4DBPq8-AhF6vr9si5N`), both pinned
with known mainnet addresses in `api/upstream/ton-fragment/info.toml`?

Method recorded: credential-free Toncenter v2 `runGetMethod`
`get_collection_data` pinned at masterchain seqno **111273389** (head read
2026-12-12T04:19:26Z via v3 `masterchainInfo`), executed through the extended
`ops/measure_onchain_share.py --toncenter-collection-data … --seqno 111273389`:

- Chill Flame `EQBlBJ4n01pmYez5VPd8Wo598s8agbQCyVOjucXKxLDAi9r7` (converted from
  the recorded raw `0:65049e27…08b8` by the new `raw_to_friendly`, CRC16-XMODEM):
  HTTP 200, `exit_code=0`, `next_item_index=-1`, `sequential=false`, `count=null`.
- Fragment numbers: HTTP 200, `exit_code=0`, `next_item_index=-1`,
  `sequential=false`, `count=null`.
- Fragment usernames (direct probe at seqno 111273125, 2026-12-12T04:17:45Z):
  HTTP 200, `exit_code=0`, first stack slot `-0x1` — the same sentinel.

Conclusion: **the collection getter is not a counting method for any pinned
collection** — all three are non-sequential (`next_item_index=-1`). No count is
fabricated from it. The remaining numerator route (exhaustive provider paging —
TonAPI public reads returned HTTP 200 without credentials on a 1-item probe)
still lacks an exact denominator for every non-Chill-Flame collection: the
plan's numbers figure (≈136,500) is an approximate secondary-source count from
2026-11-13, usernames are open-ended, and no other gift collection has a
recorded `(collection address, availability_issued)` pair in-repo. A share for
those collections therefore stays explicitly open; the tooling now reports
exactly that (`numerator_not_exhaustive` / `issued_denominator_unavailable`)
instead of a number.

Tooling changes in `ops/measure_onchain_share.py` (capture/replay of the
existing bundle format unchanged):

- `decode_collection_data`: reduces a `get_collection_data` response to slot 0
  only (content/owner slots discarded); `-1` sentinel → `count=null`.
- `capture_collection_data`: one bounded, credential-free, block-bound read.
- `raw_to_friendly`: raw → bounceable friendly conversion (known vector verified).
- `share_report`: fail-closed combination of numerator + explicit issued
  denominator (non-exhaustive counts, missing denominators, and
  `counted > issued` all yield `unavailable`, never a fabricated share).
- CLI: `--toncenter-collection-data --seqno`, and `--share --issued
  --issued-observed-at` usable with `--replay` or the Toncenter mode.

## Slug mapping tests (`libs/toncenter/gift_name_test.go`)

`gift_name.go` needed no change — the expanded tests reveal no decode bug — so
only the test file changed. New coverage:

- `TestGiftTokenNameMappingLiveSample`: the one ADR 0028 live pair, including
  JSON assertions that `exact_case_from_chain` is always `false`.
- `TestGiftTokenNameMappingSyntheticShapes`: constructed (labelled synthetic,
  **not** evidence) positives — digits in prefix, single-letter prefix,
  int32-max number, lowercase observed slug.
- `TestGiftTokenNameMappingNegatives`: wrong number (±1, extra digit), wrong
  or truncated prefix, uppercase chain name, leading zeros, zero number,
  missing/double/trailing separators, surrounding whitespace, invalid and
  overflowing observed slugs, overflowing chain numbers, the `-1`
  `next_item_index` sentinel as a token name, digit-leading prefix, empty
  inputs, underscore prefix.
- `TestParseGiftTokenName`: direct extraction plus the same fail-closed set.

## Official catalog re-verification (offline, 2026-12-12)

All three existing offline verifiers pass at pinned revision
`7dc57067d85c95dc25c09ccaaf108eaba62f6303` (ton-blockchain/abis),
`deployment_verified=false` in every result:

- `ops/verify_ton_abi.py` (telemint): verified, 4 files, 2 contracts, 3 code hashes.
- `ops/verify_getgems_catalog.py`: verified, 5 files, 12 contracts, 12 code hashes.
- `ops/verify_fragment_catalog.py`: verified, 2 files, 4 contracts, 4 code hashes.

Telegram P2P check: the pinned `info.toml` contract sets are telemint
(`TelegramGiftNftItem`, `TelemintNftItem`), getgems (sale/auction/marketplace/
offer/raffle/swap — marketplace contracts), and fragment
(usernames/numbers/proxies) — no Telegram P2P sale/offer contract. A live
listing of `data/` at the pinned revision (github.com tree page, 2026-12-12;
the GitHub API was rate-limited from this egress, HTTP 403) shows the same
families (`getgems`, `fragment`, `telemint`, …) with no `telegram*`/`p2p*`/
`offers*` directory. **Blocker stands:** an authoritative Telegram source or
cryptographic proof from an observed P2P deployment is required; none is
invented here.

## Verification commands and exact results

```
go test ./libs/toncenter/ -run "GiftTokenName|ParseGiftTokenName" -v -count=1
  --- PASS: TestGiftTokenNameMappingLiveSample / …SyntheticShapes / …Negatives / TestParseGiftTokenName
go test ./libs/toncenter/ -count=1   → ok  github.com/lochin-app/lochin/libs/toncenter
go vet ./libs/toncenter/             → clean
python ops/verify_ton_abi.py / verify_getgems_catalog.py / verify_fragment_catalog.py
                                     → all {"status":"verified", "revision":"7dc57067…6303", "deployment_verified":false}
PYTHONPATH=ops python tests/contract/test_onchain_share.py        → Ran 2 tests OK
PYTHONPATH=ops python tests/contract/test_ton_getgems_catalog.py  → Ran 6 tests OK (incl. recorded auction replay)
python ops/measure_onchain_share.py --replay …chillflame.json --share --issued 450477 \
    --issued-observed-at 2026-12-03T12:27:09Z
  → share {status: measured, items_counted: 58188, issued: 450477, share_percent: 12.917,
           denominator_age_days: 8.2693}
python ops/measure_onchain_share.py --toncenter-collection-data EQBlBJ4n…r7 --seqno 111273389 \
    --share --issued 450477 …
  → count: null, share {status: unavailable, reason: numerator_not_exhaustive}
```

(Plain `pytest` is unusable in this environment — a broken plugin import —
so the contract suites were run with `unittest`, `PYTHONPATH=ops`.)

## External blockers (not completable from recorded/public bounded evidence)

1. **Telegram P2P ABI source** — authoritative sale/offer contract ABIs and
   code hashes from Telegram, or proof anchored to observed deployments.
   Absent from the pinned official catalog.
2. **Other-collection denominators** — exact `availability_issued` per gift
   collection plus its TON collection address (Telegram unique-gift
   observations under the ADR 0025 single-account budget), and exhaustive
   enumeration budget for Phase 2 backfill. Until then every non-Chill-Flame
   share stays open.
3. **Multi-collection slug samples** — independent (Telegram slug × chain
   token name) pairs from at least one more gift collection.
4. **Deployment proof** — chain-state/code proof beyond provider agreement
   at a block; `deployment_verified` stays `false` until such proof exists.
5. **Sustained provider budgets** — representative latency/rate-tier
   certification and a primary-provider decision; today's 429s show anonymous
   Toncenter limits bind quickly but certify nothing.
