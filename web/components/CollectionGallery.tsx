"use client";

import Link from "next/link";
import { useEffect, useMemo, useState, type CSSProperties } from "react";
import { useSearchParams } from "next/navigation";
import type { CollectionCard, CollectionGrid } from "@/lib/api";
import { Icon } from "./Icons";
import { OriginalGiftArt } from "./GiftAnimation";
import { collectionName, isNamed } from "@/lib/names";

const formatCount = new Intl.NumberFormat("en-US");
const count = (value: number | null) => value === null ? "—" : formatCount.format(value);
const searchKey = (value: string) => value.toLowerCase().replace(/[^\p{L}\p{N}]/gu, "");

function CollectionTile({ card, name, index }: { card: CollectionCard; name: string; index: number }) {
  const initials = name.split(/\s+/).slice(0, 2).map(word => word[0]).join("");
  const stars = card.original && formatCount.format(BigInt(card.original.stars));
  const stats = [["Models", card.models], ["Patterns", card.patterns], ["Backdrops", card.backdrops]] as const;
  return (
    <Link className="collection-tile" href={`/collections/${encodeURIComponent(card.id)}`} prefetch={false}
      style={{ "--i": Math.min(index, 24) } as CSSProperties}>
      <span className="collection-square">
        <span className="original-gift">
          <OriginalGiftArt giftId={card.gift_id}
            fallback={<span className="original-initials" aria-hidden="true">{initials || <Icon name="gift" width="32" />}</span>} />
        </span>
        {stars && <small className="original-stars" title="Original price in Telegram Stars"
          aria-label={"Original price " + stars + " Stars"}>{stars} ★</small>}
        <span className="collection-stats">
          {stats.map(([label, value]) => (
            <span key={label} className="collection-stat">
              <strong aria-label={value === null ? "Unavailable" : undefined}>{count(value)}</strong>
              <span>{label}</span>
            </span>
          ))}
        </span>
      </span>
      <span className="collection-name" title={name}>{name}</span>
      <span className="collection-issued">{card.issued === null ? "Supply unavailable" : count(card.issued) + " issued"}</span>
    </Link>
  );
}

const sorts = [["name", "A–Z"], ["issued", "Most issued"], ["models", "Most models"]] as const;
type Sort = (typeof sorts)[number][0];

export default function CollectionGallery({ grid, listed, initialQuery }: {
  grid: CollectionGrid;
  listed: boolean;
  initialQuery: string;
}) {
  const params = useSearchParams();
  const [query, setQuery] = useState(initialQuery);
  // The order lives in the URL, so returning to the gallery keeps it.
  const sort: Sort = sorts.find(([key]) => key === params.get("sort"))?.[0] ?? "name";
  useEffect(() => { setQuery(params.get("q")?.slice(0, 256) ?? ""); }, [params]);

  // Prepare the search strings and sort once. Each keystroke then scans only
  // the small in-memory catalog, without restarting any media requests.
  const entries = useMemo(() => {
    const collator = new Intl.Collator("en", { sensitivity: "base", numeric: true });
    return grid.collections.filter(isNamed).map(card => {
      const name = collectionName(card);
      return { card, name, search: [name, card.slug_prefix, card.gift_id, card.id].map(v => searchKey(v ?? "")) };
    }).sort((a, b) => collator.compare(a.name, b.name) || a.card.gift_id.localeCompare(b.card.gift_id));
  }, [grid.collections]);
  // Unknown values sort last instead of counting as zero.
  const sorted = useMemo(() => sort === "name" ? entries
    : [...entries].sort((a, b) => (b.card[sort] ?? -1) - (a.card[sort] ?? -1)), [entries, sort]);
  const term = searchKey(query);
  const visible = useMemo(() => term ? sorted.filter(entry => entry.search.some(key => key.includes(term))) : sorted, [sorted, term]);
  const slug = /^[A-Za-z][A-Za-z0-9]*-[1-9][0-9]*$/.test(query.trim()) ? query.trim() : "";
  function changeQuery(value: string) {
    setQuery(value);
    const url = new URL(window.location.href);
    url.searchParams.delete("cursor");
    if (value) url.searchParams.set("q", value);
    else url.searchParams.delete("q");
    window.history.replaceState(null, "", url);
  }
  function changeSort(value: Sort) {
    const url = new URL(window.location.href);
    if (value === "name") url.searchParams.delete("sort");
    else url.searchParams.set("sort", value);
    window.history.replaceState(null, "", url);
  }
  const otherView = new URLSearchParams();
  if (!listed) otherView.set("listed", "true");
  if (query) otherView.set("q", query);
  if (sort !== "name") otherView.set("sort", sort);
  return (
    <section className="collection-gallery" aria-label="Gift collections">
      <div className="gallery-tools">
        <h1>Collections <span aria-live="polite">{visible.length}</span></h1>
        <label className="gallery-search">
          <Icon name="search" width="17" />
          <input type="search" placeholder="Find a collection" aria-label="Find a collection"
            maxLength={256} value={query} data-search-input onChange={event => changeQuery(event.target.value)} />
        </label>
        <div className="gallery-sort" role="group" aria-label="Sort collections">
          {sorts.map(([key, label]) => (
            <button key={key} type="button" className="chip" aria-pressed={sort === key} onClick={() => changeSort(key)}>{label}</button>
          ))}
        </div>
        <Link href={otherView.size ? `/collections?${otherView}` : "/collections"} prefetch={false}
          className="chip" aria-current={listed ? "true" : undefined}>
          {listed ? "All collections" : "With listings"}
        </Link>
      </div>
      {slug && <Link href={`/items/${encodeURIComponent(slug)}`} className="text-link mb-4">Open {slug} →</Link>}
      {visible.length ? <div className="collection-catalog">
        {visible.map(({ card, name }, index) => (
          <CollectionTile key={card.gift_id} card={card} name={name} index={index} />
        ))}
      </div> : <div className="empty-state">
        <h2>No matching collections</h2>
        <button className="button button-sm mt-3" onClick={() => changeQuery("")}>Clear search</button>
      </div>}
    </section>
  );
}
