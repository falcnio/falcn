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
