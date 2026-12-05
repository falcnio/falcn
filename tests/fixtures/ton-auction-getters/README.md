# Synthetic numeric auction getter projections

All six JSON samples are synthetic and contain no bidder, owner, account storage
or raw message body. Code references come from the revision-pinned official
catalog; amounts/results are invented. No account/height/deployment proof is implied.

`telemint`, `gift_v1` and `gift_v2_pending` cover the three reference hashes;
the latter retains a raw uint32-maximum deadline sentinel. `zero` preserves
observed zero and TVM success exit 1. `no_auction` and `failed` keep numeric fields
null. Their outcomes always remain unavailable. The pending filename describes
the sentinel test case, not a canonical pending event.

Raw poison bidder-slot payloads are created only inside unit tests and never
retained in these fixtures. See [the runbook](../../../ops/runbooks/ton-abi-getters.md).
