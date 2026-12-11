# Phase 0 exit assessment — 2026-12-11

Plan §20.1 Phase 0 exit: "Measured numbers replace estimates in §6.10, §9.6,
§10.7, §15.2; go/no-go on Typesense versus custom index; venue integration
routes listed." Verdict per gate item, evidence-linked. Phase 0 is **not**
declared fully exited: operational/legal items below remain owner/counsel
work and long-running measurements, recorded honestly rather than claimed.

| Exit item | Status | Evidence |
|---|---|---|
| §6.10 Telegram budget replaced by measurement | **Done (planning scope)** | Single-account baseline accepted (ADR 0025); 10-min campaign 538 reads, 0.886528 rps achieved vs 1 rps cap; Spike A closed for planning. Production capacity explicitly unmeasured. |
| §9.6 filter engine go/no-go | **Done (bounded scale)** | 1M Typesense breaches gate direction (Q2 p99 276 ms, floors p99 148 ms, concurrency collapse); bitmap prototype 12M: facet p99 49 ms, floors p50 3 ms. ADR 0030: Typesense stopgap only, Hot Index required. 12M Typesense import stalled on the 2-CPU/1.5 GiB test box (see spike-d-benchmark addendum); 12M/50M + load certification remain open. |
| §10.7 media cost replaced | **Done (bounded)** | Upstream composed renders inventoried; rlottie 4.24 ms/frame at 256 px + encode costs measured (ADR 0035). |
| §15.2 venue routes listed | **Done** | §6.4 routes unchanged: Telegram MTProto + TON chain primary, Getgems public/on-chain, Fragment on-chain, MRKT/Portals/Tonnel partner ingest only (no unofficial token clients). No partner agreements signed yet (Spike E). |
| TON Spike B measurements | **Partial** | Code hashes pinned (telemint/Getgems/Fragment), live code matches + fixprice getter sold outcome recorded, slug mapping confirmed (case caveat), provider bounded comparisons done. Remaining: storage-layout decoding beyond V4R1 sale getter, Telegram P2P (no official catalog source), on-chain share (no provider count; method recorded), sustained budgets, deployment proof. |
| Spike E compliance foundation | **Partial** | Durable custody broker implemented (ADR 0038); legal checklist written with brand collisions found. Remaining: counsel sign-off, privacy policy/ToS, trademark clearance, media rights confirmation. |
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
