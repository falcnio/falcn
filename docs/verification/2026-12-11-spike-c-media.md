# Spike C media evidence — 2026-12-11

One sampled public gift (`ChillFlame-337`, already in recorded fixtures),
single-page sampled verification per plan §16. Artwork binaries were used
only in `/tmp` during the spike and deleted on both machines; only hashes,
sizes and timings are retained here. No bulk crawl was performed.

## Upstream files (Fragment, lowercase slug URLs)

`GET https://nft.fragment.com/gift/ChillFlame-337` returns NFT metadata JSON:
name `Chill Flame #337`, attributes Model=`Bubble Prism`,
Backdrop=`Silver Blue`, Symbol=`Coat of Arms`, plus:

| File | Bytes | SHA-256 (first 16) | Contents |
|---|---:|---|---|
| `chillflame-337.webp` | 70,778 | `47011fbb4f09cd21` | Static poster, 1500×1500 RGBA WebP, 1 frame |
| `chillflame-337.lottie.json` | 317,416 | `79398d334d7dde5b` | Composed Lottie: 512×512, 60 fps, 180 frames (3 s), layers Gift + Pattern + Color Icon + Background (gradient) |

Guessed component URLs (`.model.tgs`, `.pattern.tgs`, `.poster.webp`) return
404 — per-slug composed renders are the public surface, components remain
Telegram documents. The upstream Lottie is already composed (backdrop
gradient + tiled pattern + model), matching our rendered frame 0 visually
against the upstream poster.

## Rendering measurement (dedicated Ubuntu server, 2 CPU)

Native renderer via `librlottie` (small C++ probe, Surface API) +
ffmpeg/Pillow encodes at 256 px, 30 sampled frames (every 6th):

| Stage | Time |
|---|---:|
| Lottie load/parse | 5 ms |
| rlottie render | 4.24 ms/frame (30 frames in 0.127 s incl. writes) |
| Animated WebP encode (Pillow, 30 f) | 0.139 s → 206,526 B |
| WebM VP9 encode (ffmpeg, 30 f) | 2.125 s → 56,247 B |
| Poster WebP 256 (Pillow) | 7,740 B |

Extrapolated full 180-frame render: ~0.8 s CPU per item at 256 px before
encode; WebM VP9 encoding dominates and needs preset tuning in production.
The probe's quick BGRA/premultiplied conversion shifted colors slightly;
production encoders must unpremultiply correctly (composition/layers were
visually identical).

Renderer rejection evidence: pure-Python `lottie` + cairosvg crashes on this
file's gradient stops (IndexError in gradient processing) and needs native
cairo; it is not viable for upstream composed files. No `thorvg` pip
distribution or apt binary renderer was available; `librlottie-dev` was.

## Licensing position (Spike E overlap)

Unchanged: artwork belongs to Telegram/issuers (§10.9). Hotlink mode (return
upstream composed URLs) until rights are confirmed; mirroring/transforming
only after the §16.5 legal checklist. No artwork is committed to this repo.

## Completion addendum — 2026-12-11 (local synthetic completion)

Added by the local completion pass on the Windows workstation (Python
3.12.10, Pillow 12.2.0 / libwebp 1.6.0, 12 CPUs reported; no ffmpeg, no
cairosvg/python-lottie, no rlottie installed). Artwork handling is
unchanged: nothing was downloaded, retained or committed; all new frames
are synthetic and deleted in-process. Evidence above this addendum is
unchanged history.

### Local synthetic measurements (new, `ops/media_bench/bench_synthetic_media.py`)

Synthetic 180-frame sequences (full, not sampled) mimicking the §10.2
composition order — radial-gradient backdrop, tiled pattern motif,
centred shape layer — rasterised by Pillow. These are pre-rasterised
frames, **not** rlottie renders, so only the Pillow encode stage is
comparable to the server probe above; the rlottie render stage is not
measured here and no rlottie number is claimed from this script.
WebM/VP9 was not measured locally (no ffmpeg binary); the server-probe
WebM figure above stands. Encode settings: WebP quality 80, method 4,
duration 17 ms/frame (≈60 fps nominal), loop 0. Frame generation excludes
the one-time backdrop+pattern base construction (single measurement:
0.0059 s @128 px, 0.0060 s @256 px, 0.0101 s @512 px).

| Size | Frame generation, 180 f (median; range; reps) | Poster WebP 1 f | Animated WebP 180 f |
|---|---|---|---|
| 128 px | 0.0086 s (0.0085–0.0086; ×3) = 0.0476 ms/f | 0.0021 s (0.0021–0.0640; ×5) → 1,100 B | 0.3218 s (0.3218–0.3245; ×3) → 139,092 B |
| 256 px | 0.0248 s (0.0242–0.0329; ×3) = 0.1379 ms/f | 0.0078 s (0.0078–0.0081; ×5) → 3,342 B | 1.1294 s (0.9650–1.4322; ×3) → 349,894 B |
| 512 px | 0.1039 s (0.1013–0.1084; ×3) = 0.5773 ms/f | 0.0439 s (0.0371–0.0532; ×5) → 7,720 B | 5.2006 s (5.1855–5.2771; ×3) → 786,986 B |

Sizes were identical across reps at each setting (median = min = max).
The 128 px poster range includes one first-encode warm-up outlier
(0.0640 s); the median is unaffected. Synthetic flat-shaded frames
compress differently from real artwork (compare the server probe's real
256 px poster at 7,740 B), and synthetic frame generation
(0.1379 ms/frame at 256 px of raster copy/draw) must not be compared
with rlottie's 4.24 ms/frame vector render on the server. What this
proves locally is the encode-stage cost at full 180-frame length on
this machine class, which the 30-frame server sample could only
extrapolate.

Hotlink rule check: `ops/media_bench/verify_hotlink_urls.py` (pure
stdlib, no network imports) verifies offline that `hotlinkMedia` in
`services/api-gateway/items.go` lowercases the slug and builds
`https://nft.fragment.com/gift/<lower>.webp` /
`https://nft.fragment.com/gift/<lower>.lottie.json`, and that both match
the recorded `ChillFlame-337` filenames, byte sizes (70,778 / 317,416)
and SHA-256 prefixes in the table above. Run 2026-12-11: all checks
PASS, exit 0. The verifier is offline by design; it detects
gateway/evidence drift, not upstream CDN changes (recheck of upstream
requires sampled verification under §16, not bulk fetching).

### Completion checklist against plan §20.2 Spike C

| Spike C item | Verdict | Evidence |
|---|---|---|
| Establish what the upstream files contain | Done | Table above: per-slug files are already composed (1500×1500 poster; 512×512/60 fps/180 f Lottie with Background+Pattern+Gift layers); guessed component URLs return 404, components remain Telegram documents. URL rules re-verified offline by `verify_hotlink_urls.py`. |
| Render one gift end to end (backdrop, pattern, model → animated WebP and WebM) | Done (server probe) | rlottie render + Pillow animated WebP + ffmpeg WebM on the sampled gift; frame 0 visually matched the upstream poster. Local synthetic full-180 encodes above complement the sampled-frame server numbers; they are not a second artwork render. |
| Choose the renderer | Done | ADR 0035: native rlottie workers; pure-Python lottie+cairosvg rejected (gradient crash, native-cairo dependency); no thorvg distribution available in the test environment. |
| Measure per-item cost | Done, with stated limits | Server (real artwork, 2 CPUs): ~0.8 s CPU/item extrapolated full-180 render at 256 px before encode; WebM VP9 dominates and needs preset tuning. Local (synthetic, this workstation): full-180 animated WebP encode medians 0.32 s @128 / 1.13 s @256 / 5.20 s @512; poster encodes ≤0.044 s median at all sizes. Per-item production costing must use the server render figure plus locally-measured encode stage, not either alone. |

### Production pipeline requirement: BGRA unpremultiply

The probe's quick BGRA/premultiplied conversion shifted colours slightly
(see above). The production renderer→encoder handoff must therefore:

1. Treat the rlottie Surface buffer as **premultiplied BGRA8** (byte
   order B,G,R,A; colour channels already multiplied by alpha).
2. Swap to RGBA byte order, then unpremultiply each colour channel:
   `C = min(255, round(C_premul * 255 / A))` when `A > 0`; when
   `A = 0`, emit `(0, 0, 0, 0)`. Alpha passes through unchanged.
3. Hand only unpremultiplied RGBA (with correct row stride) to libwebp /
   ffmpeg. Feeding premultiplied data darkens translucent edges and
   shifts hue — the exact artefact seen in the probe.
4. Gate on a unit test over synthetic pixels with A ∈ {0, 1, 127, 128,
   254, 255} (exact at A=255, within ±1 per channel after round-trip for
   A>0) plus the §10.12 visual check of frame 0 against the upstream
   poster on the golden set before publish.

### Is the single-gift sample sufficient for the spike exit?

Yes for the spike as written — §20.2 requires "render one gift end to
end", and that one gift proves the composed-upstream surface, renderer
viability on a real gradient-bearing file, and encode feasibility. No
for production capacity planning: n=1 gives no variance across the
collections' models/patterns (file sizes, alpha coverage, gradient
complexity), no worst-case render time, and no encoder-preset tuning
basis. Production must re-measure on the §10.12 200-item golden set with
size budgets and SSIM ≥ 0.98 gates; that is Phase 3 work, not a Spike C
blocker.

### What a Phase 3 MediaSource implementation still needs (ADR 0035 deferred list)

- MediaSource API fields/endpoints (§10.11): the gateway today returns
  only static hotlink poster/Lottie URLs with status `hotlink` and
  credit; manifest/version fields, `GET /v1/items/{slug}/media` and
  `POST /v1/media:resolve` remain to be built.
- Component fetching via MTProto (§10.6 step 3): model/pattern TGS
  documents fetched and hash-verified into content-addressed component
  storage — after rights clear (below).
- Content-hash asset versioning (§10.5–10.6): idempotent
  `asset_key = hash(source hashes + recipe + renderer version + size +
  format)`, `media_assets`/`item_media` writes, `media.version` bumps,
  immutable URLs with mutable aliases.
- Render scheduling (§10.7): P0–P3 priority queues, eager/lazy policy,
  autoscaling, production encode presets (WebM VP9 tuning first).
- Refresh fan-out (§10.8): attribute-hash polling, per-component
  `(doc_id, size, sha256)` change detection, rotating hash audits,
  conditional CDN revalidation, stale marking and priority re-render,
  `media.updated` events.
- The BGRA-unpremultiply stage and §10.12 quality gates above.

### What remains outside code control

- **Media licensing / counsel sign-off (Spike E, §16.5 checklist):**
  artwork belongs to Telegram and issuers (§10.9). Until rights are
  confirmed, delivery stays hotlink-only — no mirroring, transforming or
  retaining of artwork binaries, as in this spike. The mirror-mode
  decision per environment/partner tier is a policy/legal decision, not
  an engineering one.
- **Component fetching via MTProto** is Phase 3 work gated on those
  rights; it was not exercised here and no component document was
  fetched.
- Upstream URL/CDN stability is outside our control; the offline
  verifier above pins the recorded contract but cannot detect upstream
  changes without a fresh §16 sampled verification.
