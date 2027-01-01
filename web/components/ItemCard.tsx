"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import type { ItemSummary, MediaHotlink } from "@/lib/api";
import { readCompare, toggleCompare, COMPARE_EVENT, COMPARE_MAX } from "@/lib/compare";
import { LivePrice, SecondaryPrice } from "./LivePrice";
import { useOffers } from "@/lib/live-prices";
import { collectionName } from "@/lib/names";

type Props = {
  item: ItemSummary;
  market?: string | null;
  media?: MediaHotlink;
  compareLabels: { add: string; remove: string; full: string };
  index?: number;
};

// Shared gift card for grids (collection, search, lookup, compare).
// Poster is hotlinked (never mirrored here); a failed poster falls
// back to the item number so browsing never depends on upstream CDN.
export default function ItemCard({ item, market, media, compareLabels, index = 0 }: Props) {
  const latest = useOffers(item.slug);
  // An explicit Telegram check may be newer than the saved projection.
  const checked = item.offers?.find(offer => offer.market === "telegram");
  const saved = latest?.offers?.find(offer => offer.market === "telegram");
  const offers = latest?.offers && checked && saved && checked.observed_at > saved.observed_at
    ? latest.offers.map(offer => offer.market === "telegram" ? checked : offer)
    : latest?.offers ?? item.offers;
  const shown = market ? offers?.filter(offer => offer.market === market) : offers;
  const [imageFailed, setImageFailed] = useState(false);
  const [selected, setSelected] = useState(false);
  const [full, setFull] = useState(false);

  useEffect(() => {
    const sync = () => setSelected(readCompare().includes(item.slug));
    sync();
    const onChange = (e: Event) => {
      const detail = (e as CustomEvent<string[]>).detail;
      if (Array.isArray(detail)) setSelected(detail.includes(item.slug));
      else sync();
    };
    window.addEventListener(COMPARE_EVENT, onChange);
    window.addEventListener("storage", sync);
    return () => {
      window.removeEventListener(COMPARE_EVENT, onChange);
      window.removeEventListener("storage", sync);
    };
  }, [item.slug]);

  return (
    <div
      className="gift-card fade-up"
      style={{ "--i": Math.min(index, 11) } as React.CSSProperties}
    >
      <button
        type="button"
        className="compare-toggle"
        aria-pressed={selected}
        aria-label={selected ? compareLabels.remove : compareLabels.add}
        title={full ? compareLabels.full : selected ? compareLabels.remove : compareLabels.add}
        onClick={(e) => {
          e.preventDefault();
          e.stopPropagation();
          const res = toggleCompare(item.slug);
          setSelected(res.list.includes(item.slug));
          setFull(res.full);
          if (!res.full) setFull(false);
        }}
      >
        {selected ? "✓" : "+"}
      </button>
      <Link href={`/items/${encodeURIComponent(item.slug)}`} prefetch={false} className="gift-card-link">
        <div className="gift-poster">
          {media?.poster_url && !imageFailed ? (
            // eslint-disable-next-line @next/next/no-img-element
            <img
              src={media.poster_url}
              alt={item.slug}
              loading="lazy"
              decoding="async"
              fetchPriority="low"
              onError={() => setImageFailed(true)}
            />
          ) : (
            <span className="gift-num">#{item.num}</span>
          )}
        </div>
        <div className="gift-meta">
          <span className="gift-slug">{collectionName({ id: item.slug, slug_prefix: item.slug.split("-")[0] })} #{item.num}</span>
          <span className="gift-attrs">{item.model}</span>
          <span className="gift-sub">
            {item.pattern} · {item.backdrop}
          </span>
          {shown?.map(offer => (
            <span key={offer.market} className="gift-offer">
              <strong><LivePrice {...offer} /></strong>
              <SecondaryPrice offer={offer} />
              <small>
                {offer.market} · {latest?.failed || offer.is_stale ? "Stale · " : ""}
                <time dateTime={offer.observed_at}>{offer.observed_at.slice(5, 16).replace("-", "/").replace("T", " ")} UTC</time>
              </small>
            </span>
          ))}
        </div>
      </Link>
    </div>
  );
}
