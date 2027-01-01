"use client";

import type { FreshnessField, ListingDetailExt } from "@/lib/api";
import { formatAgeMs, formatDateTime } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";
import { useOffers } from "@/lib/live-prices";
import { LivePrice, SecondaryPrice } from "./LivePrice";

export function FreshnessBadge({ freshness }: { freshness?: FreshnessField }) {
  const t = getDictionary("en");
  if (!freshness?.state) return null;
  const labels: Record<string, string> = {
    fresh: t.freshnessFresh,
    delayed: t.freshnessDelayed,
    stale: t.freshnessStale,
    unavailable: t.freshnessUnavailable,
  };
  const age = formatAgeMs(freshness.age_ms);
  return (
    <span className={`fresh-badge fresh-${freshness.state}`}>
      {labels[freshness.state] ?? freshness.state}
      {age ? <span className="opacity-75">· {age} old</span> : null}
    </span>
  );
}

export function LiveListings({ slug, listings }: { slug: string; listings: ListingDetailExt[] }) {
  const t = getDictionary("en");
  const latest = useOffers(slug);
  const offers = latest?.offers ?? listings;
  if (!offers.length) return <p className="price-label">{t.noListings}</p>;
  return offers.map((offer, i) => {
    const original = listings.find(l => l.market === offer.market && l.price.amount === offer.price.amount &&
      l.price.currency === offer.price.currency && l.price_2?.amount === offer.price_2?.amount && l.price_2?.currency === offer.price_2?.currency);
    return (
      <div key={`${offer.market}-${i}`} className="price-row">
        <div>
          <p className="price-label">For sale on <span className="capitalize">{offer.market}</span></p>
          <p className="price-value"><LivePrice {...offer} /></p>
          {offer.price_2 && <p className="price-value"><SecondaryPrice offer={offer} /></p>}
        </div>
        <div className="price-meta">
          {!latest && <FreshnessBadge freshness={original?.freshness} />}
          {(latest?.failed || offer.is_stale) && (latest || original?.freshness?.state !== "stale") &&
            <span className="fresh-badge fresh-stale">{t.stale}</span>}
          {original && <span>Listed {formatDateTime(original.listed_at) ?? formatDateTime(original.price_changed_at) ?? "—"}</span>}
          {"observed_at" in offer && <span>Checked {formatDateTime(offer.observed_at)}</span>}
        </div>
      </div>
    );
  });
}
