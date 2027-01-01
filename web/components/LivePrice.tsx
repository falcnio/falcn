"use client";

import Link from "next/link";
import type { components } from "@/lib/api-types";
import { compareDecimal, formatMoney, formatGiftUSD, multiplyDecimal, type Money } from "@/lib/format";
import { useLiveRates, useOffers } from "@/lib/live-prices";

type Offer = components["schemas"]["ItemOffer"];
type Price = Pick<Offer, "price" | "price_usd" | "usd_rate">;
type Listing = components["schemas"]["ListingDetail"];

function reference({ price, price_usd, usd_rate }: Price, ticks: ReturnType<typeof useLiveRates>) {
  if (price.currency !== "GRAM") return;
  const tick = ticks ? ticks.find(t => t.currency === "GRAM") : usd_rate;
  if (!tick || tick.usd_stale) return;
  const value = ticks ? multiplyDecimal(price.amount, tick.usd_per_major_unit) : price_usd;
  return value ? { value, tick } : undefined;
}

function GramUSD(props: Price) {
  const quote = reference(props, useLiveRates());
  if (!quote) return null;
  const { value, tick } = quote;
  return (
    <span className="usd-value" title={`$${value} USD · 1 GRAM = $${tick.usd_per_major_unit} · ${tick.observed_at}`}>
      {formatGiftUSD(value)}
    </span>
  );
}

export function LivePrice(props: Price) {
  return <span className="live-price">
    <span>{formatMoney(props.price)}</span>
    {props.price.currency === "GRAM" && <GramUSD {...props} />}
  </span>;
}

export function SecondaryPrice({ offer }: { offer: Offer | Listing }) {
  return offer.price_2 ? <LivePrice price={offer.price_2} price_usd={offer.price_2_usd} usd_rate={offer.usd_rate} /> : null;
}

export function LiveFloors({ slug, listings }: { slug: string; listings: Listing[] }) {
  const latest = useOffers(slug);
  const offers = latest?.offers ?? listings;
  const best = new Map<Money["currency"], Price>();
  for (const offer of offers) {
    const prior = best.get(offer.price.currency);
    if (!prior || compareDecimal(offer.price.amount, prior.price.amount) < 0) best.set(offer.price.currency, offer);
  }
  if (!best.size) return "—";
  return <>{[...best.values()].map(offer =>
    <span key={offer.price.currency}><LivePrice {...offer} />{" "}</span>
  )}{latest?.failed && <small>Stale</small>}</>;
}

export function FloorLink({ floors, label, ...props }: {
  floors: Price[];
  label: string;
  href: string;
  className: string;
  "aria-current"?: "true";
  children: React.ReactNode;
}) {
  const ticks = useLiveRates();
  const title = floors.map(floor => {
    const quote = reference(floor, ticks);
    return formatMoney(floor.price) + (quote ? ` ($${quote.value} USD)` : "");
  }).join(" · ");
  return <Link {...props} prefetch={false} title={title ? `${label}: ${title}` : undefined} />;
}
