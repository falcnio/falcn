"use client";

import { useVirtualizer } from "@tanstack/react-virtual";
import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import type { ItemPage, ItemSummary } from "@/lib/api";

const ROW_HEIGHT = 176;

function ItemCard({ item }: { item: ItemSummary }) {
  return (
    <Link
      href={`/items/${encodeURIComponent(item.slug)}`}
      className="card block h-full overflow-hidden"
    >
      <span className="font-semibold break-all">{item.slug}</span>
      <span className="mt-1 block text-sm opacity-80">#{item.num}</span>
      <span className="mt-2 block truncate text-sm">{item.model}</span>
      <span className="block truncate text-sm opacity-80">{item.pattern}</span>
      <span className="block truncate text-sm opacity-80">{item.backdrop}</span>
    </Link>
  );
}

type Props = {
  initialItems: ItemSummary[];
  initialCursor: string | null;
  // Query string (no cursor) reused for cursor pages via the
  // same-origin /backend rewrite — public API only, no key client-side.
  queryBase: string;
  loadMoreLabel: string;
  loadingLabel: string;
};

/**
 * Virtualized item grid (plan §19.1): SSR renders the first page as a
 * plain grid (SEO/no-JS), then TanStack Virtual takes over with a
 * bounded DOM window; additional cursor pages load on scroll.
 */
export default function ItemGrid({
  initialItems,
  initialCursor,
  queryBase,
  loadMoreLabel,
  loadingLabel,
}: Props) {
  const [items, setItems] = useState<ItemSummary[]>(initialItems);
  const [cursor, setCursor] = useState<string | null>(initialCursor);
  const [loading, setLoading] = useState(false);
  const [width, setWidth] = useState(0);
  const scrollRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    setItems(initialItems);
    setCursor(initialCursor);
  }, [initialItems, initialCursor]);

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const measure = () => setWidth(el.clientWidth);
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const columns = width >= 1024 ? 4 : width >= 640 ? 3 : width >= 400 ? 2 : 1;
  const rows = Math.ceil(items.length / Math.max(columns, 1));

  const virtualizer = useVirtualizer({
    count: rows,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => ROW_HEIGHT,
    overscan: 3,
    enabled: width > 0,
  });

  useEffect(() => {
    if (width === 0 || loading || !cursor) return;
    const visible = virtualizer.getVirtualItems();
    const lastVisible = visible.length ? visible[visible.length - 1].index : -1;
    if (lastVisible < rows - 2) return;
    let cancelled = false;
    setLoading(true);
    fetch(`/backend/v1/items?${queryBase}&cursor=${encodeURIComponent(cursor)}`)
      .then((r) => (r.ok ? (r.json() as Promise<ItemPage>) : null))
      .then((page) => {
        if (cancelled || !page) return;
        setItems((prev) => [...prev, ...page.items]);
        setCursor(page.next_cursor ?? null);
      })
      .catch(() => undefined)
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
    // virtualizer identity changes every render; key on scroll position instead.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [width, cursor, loading, rows, queryBase, virtualizer.getVirtualItems().length]);

  if (width === 0) {
    // SSR / pre-measure render: plain responsive grid of the first page.
    return (
      <div ref={scrollRef} className="max-h-[720px] overflow-auto">
        <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-4">
          {items.map((item) => (
            <div key={item.slug} style={{ height: ROW_HEIGHT - 8 }}>
              <ItemCard item={item} />
            </div>
          ))}
        </div>
        {loading ? <p className="py-3 text-sm opacity-70">{loadingLabel}</p> : null}
      </div>
    );
  }

  return (
    <div>
      <div ref={scrollRef} className="max-h-[720px] overflow-auto">
        <div
          style={{
            height: virtualizer.getTotalSize(),
            width: "100%",
            position: "relative",
          }}
        >
          {virtualizer.getVirtualItems().map((row) => {
            const slice = items.slice(row.index * columns, (row.index + 1) * columns);
            return (
              <div
                key={row.key}
                style={{
                  position: "absolute",
                  top: 0,
                  left: 0,
                  width: "100%",
                  transform: `translateY(${row.start}px)`,
                  paddingBottom: 8,
                }}
              >
                <div
                  className="grid gap-3"
                  style={{ gridTemplateColumns: `repeat(${columns}, minmax(0, 1fr))` }}
                >
                  {slice.map((item) => (
                    <div key={item.slug} style={{ height: ROW_HEIGHT - 8 }}>
                      <ItemCard item={item} />
                    </div>
                  ))}
                </div>
              </div>
            );
          })}
        </div>
      </div>
      {loading ? (
        <p className="py-3 text-sm opacity-70">{loadingLabel}</p>
      ) : cursor ? (
        <p className="py-3 text-sm opacity-70">{loadMoreLabel}</p>
      ) : null}
    </div>
  );
}
