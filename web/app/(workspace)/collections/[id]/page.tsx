import Link from "next/link";
import { notFound } from "next/navigation";
import { cache, Suspense } from "react";
import { CollectionBrowse, CollectionFilters } from "@/components/CollectionBrowse";
import DataState from "@/components/DataState";
import { PageSkeleton } from "@/components/Skeleton";
import { getCollection, getCollectionAttributes, getItems, itemsQuery, collectionFilters, collectionPageSize } from "@/lib/api";
import { formatMoney } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";

type SearchParams = Record<string, string | string[] | undefined>;
const readCollection = cache(getCollection);

export async function generateMetadata({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  const collection = await readCollection(id);
  return { title: collection.ok ? collection.data.title || collection.data.id : id };
}

async function CollectionHeader({ id, result }: { id: string; result: ReturnType<typeof getCollection> }) {
  const t = getDictionary("en");
  const collection = await result;
  if (!collection.ok && collection.status === 404) notFound();
  if (!collection.ok) return <div className="mt-4"><h1 className="text-2xl mb-4">{id}</h1><DataState status={collection.status} /></div>;
  const title = collection.data.title || collection.data.id;
  return <header className="fade-up mt-5"><div className="flex flex-wrap items-center gap-3"><span className="tile-initial" aria-hidden>{title.replace(/[^A-Za-z0-9]/g, "").slice(0, 2).toUpperCase() || "•"}</span><h1 className="text-3xl font-semibold tracking-tight">{title}</h1>{collection.data.slug_prefix ? <span className="chip mono">{collection.data.slug_prefix}</span> : null}</div>
    <div className="stat-row">{[{ label: t.issued, value: collection.data.issued }, { label: "Total supply", value: collection.data.total }, { label: t.sampledListings, value: collection.data.listed_count }].map(({ label, value }) => <div className="stat-tile" key={label}><div className="stat-value">{value === null ? "—" : value.toLocaleString("en-US")}</div><div className="stat-label">{label}</div></div>)}{collection.data.floors.length ? <div className="stat-tile"><div className="stat-value" style={{ fontSize: "1rem" }}>{collection.data.floors.map((f) => formatMoney(f.price)).join(" · ")}</div><div className="stat-label">{t.observedFloor}</div></div> : null}</div>
    {collection.data.issued === null ? <p className="hint mt-3">Issued supply has not been reported for this collection. Coverage is unavailable until that denominator is known.</p> : null}
  </header>;
}

async function Sidebar({base, result}: {base: string; result: ReturnType<typeof getCollectionAttributes>}) {
  return <CollectionFilters base={base} result={await result} />;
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
  return <div><link rel="preconnect" href="https://nft.fragment.com" crossOrigin="anonymous" /><Link href="/collections" className="breadcrumb">← {t.collections}</Link>
    <Suspense fallback={<div className="skeleton skeleton-title mt-5" />}><CollectionHeader id={id} result={collection} /></Suspense>
    <div className="mt-8 grid gap-6 lg:grid-cols-[230px_1fr]">
      <aside aria-label={t.filters} className="space-y-6 self-start">
        <Suspense fallback={<div className="skeleton skeleton-row" />}><Sidebar base={base} result={attributes} /></Suspense>
      </aside>
      <section aria-label={t.items}>
        <Suspense fallback={<PageSkeleton />}><Grid id={id} query={queryBase} result={items} /></Suspense>
      </section>
    </div>
  </div>;
}
