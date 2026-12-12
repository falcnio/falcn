# Phase 0 exit assessment — 2026-12-11

Plan §20.1 Phase 0 exit: "Measured numbers replace estimates in §6.10, §9.6,
§10.7, §15.2; go/no-go on Typesense versus custom index; venue integration
routes listed." Verdict per gate item, evidence-linked. Phase 0 is **not**
declared fully exited: operational/legal items below remain owner/counsel
work and long-running measurements, recorded honestly rather than claimed.

| Exit item | Status | Evidence |
|---|---|---|
| §6.10 Telegram budget replaced by measurement | **Done (planning scope)** | Single-account baseline accepted (ADR 0025); 10-min campaign 538 reads, 0.886528 rps achieved vs 1 rps cap; Spike A closed for planning. Production capacity explicitly unmeasured. |
| §9.6 filter engine go/no-go | **Done (bounded scale)** | 1M Typesense breaches gate direction (Q2 p99 276 ms, floors p99 148 ms, concurrency collapse); rebuilt bitmap prototype on the test server: 12M build 18.4 s / 1,139 MB heap, facet p99 86.4 ms, floors p50 3.1 ms; 50M (slug index skipped) facet p99 254.3 ms on the 2-CPU box — above the NFR-01 tail at 50M for this plain-bitset prototype, within it at today's 12M scale. ADR 0030 unchanged: Typesense stopgap only, Hot Index required. **Superseding update 2026-12-12 (second session): Typesense 12M import now completed on this box** with chunked imports + raised fd limits + 6 GiB cap: 12,000,000 documents in 1,594 s, 0 failures; sequential queries breach NFR-01 decisively (facet p95 571.8 ms, floors p95 1977.1 ms, cross-attribute p95 2197.9 ms vs 60 ms target; owner lookup fine at p95 5.8 ms; Q4 token hits 4 vs true prefix 489,543); the 20-worker concurrency probe OOM-killed the bench container (0/1000 completions) — recorded as-is ([evidence](2026-12-12-typesense-12m.md), raw report `2026-12-12-typesense-12m.json`). ClickHouse 12M reference also completed (12M docs verified; p50s 738–1839 ms incl. docker-exec overhead; [evidence](2026-12-12-clickhouse-12m.md)). Remaining: 500–5,000 rps load certification on sized hardware with a separate load generator ([local](2026-12-11-spike-d-local-completion.md), [external](2026-12-11-spike-d-external-completion.md)). |
| §10.7 media cost replaced | **Done (bounded)** | Upstream composed renders inventoried; rlottie 4.24 ms/frame at 256 px + encode costs measured (ADR 0035). Completion pass (2026-12-12): full-180-frame synthetic encode costs at 128/256/512 measured locally (`ops/media_bench/`, no artwork retained), hotlink URLs verified offline against recorded facts, and the hotlink MediaSource API shipped (`GET /v1/items/{slug}/media`, `POST /v1/media:resolve`) — **pending main-agent integration verification** (Lane 3 finishing in parallel). Licensing/mirror mode remain Spike E/Phase 3. |
| §15.2 venue routes listed | **Done** | §6.4 routes unchanged: Telegram MTProto + TON chain primary, Getgems public/on-chain, Fragment on-chain, MRKT/Portals/Tonnel partner ingest only (no unofficial token clients). No partner agreements signed yet (Spike E). |
| TON Spike B measurements | **Partial** | Code hashes pinned (telemint/Getgems/Fragment), live code matches + fixprice getter sold outcome recorded, slug mapping confirmed (case caveat), provider bounded comparisons + sustained heads (60 rounds/120 requests, zero errors) done; Getgems auction getters V3R3/V4R1 decoded ([ADR 0040](../decisions/0040-getgems-auction-getter.md)); on-chain share measured for Chill Flame: 58,188/450,477 = 12.92% ([evidence](2026-12-11-onchain-share.md)). Remaining: multi-collection slug samples/on-chain generalization, storage-layout decoding beyond V4R1 sale getter, Telegram P2P authoritative ABI source (none in official catalog), deployment proof. Lane 2 completion pass integration-verified 2026-12-12: multi-collection extension attempted live — `get_collection_data` returns -1 for every pinned collection, so no additional share is claimed ([completion](2026-12-12-spike-b-completion.md)). |
| Spike E compliance foundation | **Partial** | Durable custody broker implemented ([ADR 0038](../decisions/0038-durable-custody-broker.md)); privacy policy/ToS/impact-assessment drafts exist in [`docs/legal/`](../legal/) (counsel review pending, placeholders inventoried in [legal checklist](../legal-checklist.md)); brand collisions found, clearance NOT obtained. Remaining: counsel sign-off and adoption of drafts, trademark clearance search, media-rights confirmation, KMS-backed custody + restore drill. Lane 1 broker fail-closed/session-hardening finish integration-verified 2026-12-12 ([ADR 0038](../decisions/0038-durable-custody-broker.md) addendum). |
| Spike F competitive | **Done** | Actual Gift Asset spec teardown (ADR 0036). |

## What Phase 0 completion requires next (owner/operator actions)

1. Counsel review: Telegram terms, privacy policy/ToS, financial-promotion
   review, trademark clearance (name collisions are real — see
   `docs/legal-checklist.md`).
2. Partner outreach for venue agreements (MRKT/Portals first by volume).
3. Long-running measurements on production-class hardware: sustained
   Telegram/provider budgets, 12M Typesense-vs-Hot-Index load certification
   (the 2-CPU test box cannot carry it), on-chain enumeration during the
   Phase 2 backfill.
4. P2P contract source: authoritative ABIs/code hashes from Telegram or
   observed deployments with proof — none exists in the official catalog.

Until (1)–(3) land, Phase 0 exit criteria are assessed as **partially met**:
every measurable-by-code gate has evidence; the rest is explicitly listed
above instead of being papered over.

## Addendum 2026-12-12 (Lane 5 closeout — Spike E + exit documentation)

Verdict, stated plainly: **Phase 0 is engineering-complete, exit pending
owner/counsel + sized-hardware certification.** It is **not** declared
fully exited. Every §20.1 measurable-by-code item has evidence (Spike A
✅ planning closure, Spike D bounded/go-no-go ADR 0030, Spike C ✅ bounded
with hotlink API finished by Lane 3, §15.2/§6.4 ✅
route list, Spike F ✅); the items below are external and remain open.
Integration-verified by the main agent on 2026-12-12 after all lanes
returned: `go vet ./...` and `go test -count=1 ./...` pass for every
package (incl. new media/filterbench/session tests), and the pinned-venv
Python contract suite runs 227 tests OK (1 skipped). Spike D gained a
filterbench reader-race fix + sized-hardware certification runbook
([completion](2026-12-12-spike-d-completion.md)); the 12M/load
certification itself remains item 8 below.

Remaining owner/operator actions (exact list for main-agent integration):

1. **Counsel — Telegram terms:** review current Telegram API Terms + ToS
   incl. content-licensing/AI-scraping terms; confirm mitigations in
   [`docs/legal-checklist.md`](../legal-checklist.md) item 1.
2. **Owner + counsel — legal drafts:** adopt privacy policy/ToS/impact
   assessment in `docs/legal/`; fill every placeholder in the
   legal-checklist TBD inventory (entity, jurisdiction, contacts,
   effective dates, lawful bases, retention, processors, DSR process,
   incident process, liability/governing law, fee/credit terms).
3. **Owner + counsel — trademark:** run the clearance-SEARCH steps in
   the legal checklist (UZIPO, WIPO, launch-jurisdiction registers,
   registrar/handle checks, `threadllochen.com` lead) and record a
   proceed/rebrand decision. Collisions on record: `lochin.uz` store,
   Lochin drone brand, `lochin.com` taken — clearance **not** obtained.
4. **Owner + counsel — media rights:** confirm hotlink position now and
   mirroring terms later (§10.9/ADR 0035); name takedown mailbox owner
   and response time.
5. **Owner + counsel — financial promotion:** review
   disclaimer/promotion wording before any marketing exists.
6. **Counsel — open-source audit:** confirm the license inventory in
   legal-checklist item 6; re-audit on any new dependency.
7. **Owner — partner outreach:** MRKT → Portals → Tonnel/others, with
   per-venue agreement items (data agreement/permitted uses, schema
   mapping, idempotency keys, sandbox events, reconciliation, SLA/
   contact, privacy rules for owner fields). No agreements exist yet.
8. **Operator — sized-hardware certification:** ~~12M Typesense
   certification~~ **done 2026-12-12 on the 2-CPU box** (import +
   sequential queries complete; gate breached by 10–37×; concurrency
   probe OOM-killed the bench container — see §9.6 row update above).
   Still open: 500/2,000/5,000 rps load certification on sized
   hardware with a separate load generator; sustained Telegram budget
   beyond the accepted single-account planning baseline.
9. **Owner — P2P authoritative source:** obtain Telegram P2P contract
   ABIs/code hashes from Telegram or observed deployments with proof
   (none exists in the official catalog); deployment proof likewise.
10. **Operator — custody hardening:** KMS-backed master-key custody and
    a backup/restore drill proving crypto-shredding tombstones.
11. **Main agent — integration verification:** DONE 2026-12-12. Lanes
    1–4 outputs verified against this assessment (full Go suite + 227
    Python contract tests green; see addendum above) and the
    "pending integration verification" flags lifted. Remaining items
    1–10 are owner/counsel/operator work, not engineering evidence.

## Addendum 2026-12-12 (second session — server completions)

Independent parallel session work merged into this tree without
reverting the Lane 1–5 outputs above. New evidence added:

- **Typesense 12M completed** (see §9.6 row): import 1,594 s / 12M docs
  exact / 0 failures; sequential NFR-01 breaches quantified; concurrency
  probe OOM-kill recorded. Three attempts documented (fd wedge, 5 GiB
  OOM at 88%, 6 GiB completion) in
  [2026-12-12-typesense-12m.md](2026-12-12-typesense-12m.md).
- **ClickHouse 12M reference completed**: 12M docs verified, all
  queries 50 reps 0 errors (p50 738–1839 ms incl. docker-exec overhead)
  ([2026-12-12-clickhouse-12m.md](2026-12-12-clickhouse-12m.md)).
- **Fixprice V4R1 storage-cell decoding** live-verified field-for-field
  against getter facts (Tolk inline optional addresses + HashmapE dict
  bit resolved empirically from a real account-data cell; raw BOC not
  retained).
- **Completeness planner + resale sweep** decision cores
  ([ADR 0039](../decisions/0039-completeness-planner-resale-sweep.md))
  and **typed session custody** end-to-end (broker scope
  `telegram-session`, sidecar endpoints, Python envelope-only store,
  live smoke test) landed with tests.

Verdict unchanged in structure: every §20.1 item now has full-scale
evidence except the genuinely external gates (counsel/trademark/
partner/P2P-source/load-certification), which remain owner/operator
work — items 1–10 above stand, with item 8 narrowed as noted. Phase 0
is not papered over: where a measurement could not be honestly
completed on available hardware (load certification), it says so.
