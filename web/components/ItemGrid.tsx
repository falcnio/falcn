"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import ItemCard from "@/components/ItemCard";
import type { ItemPage, ItemSummary, MediaHotlink, MediaResolveResult } from "@/lib/api";

type Props = {
  initialItems: ItemSummary[];
  checkedItems?: ItemSummary[];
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

// Bounded cursor grid: explicit paging avoids draining pages and media
// automatically. Item data appears before optional poster enrichment.
// Keying by filter query cancels obsolete requests on filter navigation.
export default function ItemGrid({
  initialItems,
  checkedItems,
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
  const market = new URLSearchParams(queryBase).get("market");
  const [items, setItems] = useState(initialItems);
  const [cursor, setCursor] = useState(initialCursor);
  const [media, setMedia] = useState(initialMedia);
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);
  const request = useRef<AbortController | null>(null);
  const [sessionExpired, setSessionExpired] = useState(false);
  const checked = useMemo(() => new Map(checkedItems?.map(item => [item.slug, item])), [checkedItems]);

  // Render known items immediately; posters are optional enrichment.
  // One bounded batch per page, rather than blocking SSR or N media calls.
  useEffect(() => {
    const missing = items.filter((item) => !media[item.slug]).map((item) => item.slug);
    if (!missing.length) return;
    const controller = new AbortController();
    void fetch("/backend/v1/media:resolve", {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ slugs: missing }),
      signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5_000)]),
    }).then(async (response) => {
      if (!response.ok) return;
      const resolved = await response.json() as MediaResolveResult;
      if (controller.signal.aborted || !Array.isArray(resolved.entries)) return;
      const entries = Object.fromEntries(resolved.entries.filter((entry) => entry.media).map((entry) => [entry.slug, entry.media as MediaHotlink]));
      setMedia((previous) => ({ ...previous, ...entries }));
    }).catch(() => { /* Numbered placeholders remain usable. */ });
    return () => controller.abort();
    // A new item page triggers a batch. A failed media request is not auto-retried.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [items]);

  useEffect(() => () => request.current?.abort(), []);

  async function loadMore() {
    if (!cursor || request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setLoading(true);
    setFailed(false);
    try {
      const response = await fetch(`/backend/v1/items?${queryBase}&cursor=${encodeURIComponent(cursor)}`,
        { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(17_000)]) });
      if (response.status === 401) setSessionExpired(true);
      if (!response.ok) throw new Error("Items unavailable");
      const page = await response.json() as ItemPage;
      if (!Array.isArray(page.items) || (page.next_cursor && page.next_cursor === cursor)) {
        throw new Error("Invalid cursor page");
      }
      if (controller.signal.aborted) return;
      setItems((previous) => {
        const seen = new Set(previous.map((item) => item.slug));
        return [...previous, ...page.items.filter((item) => !seen.has(item.slug))];
      });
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
      <div className="item-grid">
        {items.map((item, i) => {
          const observed = checked.get(item.slug);
          const current = observed ? {
            ...item,
            offers: [...(observed.offers ?? []), ...(item.offers ?? []).filter(offer => offer.market !== "telegram")],
          } : item;
          return (
          <ItemCard
            key={item.slug}
            item={current}
            market={market}
            media={media[item.slug]}
            index={i}
            compareLabels={{ add: compareAddLabel, remove: compareRemoveLabel, full: compareFullLabel }}
          />
          );
        })}
      </div>
      <div className="mt-6 flex flex-col items-center gap-3">
        {itemsLabel ? <p className="text-sm opacity-60" aria-live="polite">{items.length} {itemsLabel}</p> : null}
        {failed ? <p role="alert" className="text-sm">{sessionExpired ? <a href="/login" className="text-link">Your session expired. Sign in again →</a> : errorLabel}</p> : null}
        {cursor ? <button type="button" onClick={() => void loadMore()} disabled={loading} className="button">
          {loading ? loadingLabel : loadMoreLabel}
        </button> : null}
      </div>
    </div>
  );
}
