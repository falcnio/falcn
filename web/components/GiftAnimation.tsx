"use client";

import type { AnimationItem } from "lottie-web";
import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from "react";

// Editorial model selection only. This never supplies observations to the index.
// Model names at the time of sale: salestracker.tg/guides/most-expensive-telegram-gifts
export const gifts = [
  {
    name: "Plush Pepe",
    model: "Cozy Galaxy",
    giftId: "5936013938331222567",
    slugPrefix: "PlushPepe",
    path: "5936013938331222567/model/Cozy%20Galaxy",
    accent: "#38bdf8",
  },
  {
    name: "Durov’s Cap",
    model: "Artwork",
    giftId: "5915521180483191380",
    slugPrefix: "DurovsCap",
    path: "5915521180483191380/model/Artwork",
    accent: "#60a5fa",
  },
  {
    name: "Loot Bag",
    model: "Scrooge",
    giftId: "5868659926187901653",
    slugPrefix: "LootBag",
    path: "5868659926187901653/model/Scrooge",
    accent: "#f59e0b",
  },
  {
    name: "Heart Locket",
    model: "Turtles",
    giftId: "5868455043362980631",
    slugPrefix: "HeartLocket",
    path: "5868455043362980631/model/Turtles",
    accent: "#34d399",
  },
  {
    name: "Swiss Watch",
    model: "Day Trader",
    giftId: "5936043693864651359",
    slugPrefix: "SwissWatch",
    path: "5936043693864651359/model/Day%20Trader",
    accent: "#a78bfa",
  },
];
// Our own copies of Telegram's art. Each URL takes /image, /tgs or /json.
const source = "/api/v1/media";
export const modelURL = (path: string) => source + "/traits/" + path;
// The collection's original (not yet upgraded) gift, keyed by its exact ID.
export const originalURL = (giftId: string) => source + "/gifts/" + encodeURIComponent(giftId);

export function GiftPoster({ index, className }: { index: number; className?: string }) {
  const [stage, setStage] = useState<"initial" | "retry" | "failed">("initial");
  const image = useRef<HTMLImageElement>(null);
  useEffect(() => {
    setStage("initial");
  }, [index]);
  useEffect(() => {
    if (stage === "initial" && image.current?.complete && !image.current.naturalWidth) {
      setStage("retry");
    }
  }, [index, stage]);
  if (stage === "failed") {
    return (
      <span className={className ? `gift-fallback ${className}` : "gift-fallback"}>
        <img src="/falcn-mark.svg" alt="" width={40} height={40} className="gift-fallback-mark" />
        <span>{gifts[index].name}</span>
      </span>
    );
  }
  const src = modelURL(gifts[index].path) + "/image" + (stage === "retry" ? "?refresh=1" : "");
  return (
    <img
      ref={image}
      className={className}
      alt=""
      fetchPriority="high"
      referrerPolicy="no-referrer"
      src={src}
      onError={() => setStage((current) => (current === "initial" ? "retry" : "failed"))}
    />
  );
}

async function readSticker(url: string, signal: AbortSignal) {
  const load = async (cache: RequestCache) => {
    const response = await fetch(url + "/tgs", {
      credentials: "omit", referrerPolicy: "no-referrer", cache, signal,
    });
    if (!response.ok || !response.body) throw new Error("Missing sticker");
    const stream = response.body.pipeThrough(new DecompressionStream("gzip"));
    const data = await new Response(stream).json();
    if (data.w !== 512 || data.h !== 512 || !Array.isArray(data.layers) ||
        data.assets?.some((asset: { p?: string }) => asset.p)) throw new Error("Unsupported sticker");
    return data;
  };
  try {
    return await load("default");
  } catch (error) {
    if (signal.aborted) throw error;
    return await load("reload");
  }
}

// Decorative previews stay as stills until a desktop mouse rests on one.
// Keep a stable hit area while the art plays. A scrolling pass should not
// start a succession of requests for every thumbnail under the pointer.
function HoverArt({ url, size, style, fallback }: {
  url: string; size: number; style?: CSSProperties; fallback?: ReactNode;
}) {
  const [hover, setHover] = useState(false);
  const [play, setPlay] = useState(false);
  const [failed, setFailed] = useState(false);
  const image = useRef<HTMLImageElement>(null);
  // An image can fail before React attaches its error handler.
  useEffect(() => { if (image.current?.complete && !image.current.naturalWidth) setFailed(true); }, []);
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
      {failed ? fallback : <img ref={image} alt="" width={size} height={size} loading="lazy" decoding="async"
        fetchPriority="low" referrerPolicy="no-referrer"
        src={url + "/image"}
        onError={() => setFailed(true)} />}
      {play && !failed && <Sticker url={url} paused={false} />}
    </span>
  );
}

export function HoverGift({ path, size = 128, style }: {
  path: string; size?: number; style?: CSSProperties;
}) {
  return <HoverArt url={modelURL(path)} size={size} style={style} />;
}

export function OriginalGiftArt({ giftId, fallback }: { giftId: string; fallback: ReactNode }) {
  return <HoverArt url={originalURL(giftId)} size={160} fallback={fallback} />;
}

export function GiftAnimation({ index, paused }: { index: number; paused: boolean }) {
  return <Sticker url={modelURL(gifts[index].path)} paused={paused} posterIndex={index} />;
}

// The light renderer excludes the expression engine.
function Sticker({ url, paused, posterIndex }: { url: string; paused: boolean; posterIndex?: number }) {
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
    Promise.all([import("lottie-web/build/player/lottie_light"), readSticker(url, controller.signal)])
      .then(([{ default: lottie }, animationData]) => {
        if (!host.current || controller.signal.aborted) return;
        const anim = lottie.loadAnimation({
          container: host.current, renderer: "svg", loop: true, autoplay: true, animationData,
          rendererSettings: { progressiveLoad: false, focusable: false },
        });
        player.current = anim;
        if (host.current.querySelector("svg")) {
          setReady(true);
        } else {
          anim.addEventListener("DOMLoaded", () => setReady(true));
        }
        anim.addEventListener("error", () => setReady(false));
      })
      .catch(() => { /* Leave the poster visible when playback is unsupported or offline. */ })
      .finally(() => window.clearTimeout(timeout));
    return () => { window.clearTimeout(timeout); controller.abort(); };
  }, [url, run]);

  useEffect(() => () => { player.current?.destroy(); player.current = null; }, [url]);

  return <span className="gift-animation" data-ready={ready} aria-hidden="true">
    {!ready && posterIndex !== undefined && <GiftPoster index={posterIndex} />}
    <span ref={host} style={{ visibility: ready ? "visible" : "hidden" }} />
  </span>;
}
