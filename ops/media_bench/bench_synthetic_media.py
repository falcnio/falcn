#!/usr/bin/env python3
"""Synthetic media encode benchmark (Spike C completion, local).

Generates SYNTHETIC 180-frame sequences procedurally with Pillow, mimicking
the plan section 10.2 composition order (backdrop radial gradient, then a
tiled pattern motif, then a centred shape layer). These frames are NOT
Telegram artwork, are not downloaded from anywhere, and exist only in
memory for the duration of the run. No image files are written; a
``finally`` cleanup deletes the in-memory frames and asserts that no new
image files appeared in the working directory or this directory.

Methodology limit (see README.md in this directory): Pillow frames here are
pre-rasterised, so encode timings are comparable to the Ubuntu-server probe
in docs/verification/2026-12-11-spike-c-media.md, but the Lottie render
stage measured there with rlottie is NOT measured by this script. This
script must not be cited for rlottie numbers.

Requires only the standard library and Pillow. No network access.
"""

from __future__ import annotations

import gc
import io
import json
import math
import os
import platform
import statistics
import sys
import tempfile
import time
from pathlib import Path

from PIL import Image, ImageDraw
import PIL

SIZES = (128, 256, 512)
FRAME_COUNT = 180  # full sequence at a nominal 60 fps (3 s), not sampled
DURATION_MS = 17  # ~59 fps; Pillow duration is integral milliseconds
WEBP_QUALITY = 80
WEBP_METHOD = 4
POSTER_REPS = 5
ANIMATED_REPS = 3
FRAMEGEN_REPS = 3
IMAGE_SUFFIXES = ("*.webp", "*.png", "*.jpg", "*.jpeg", "*.gif")


def _lerp(a: tuple[int, int, int], b: tuple[int, int, int], t: float) -> tuple[int, int, int]:
    return tuple(round(a[i] + (b[i] - a[i]) * t) for i in range(3))  # type: ignore[return-value]


def make_backdrop(size: int) -> Image.Image:
    """Radial-gradient backdrop, computed on a small tile then upscaled."""
    tile = 64
    centre_colour = (36, 72, 140)
    edge_colour = (176, 200, 232)
    small = Image.new("RGB", (tile, tile))
    px = small.load()
    cx = cy = (tile - 1) / 2.0
    max_dist = math.hypot(cx, cy)
    for y in range(tile):
        for x in range(tile):
            t = min(1.0, math.hypot(x - cx, y - cy) / max_dist)
            px[x, y] = _lerp(centre_colour, edge_colour, t)
    return small.resize((size, size), Image.BICUBIC).convert("RGBA")


def make_pattern_tile(size: int) -> Image.Image:
    """One transparent synthetic motif tile (diamond + dot), tinted."""
    tile = max(16, size // 8)
    img = Image.new("RGBA", (tile, tile), (0, 0, 0, 0))
    draw = ImageDraw.Draw(img)
    ink = (255, 230, 120, 110)
    mid = tile // 2
    inset = max(1, tile // 6)
    draw.polygon(
        [(mid, inset), (tile - inset, mid), (mid, tile - inset), (inset, mid)],
        outline=ink,
        width=max(1, tile // 16),
    )
    r = max(1, tile // 12)
    draw.ellipse([mid - r, mid - r, mid + r, mid + r], fill=ink)
    return img


def make_base(size: int) -> Image.Image:
    """One-time backdrop + tiled pattern composite (excluded from per-frame timing)."""
    base = make_backdrop(size)
    tile = make_pattern_tile(size)
    pattern = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    for y in range(0, size, tile.height):
        for x in range(0, size, tile.width):
            pattern.paste(tile, (x, y), tile)
    return Image.alpha_composite(base, pattern)


def make_shape_layer(size: int, frame_index: int) -> Image.Image:
    """Centred synthetic shape (rotating square + orbiting dot) for one frame."""
    layer_size = max(32, size // 2)
    layer = Image.new("RGBA", (layer_size, layer_size), (0, 0, 0, 0))
    draw = ImageDraw.Draw(layer)
    centre = layer_size / 2.0
    radius = layer_size * 0.36
    angle = 2.0 * math.pi * frame_index / FRAME_COUNT
    points = []
    for k in range(4):
        a = angle + k * math.pi / 2.0 + math.pi / 4.0
        points.append((centre + radius * math.cos(a), centre + radius * math.sin(a)))
    draw.polygon(points, fill=(214, 74, 60, 190), outline=(255, 255, 255, 230),
                 width=max(1, size // 128))
    orbit_r = layer_size * 0.44
    ox = centre + orbit_r * math.cos(angle * 2.0)
    oy = centre + orbit_r * math.sin(angle * 2.0)
    r = max(2, layer_size // 16)
    draw.ellipse([ox - r, oy - r, ox + r, oy + r], fill=(30, 160, 190, 220))
    return layer


def generate_frames(size: int, base: Image.Image) -> list[Image.Image]:
    """Rasterise a full 180-frame synthetic sequence from the prebuilt base."""
    frames: list[Image.Image] = []
    for index in range(FRAME_COUNT):
        frame = base.copy()
        layer = make_shape_layer(size, index)
        offset = ((size - layer.width) // 2, (size - layer.height) // 2)
        frame.alpha_composite(layer, dest=offset)
        frames.append(frame)
    return frames


def encode_poster(frame: Image.Image) -> int:
    buf = io.BytesIO()
    frame.save(buf, format="WEBP", quality=WEBP_QUALITY, method=WEBP_METHOD)
    return len(buf.getvalue())


def encode_animated(frames: list[Image.Image]) -> int:
    buf = io.BytesIO()
    frames[0].save(
        buf,
        format="WEBP",
        save_all=True,
        append_images=frames[1:],
        duration=DURATION_MS,
        loop=0,
        quality=WEBP_QUALITY,
        method=WEBP_METHOD,
    )
    return len(buf.getvalue())


def summary(values: list[float]) -> dict[str, float]:
    return {
        "median": statistics.median(values),
        "min": min(values),
        "max": max(values),
        "reps": len(values),
    }


def image_files_snapshot() -> set[str]:
    found: set[str] = set()
    for root in (Path.cwd(), Path(__file__).resolve().parent):
        for pattern in IMAGE_SUFFIXES:
            for path in root.glob(pattern):
                found.add(str(path.resolve()))
    return found


def machine_specs() -> dict[str, object]:
    specs: dict[str, object] = {
        "platform": platform.platform(),
        "machine": platform.machine(),
        "processor": platform.processor(),
        "cpu_count": os.cpu_count(),
        "python_version": sys.version.split()[0],
        "pillow_version": PIL.__version__,
    }
    try:
        from PIL import features

        if features.check("webp"):
            specs["libwebp_version"] = features.version("webp")
    except Exception:  # pragma: no cover - informational only
        pass
    return specs


def main() -> int:
    specs = machine_specs()
    print("Spike C synthetic media benchmark (local, Pillow only, no network)")
    print(f"machine: {json.dumps(specs, sort_keys=True)}")
    print(
        f"frames_per_sequence={FRAME_COUNT} duration_ms={DURATION_MS} "
        f"webp_quality={WEBP_QUALITY} webp_method={WEBP_METHOD} "
        f"poster_reps={POSTER_REPS} animated_reps={ANIMATED_REPS} framegen_reps={FRAMEGEN_REPS}"
    )
    print("synthetic frames only: radial-gradient backdrop + tiled motif + centred shape")

    before = image_files_snapshot()
    tmpdir = tempfile.TemporaryDirectory(prefix="lochin-media-bench-")
    frames: list[Image.Image] | None = None
    results: list[dict[str, object]] = []
    try:
        for size in SIZES:
            t0 = time.perf_counter()
            base = make_base(size)
            base_s = time.perf_counter() - t0

            framegen_times: list[float] = []
            frames = None
            for rep in range(FRAMEGEN_REPS):
                if frames is not None:
                    del frames
                    frames = None
                    gc.collect()
                t0 = time.perf_counter()
                candidate = generate_frames(size, base)
                framegen_times.append(time.perf_counter() - t0)
                if rep == FRAMEGEN_REPS - 1:
                    frames = candidate
                else:
                    del candidate
                    gc.collect()
            assert frames is not None and len(frames) == FRAME_COUNT

            poster_times: list[float] = []
            poster_sizes: list[int] = []
            for _ in range(POSTER_REPS):
                t0 = time.perf_counter()
                poster_sizes.append(encode_poster(frames[0]))
                poster_times.append(time.perf_counter() - t0)

            animated_times: list[float] = []
            animated_sizes: list[int] = []
            for _ in range(ANIMATED_REPS):
                t0 = time.perf_counter()
                animated_sizes.append(encode_animated(frames))
                animated_times.append(time.perf_counter() - t0)

            framegen = summary(framegen_times)
            poster_t = summary(poster_times)
            animated_t = summary(animated_times)
            row: dict[str, object] = {
                "size_px": size,
                "base_construction_s_single_measurement": round(base_s, 6),
                "frame_generation_total_s": {k: (round(v, 6) if isinstance(v, float) else v) for k, v in framegen.items()},
                "frame_generation_ms_per_frame_median": round(framegen["median"] / FRAME_COUNT * 1000.0, 4),
                "poster_webp_time_s": {k: (round(v, 6) if isinstance(v, float) else v) for k, v in poster_t.items()},
                "poster_webp_bytes": {
                    "median": statistics.median(poster_sizes),
                    "min": min(poster_sizes),
                    "max": max(poster_sizes),
                },
                "animated_webp_time_s": {k: (round(v, 6) if isinstance(v, float) else v) for k, v in animated_t.items()},
                "animated_webp_bytes": {
                    "median": statistics.median(animated_sizes),
                    "min": min(animated_sizes),
                    "max": max(animated_sizes),
                },
            }
            results.append(row)
            print(
                f"size={size}px framegen_median={framegen['median']:.4f}s "
                f"({row['frame_generation_ms_per_frame_median']} ms/frame, "
                f"range {framegen['min']:.4f}..{framegen['max']:.4f}s) "
                f"poster_median={poster_t['median']:.4f}s "
                f"(range {poster_t['min']:.4f}..{poster_t['max']:.4f}s, "
                f"{row['poster_webp_bytes']['median']} B) "
                f"animated_median={animated_t['median']:.4f}s "
                f"(range {animated_t['min']:.4f}..{animated_t['max']:.4f}s, "
                f"{row['animated_webp_bytes']['median']} B)"
            )
            del frames
            frames = None
            del base
            gc.collect()
    finally:
        if frames is not None:
            del frames
        gc.collect()
        tmpdir.cleanup()
        after = image_files_snapshot()
        leaked = after - before
        for path in leaked:
            Path(path).unlink(missing_ok=True)
    assert not Path(tmpdir.name).exists(), "temp directory was not cleaned up"
    assert not leaked, f"benchmark left image files behind: {sorted(leaked)}"
    print("cleanup: in-memory frames deleted; no image files left behind")
    print("JSON_RESULT " + json.dumps({"machine": specs, "results": results}, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
