"use client";

import type { CollectionDetail } from "@/lib/api";
import { getDictionary } from "@/lib/i18n";
import { useCollectionStats } from "@/lib/live-prices";
import { LivePrice } from "./LivePrice";

export default function CollectionStats({ collection }: { collection: CollectionDetail }) {
  const t = getDictionary("en");
  const { issued, total, listed_count, floors } = useCollectionStats(collection);
  const stats = [
    ...floors.map((f) => ({ label: `Lowest price · ${f.price.currency === "STARS" ? "Stars" : f.price.currency}`, value: <LivePrice {...f} />, accent: true })),
    { label: t.sampledListings, value: listed_count?.toLocaleString("en-US") ?? "—", accent: false },
    { label: t.issued, value: issued?.toLocaleString("en-US") ?? "—", accent: false },
    { label: "Total supply", value: total?.toLocaleString("en-US") ?? "—", accent: false },
  ];
  return (
    <dl className="hero-stats">{stats.map(({ label, value, accent }) => <div key={label} data-accent={accent}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>
  );
}
