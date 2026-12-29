"use client";

import { useEffect, useRef, useState } from "react";
import ItemCard from "@/components/ItemCard";
import type { ItemPage, ItemSummary, MediaHotlink, MediaResolveResult } from "@/lib/api";

type Props = {
  initialItems: ItemSummary[];
  initialCursor: string | null;
  initialMedia?: Record<string, MediaHotlink>;
  queryBase: string;
  loadMoreLabel: string;
  loadingLabel: string;
  errorLabel: string;
  itemsLabel: string;
  compareAddLabel: string;
  compareRemoveLabel: string;
  compareFullLabel: string;
};

// Cursor grid (plan §19.1): explicit button stays for keyboard/AT
// users and no-JS-observer environments; an IntersectionObserver
// sentinel auto-loads the next page near the viewport bottom.
// The page keys this component by filter query, cancelling an old
// request when filters change. Loading state never owns cleanup.
export default function ItemGrid({
  initialItems,
  initialCursor,
  initialMedia = {},
  queryBase,
  loadMoreLabel,
  loadingLabel,
  errorLabel,
  itemsLabel,
  compareAddLabel,
  compareRemoveLabel,
  compareFullLabel,
}: Props) {
  const [items, setItems] = useState(initialItems);
  const [cursor, setCursor] = useState(initialCursor);
  const [media, setMedia] = useState(initialMedia);
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);
  const request = useRef<AbortController | null>(null);
  const sentinelRef = useRef<HTMLDivElement | null>(null);
  const loadRef = useRef<() => Promise<void>>(async () => {});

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

  useEffect(() => {
    loadRef.current = loadMore;
  });

  useEffect(() => {
    const el = sentinelRef.current;
    if (!el || !cursor || loading || failed) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) void loadRef.current();
      },
      { rootMargin: "600px" },
    );
    observer.observe(el);
    return () => observer.disconnect();
  }, [cursor, loading, failed, items.length]);

  return (
    <div>
      <div className="item-grid">
        {items.map((item, i) => (
          <ItemCard
            key={item.slug}
            item={item}
            media={media[item.slug]}
            index={i}
            compareLabels={{ add: compareAddLabel, remove: compareRemoveLabel, full: compareFullLabel }}
          />
        ))}
      </div>
      <div ref={sentinelRef} aria-hidden />
      <div className="mt-6 flex flex-col items-center gap-3">
        <p className="text-sm opacity-60" aria-live="polite">{items.length} {itemsLabel}</p>
        {failed ? <p role="alert" className="text-sm">{errorLabel}</p> : null}
        {cursor ? <button type="button" onClick={() => void loadMore()} disabled={loading} className="button">
          {loading ? loadingLabel : loadMoreLabel}
        </button> : null}
      </div>
    </div>
  );
}
