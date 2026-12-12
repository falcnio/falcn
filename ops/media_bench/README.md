# Media benchmark scripts (Spike C completion)

Two offline, synthetic-only helpers that close the locally closable
measurement gaps left by the Ubuntu-server probe recorded in
`docs/verification/2026-12-11-spike-c-media.md`. Neither script accesses
the network, downloads artwork, or writes image files. Telegram artwork
is hotlink-only until licensing clears (ADR 0035, plan §10.9); nothing
here mirrors or transforms it.

## `bench_synthetic_media.py`

Run:

```powershell
python ops/media_bench/bench_synthetic_media.py
```

Requires only Python 3.12+ standard library and Pillow. No ffmpeg,
cairosvg, python-lottie or rlottie is used (none is required; on the
Windows workstation used for the recorded run all three were absent).

Method:

- For each size in 128 / 256 / 512 px, a synthetic base image is built
  once following the plan §10.2 composition order: a radial-gradient
  "backdrop", a tiled diamond/dot "pattern" motif, then (per frame) a
  centred rotating-square/orbiting-dot shape as a stand-in "model" layer.
  The colours and shapes are invented for this benchmark and are
  **not** Telegram artwork.
- A full 180-frame sequence (≈3 s at 60 fps; Pillow duration is set to
  17 ms/frame) is rasterised per size — full sequences, not sampled
  frames, unlike the 30-frame server probe.
- Timings use `time.perf_counter`. Frame generation is repeated 3×
  (median/range reported, plus median ms per frame); the one-time base
  (backdrop+pattern) construction is timed separately, once, and is
  excluded from the per-frame figure. Poster WebP encodes (frame 0,
  quality 80, method 4) are repeated 5×; animated WebP encodes
  (`save_all`, quality 80, method 4, loop 0) are repeated 3×. Sizes are
  deterministic for identical input/settings, so size median normally
  equals min/max; they are reported anyway.
- Machine specs (platform, CPU model/count, Python and Pillow versions,
  libwebp version when available) are printed at the start and embedded
  in the trailing `JSON_RESULT` line for copy-paste into evidence docs.
- Frames live only in memory. The script encodes to `io.BytesIO`, keeps a
  `tempfile.TemporaryDirectory` that it always cleans up, deletes all
  frames and collects garbage in a `finally` block, and asserts that no
  new `*.webp`/`*.png`/`*.jpg`/`*.jpeg`/`*.gif` files appeared in the
  working or script directory. It leaves no image files behind.

### Relation to the server rlottie probe — read this before citing numbers

The server probe (`docs/verification/2026-12-11-spike-c-media.md`,
ADR 0035) rendered a real upstream composed Lottie with native
**rlottie** (4.24 ms/frame at 256 px, 30 sampled frames) and then encoded
with Pillow/ffmpeg. This script does **not** do that: its frames are
pre-rasterised by Pillow drawing calls, so there is no Lottie parse stage
and no vector rasterisation stage here.

- Comparable: Pillow encode stage only (poster WebP, animated WebP) for
  synthetic raster inputs of the same dimensions/frame counts. Even
  there, synthetic flat-shaded frames compress differently from real
  artwork, so encoded sizes are indicative, not predictions.
- **Not comparable / not measured here: rlottie render time.** Do not
  cite this script for rlottie numbers; the server-probe figures remain
  the only rlottie measurements.
- Not measured here: WebM/VP9 encoding (no ffmpeg on this workstation).
  The server probe's WebM figure (2.125 s for 30 frames at 256 px)
  stands until a local ffmpeg exists.

## `verify_hotlink_urls.py`

Run:

```powershell
python ops/media_bench/verify_hotlink_urls.py
```

Pure standard library, zero network imports (the script self-checks that
it contains no socket/urllib/http.client/requests/urlopen usage). It
verifies, offline, that the gateway's hotlink construction in
`services/api-gateway/items.go` (`hotlinkMedia`) matches ADR 0035 and the
recorded `ChillFlame-337` evidence:

- slug lowercased (`strings.ToLower`), base
  `https://nft.fragment.com/gift/`, poster suffix `.webp`, Lottie suffix
  `.lottie.json`, status `"hotlink"`;
- the recorded evidence rows for `chillflame-337.webp` (70,778 bytes,
  SHA-256 prefix `47011fbb4f09cd21`) and `chillflame-337.lottie.json`
  (317,416 bytes, prefix `79398d334d7dde5b`) — sizes/hashes are read from
  the evidence document, the files themselves are never fetched;
- Python reconstruction of both URLs for `ChillFlame-337` and its
  uppercase form equals the expected lowercase URLs.

Exit code 0 means every check passed; any mismatch exits nonzero.
