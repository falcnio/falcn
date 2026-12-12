"use client";

import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import type { ItemPage, ItemSummary, MediaHotlink, MediaResolveResult } from "@/lib/api";

function ItemCard({ item, media }: { item: ItemSummary; media?: MediaHotlink }) {
  const [imageFailed, setImageFailed] = useState(false);
  return (
    <Link href={`/items/${encodeURIComponent(item.slug)}`} className="gift-card">
      <div className="gift-poster">
        {media?.poster_url && !imageFailed ? (
          <img src={media.poster_url} alt={item.slug} loading="lazy" decoding="async"
            onError={() => setImageFailed(true)} />
        ) : <span className="text-3xl font-semibold opacity-30">#{item.num}</span>}
      </div>
      <div className="p-4">
        <span className="block truncate font-semibold">{item.slug}</span>
        <span className="mt-2 block truncate text-sm opacity-70">{item.model}</span>
        <span className="block truncate text-xs opacity-55">{item.pattern} · {item.backdrop}</span>
      </div>
    </Link>
  );
}

type Props = {
  initialItems: ItemSummary[];
  initialCursor: string | null;
  initialMedia?: Record<string, MediaHotlink>;
  queryBase: string;
  loadMoreLabel: string;
  loadingLabel: string;
  errorLabel: string;
  itemsLabel: string;
};

// Explicit cursor loading keeps the MVP predictable and keyboard accessible.
// The page keys this component by filter query, cancelling an old request when
// filters change. Loading state never owns request cleanup.
export default function ItemGrid({ initialItems, initialCursor, initialMedia = {}, queryBase,
  loadMoreLabel, loadingLabel, errorLabel, itemsLabel }: Props) {
  const [items, setItems] = useState(initialItems);
  const [cursor, setCursor] = useState(initialCursor);
  const [media, setMedia] = useState(initialMedia);
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);
  const request = useRef<AbortController | null>(null);

  useEffect(() => () => request.current?.abort(), []);

  async function loadMore() {
    if (!cursor || request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setLoading(true);
    setFailed(false);
    try {
      const response = await fetch(`/backend/v1/items?${queryBase}&cursor=${encodeURIComponent(cursor)}`,
        { signal: controller.signal });
      if (!response.ok) throw new Error("Items unavailable");
      const page = await response.json() as ItemPage;
      if (!Array.isArray(page.items) || (page.next_cursor && page.next_cursor === cursor)) {
        throw new Error("Invalid cursor page");
      }
      let resolved: MediaResolveResult | undefined;
      if (page.items.length) {
        try {
          const posters = await fetch("/backend/v1/media:resolve", {
            method: "POST", headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ slugs: page.items.map((item) => item.slug) }),
            signal: controller.signal,
          });
          if (posters.ok) resolved = await posters.json() as MediaResolveResult;
        } catch { /* Item browsing stays available when posters are unavailable. */ }
      }
      if (controller.signal.aborted) return;
      setItems((previous) => {
        const seen = new Set(previous.map((item) => item.slug));
        return [...previous, ...page.items.filter((item) => !seen.has(item.slug))];
      });
      if (resolved) {
        const entries = Object.fromEntries(resolved.entries.filter((entry) => entry.media)
          .map((entry) => [entry.slug, entry.media as MediaHotlink]));
        setMedia((previous) => ({ ...previous, ...entries }));
      }
      setCursor(page.next_cursor ?? null);
    } catch {
      if (!controller.signal.aborted) setFailed(true);
    } finally {
      request.current = null;
      if (!controller.signal.aborted) setLoading(false);
    }
  }

  return (
    <div>
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-4">
        {items.map((item) => <ItemCard key={item.slug} item={item} media={media[item.slug]} />)}
      </div>
      <div className="mt-6 flex flex-col items-center gap-3">
        <p className="text-sm opacity-60" aria-live="polite">{items.length} {itemsLabel}</p>
        {failed ? <p role="alert" className="text-sm">{errorLabel}</p> : null}
        {cursor ? <button type="button" onClick={loadMore} disabled={loading} className="button">
          {loading ? loadingLabel : loadMoreLabel}
        </button> : null}
      </div>
    </div>
  );
}
