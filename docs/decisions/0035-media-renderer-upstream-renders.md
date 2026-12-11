# ADR 0035: Media upstream renders and native rlottie renderer choice

Status: accepted for Spike C evidence.
Date: 2026-12-11. Plan: §10.2–10.9, §16, §20.2 Spike C. Evidence:
[media spike](../verification/2026-12-11-spike-c-media.md).

Upstream Fragment per-slug files are already composed renders: a static
1500×1500 WebP poster and a composed Lottie JSON (512×512, 60 fps, 180
frames; Background gradient + Pattern + Gift layers) at lowercase-slug URLs.
Component TGS files are not published at guessed CDN paths; components stay
Telegram documents fetched via MTProto when mirroring is approved.

Renderer decision for the future media pipeline (§5.3, §10.6): native
workers around rlottie (Surface API; measured 4.24 ms/frame at 256 px on the
2-CPU test server for this gift) with ffmpeg/libvpx for WebM and libwebp
encoding. Pure-Python lottie+cairosvg is rejected: it crashes on upstream
gradient stops and needs native cairo. No thorvg binary/pip distribution was
available in the test environment; rlottie is in Ubuntu packages
(`librlottie-dev`) and matches the plan's first choice.

Delivery decision until licensing clears (§10.9, Spike E): hotlink mode —
expose upstream composed poster/Lottie URLs per slug (lowercase) without
mirroring or transforming artwork. Mirror mode with component composition
(backdrop gradient + tinted pattern + model) follows only after the §16.5
legal checklist; the probe renders above prove the composition pipeline but
nothing was retained or committed from them.

Deferred: MediaSource API fields/endpoints, component fetching via
MTProto, content-hash asset versioning, render farm scheduling (§10.7),
refresh fan-out (§10.8), and production encode presets.
