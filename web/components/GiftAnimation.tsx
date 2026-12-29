"use client";

import type { AnimationItem } from "lottie-web";
import { useEffect, useRef, useState, type CSSProperties } from "react";

// Editorial model selection only. This never supplies observations to the index.
// Model names at the time of sale: salestracker.tg/guides/most-expensive-telegram-gifts
export const gifts = [
  { name: "Plush Pepe", model: "Cozy Galaxy", path: "plushpepe/Cozy%20Galaxy" },
  { name: "Durov’s Cap", model: "Artwork", path: "durovscap/Artwork" },
  { name: "Loot Bag", model: "Scrooge", path: "lootbag/Scrooge" },
  { name: "Heart Locket", model: "Turtles", path: "heartlocket/Turtles" },
  { name: "Swiss Watch", model: "Day Trader", path: "swisswatch/Day%20Trader" },
];
const modelURL = (path: string) => "https://api.changes.tg/model/" + path;

export function GiftPoster({ index }: { index: number }) {
  const [failed, setFailed] = useState(false);
  if (failed) return <span className="gift-fallback">Preview unavailable</span>;
  return <img alt="" fetchPriority="high" referrerPolicy="no-referrer"
    src={modelURL(gifts[index].path) + ".png?size=512"}
    onError={() => setFailed(true)} />;
}

async function readSticker(path: string, signal: AbortSignal) {
  const response = await fetch(modelURL(path) + ".tgs", {
    credentials: "omit", referrerPolicy: "no-referrer", signal,
  });
  if (!response.ok || !response.body) throw new Error("Missing sticker");
  const stream = response.body.pipeThrough(new DecompressionStream("gzip"));
  const data = await new Response(stream).json();
  if (data.w !== 512 || data.h !== 512 || !Array.isArray(data.layers) ||
      data.assets?.some((asset: {p?: string}) => asset.p)) throw new Error("Unsupported sticker");
  return data;
}

// Decorative previews stay as stills until a desktop mouse rests on one.
// Keep a stable hit area while the art plays. A scrolling pass should not
// start a succession of requests for every thumbnail under the pointer.
export function HoverGift({ path, size = 128, style }: {
  path: string; size?: number; style?: CSSProperties;
}) {
  const [hover, setHover] = useState(false);
  const [play, setPlay] = useState(false);
  useEffect(() => {
    if (!hover) return;
    const media = matchMedia("(min-width: 1024px) and (hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference)");
    const timer = window.setTimeout(() => setPlay(media.matches), 120);
    const stop = () => { if (!media.matches) setPlay(false); };
    media.addEventListener("change", stop);
    return () => {
      clearTimeout(timer);
      media.removeEventListener("change", stop);
    };
  }, [hover]);
  return (
    <span className="gift-thumb" style={style}
      onPointerEnter={(e) => { if (e.pointerType === "mouse") setHover(true); }}
      onPointerLeave={() => { setPlay(false); setHover(false); }}>
      <img alt="" width={size} height={size} loading="lazy" decoding="async"
        fetchPriority="low" referrerPolicy="no-referrer"
        src={modelURL(path) + ".png?size=" + (size > 64 ? 256 : 128)}
        onError={(e) => { e.currentTarget.hidden = true; }} />
      {play && <Sticker path={path} paused={false} />}
    </span>
  );
}

export function GiftAnimation({ index, paused }: { index: number; paused: boolean }) {
  return <Sticker path={gifts[index].path} paused={paused} posterIndex={index} />;
}

// The light renderer excludes the expression engine.
function Sticker({ path, paused, posterIndex }: { path: string; paused: boolean; posterIndex?: number }) {
  const host = useRef<HTMLSpanElement>(null);
  const player = useRef<AnimationItem | null>(null);
  const [ready, setReady] = useState(false);
  const [visible, setVisible] = useState(false);
  useEffect(() => {
    const node = host.current!;
    let inView = false;
    const update = () => setVisible(inView && !document.hidden);
    const observer = new IntersectionObserver(([entry]) => { inView = entry.isIntersecting; update(); });
    observer.observe(node);
    document.addEventListener("visibilitychange", update);
    return () => {
      observer.disconnect();
      document.removeEventListener("visibilitychange", update);
    };
  }, []);

  const run = visible && !paused;
  useEffect(() => {
    if (!run) { player.current?.pause(); return; }
    if (player.current) { player.current.play(); return; }
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 8000);
    Promise.all([import("lottie-web/build/player/lottie_light"), readSticker(path, controller.signal)])
      .then(([{ default: lottie }, animationData]) => {
        if (!host.current || controller.signal.aborted) return;
        const anim = lottie.loadAnimation({
          container: host.current, renderer: "svg", loop: true, autoplay: true, animationData,
          rendererSettings: { progressiveLoad: false, focusable: false },
        });
        player.current = anim;
        anim.addEventListener("DOMLoaded", () => setReady(true));
        anim.addEventListener("error", () => setReady(false));
      })
      .catch(() => { /* Leave the poster visible when playback is unsupported or offline. */ })
      .finally(() => window.clearTimeout(timeout));
    return () => { window.clearTimeout(timeout); controller.abort(); };
  }, [path, run]);

  useEffect(() => () => { player.current?.destroy(); player.current = null; }, [path]);

  return <span className="gift-animation" data-ready={ready} aria-hidden="true">
    {!ready && posterIndex !== undefined && <GiftPoster index={posterIndex} />}
    <span ref={host} style={{ visibility: ready ? "visible" : "hidden" }} />
  </span>;
}
