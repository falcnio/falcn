# Pinned Getgems catalog reference (Spike B)

Offline pin of official Getgems fixprice-sale and auction code hashes.
No RPC, deployment claim or event publication. See
[ADR 0027](../../docs/decisions/0027-ton-getgems-catalog-pin.md).

```powershell
.\.venv\Scripts\python.exe ops\verify_getgems_catalog.py
go test ./libs/toncenter/
```

Both are offline. The verifier cross-checks every pinned hash and types
path in `api/upstream/ton-getgems/pin.json` against the pinned
`info.toml` from `ton-blockchain/abis` revision
`7dc57067d85c95dc25c09ccaaf108eaba62f6303`. The Go catalog
(`GetgemsReferenceForCodeHash`) verifies the compiled pin digest and file
digests, then answers hash → contract/family lookups locally. Unknown
hashes return nil; nothing is guessed from provider fields.

Scope limits:

- Catalog-reference-only. `deployment_verified` is false; a match does not
  prove code at any account/height and authorizes no event decoding.
- Storage/message layouts from the pinned upstream types files are not yet
  decoded; the indexed sale/auction projections remain provider facts with
  unverified currency units and lifecycle outcomes.
- No Telegram P2P sale/offer contracts exist in the official catalog at
  this revision, and none were invented.

Live note (2026-12-11, resolved by
[ADR 0028](../../docs/decisions/0028-account-code-wire-fix-fragment-pin.md)):
the first attempts used mistranscribed raw addresses and were rejected
locally; with correct addresses the v2 account endpoint also requires the
user-friendly address form in the request body (raw form returns 422). The
client now converts wire-only. Captures on the catalog known addresses for
FixpriceSaleV3R3 (block 111158811) and AuctionV3R3 (block 111158824) then
succeeded with provider code hashes equal to the pinned hashes; bundles are
in `tests/recorded/ton-getgems-code/` and replay offline. Deployment proof
remains false.

To update the pin: resolve an explicit official revision, copy exact blob
bytes of `data/getgems/info.toml` and `LICENSE`, review contract
names/families/types paths, regenerate `pin.json`, update the compiled
digest in `getgems_catalog.go` and the expected-contract map together, then
run this verifier plus the Go/Python test suites.
