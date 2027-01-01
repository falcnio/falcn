import { notFound } from "next/navigation";
import { cache, Suspense } from "react";
import { CollectionBrowse, CollectionFilters } from "@/components/CollectionBrowse";
import DataState from "@/components/DataState";
import { RememberedLink } from "@/components/ListMemory";
import { PageSkeleton } from "@/components/Skeleton";
import { getCollection, getCollectionAttributes, getItems, itemsQuery, collectionFilters, collectionPageSize } from "@/lib/api";
import { formatMoney } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";
import { collectionName } from "@/lib/names";

type SearchParams = Record<string, string | string[] | undefined>;
const readCollection = cache(getCollection);

export async function generateMetadata({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  const collection = await readCollection(id);
  return { title: collection.ok ? collectionName(collection.data) : id };
}

async function CollectionHeader({ id, result }: { id: string; result: ReturnType<typeof getCollection> }) {
  const t = getDictionary("en");
  const collection = await result;
  if (!collection.ok && collection.status === 404) notFound();
  if (!collection.ok) return <div className="mt-4"><h1 className="text-2xl mb-4">{id}</h1><DataState status={collection.status} /></div>;
  const title = collectionName(collection.data);
  const { issued, total, listed_count, floors, gift_id } = collection.data;
  const stats = [
    ...floors.map((f) => ({ label: `Lowest price · ${f.price.currency === "STARS" ? "Stars" : f.price.currency}`, value: formatMoney(f.price), accent: true })),
    { label: t.sampledListings, value: listed_count?.toLocaleString("en-US") ?? "—", accent: false },
    { label: t.issued, value: issued?.toLocaleString("en-US") ?? "—", accent: false },
    { label: "Total supply", value: total?.toLocaleString("en-US") ?? "—", accent: false },
  ];
  return <header className="collection-hero fade-up">
    <div className="collection-title">
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img src={`/api/v1/media/gifts/${encodeURIComponent(gift_id)}/image`} alt="" width={88} height={88} />
      <div><h1>{title}</h1>{collection.data.slug_prefix ? <span className="chip mono">{collection.data.slug_prefix}</span> : null}</div>
    </div>
    <dl className="hero-stats">{stats.map(({ label, value, accent }) => <div key={label} data-accent={accent}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>
    {issued === null ? <p className="hint">Issued supply has not been reported for this collection. Coverage is unavailable until that denominator is known.</p> : null}
  </header>;
}

async function Sidebar({base, result, collection}: {base: string; result: ReturnType<typeof getCollectionAttributes>; collection: ReturnType<typeof getCollection>}) {
  const found = await collection;
  return <CollectionFilters base={base} title={found.ok ? found.data.title || found.data.slug_prefix || "" : ""} result={await result} />;
}

async function Grid({id, query, result}: {id: string; query: string; result: ReturnType<typeof getItems>}) {
  return <CollectionBrowse id={id} initialQuery={query} initial={await result} />;
}

export default async function CollectionPage({ params, searchParams }: { params: Promise<{ id: string }>; searchParams: Promise<SearchParams> }) {
  const t = getDictionary("en");
  const { id } = await params;
  const sp = await searchParams;
  const base = `/collections/${encodeURIComponent(id)}`;
  const paramsFromURL = new URLSearchParams();
  for (const [key, value] of Object.entries(sp)) {
    if (value !== undefined) paramsFromURL.set(key, Array.isArray(value) ? value.join(',') : value);
  }
  const filters = collectionFilters(paramsFromURL);
  // Independent public API reads start together and stream separately.
  const collection = readCollection(id);
  const attributes = getCollectionAttributes(id);
  const items = getItems(id, filters, collectionPageSize);
  const queryBase = itemsQuery(id, filters, collectionPageSize);
  return <div><link rel="preconnect" href="https://nft.fragment.com" crossOrigin="anonymous" /><RememberedLink href="/collections" className="breadcrumb">← {t.collections}</RememberedLink>
    <Suspense fallback={<div className="skeleton skeleton-title mt-5" />}><CollectionHeader id={id} result={collection} /></Suspense>
    <div className="collection-layout">
      <aside aria-label={t.filters} className="search-filters">
        <Suspense fallback={<div className="skeleton skeleton-row" />}><Sidebar base={base} result={attributes} collection={collection} /></Suspense>
      </aside>
      <section aria-label={t.items} className="search-results">
        <Suspense fallback={<PageSkeleton />}><Grid id={id} query={queryBase} result={items} /></Suspense>
      </section>
    </div>
  </div>;
}
