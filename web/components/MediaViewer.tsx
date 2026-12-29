"use client";

import { useEffect, useRef, useState } from "react";

type Props = {
  posterUrl?: string | null;
  lottieUrl?: string | null;
  credit?: string | null;
  title: string;
  playLabel: string;
  stopLabel: string;
};

/**
 * Poster-first media with lazy Lottie playback (plan §10/§19.1):
 * animation JS is dynamically imported only on intent (hover/focus/
 * button), never autoplays with reduced motion, and the poster is
 * always the SSR/no-JS fallback. Artwork is hotlinked from the API —
 * the web tier never fetches or mirrors media itself.
 */
export default function MediaViewer({
  posterUrl,
  lottieUrl,
  credit,
  title,
  playLabel,
  stopLabel,
}: Props) {
  const [playing, setPlaying] = useState(false);
  const containerRef = useRef<HTMLDivElement>(null);
  const animRef = useRef<{ destroy: () => void } | null>(null);

  const stop = () => {
    animRef.current?.destroy();
    animRef.current = null;
    setPlaying(false);
  };

  const start = async () => {
    if (!lottieUrl || playing || !containerRef.current) return;
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const mod = await import("lottie-web");
    if (!containerRef.current) return;
    animRef.current = mod.default.loadAnimation({
      container: containerRef.current,
      renderer: "svg",
      loop: true,
      autoplay: true,
      path: lottieUrl,
    }) as { destroy: () => void };
    setPlaying(true);
  };

  useEffect(() => stop, []); // destroy on unmount

  if (!posterUrl && !lottieUrl) return null;

  return (
    <figure className="card media-panel">
      <div
        onMouseEnter={() => void start()}
        onFocus={() => void start()}
        className="relative mx-auto aspect-square w-full max-w-sm transition-transform duration-500 hover:scale-[1.02]"
      >
        {posterUrl ? (
          // Hotlinked upstream poster (Fragment CDN allowlisted in next.config).
          // eslint-disable-next-line @next/next/no-img-element
          <img
            src={posterUrl}
            alt={title}
            className="h-full w-full object-contain"
            loading="lazy"
          />
        ) : null}
        <div
          ref={containerRef}
          aria-hidden={!playing}
          className="absolute inset-0"
          style={{ display: playing ? "block" : "none" }}
        />
      </div>
      <figcaption className="mt-3 flex flex-wrap items-center gap-3 text-sm">
        {lottieUrl ? (
          <button
            type="button"
            className="chip"
            onClick={() => (playing ? stop() : void start())}
            aria-pressed={playing}
          >
            {playing ? stopLabel : playLabel}
          </button>
        ) : null}
        {credit ? <span className="opacity-70">{credit}</span> : null}
      </figcaption>
    </figure>
  );
}
