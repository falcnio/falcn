import Link from "next/link";
import { notFound } from "next/navigation";
import { Suspense } from "react";
import ItemGrid from "@/components/ItemGrid";
import DataState from "@/components/DataState";
import { PageSkeleton } from "@/components/Skeleton";
import { getCollection, getCollectionAttributes, getItems, itemsQuery, parseListParam, type ItemFilters } from "@/lib/api";
import { formatMoney } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";

type SearchParams = Record<string, string | string[] | undefined>;

function filterHref(base: string, current: SearchParams, field: string, value: string) {
  const params = new URLSearchParams();
  for (const [key, item] of Object.entries(current)) if (item !== undefined) params.set(key, Array.isArray(item) ? item.join(",") : item);
  const list = parseListParam(params.get(field) ?? undefined);
  const next = list.includes(value) ? list.filter((item) => item !== value) : [...list, value];
  if (next.length) params.set(field, next.join(",")); else params.delete(field);
  return params.size ? `${base}?${params}` : base;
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

async function AttributeFilters({ base, sp, filters, result }: { base: string; sp: SearchParams; filters: ItemFilters; result: ReturnType<typeof getCollectionAttributes> }) {
  const t = getDictionary("en");
  const attributes = await result;
  if (!attributes.ok) return <p className="hint">Attribute options couldn’t be loaded. You can still browse the items or retry this view.</p>;
  return <>{[{ kind: "model" as const, label: t.attributesModel }, { kind: "pattern" as const, label: t.attributesPattern }, { kind: "backdrop" as const, label: t.attributesBackdrop }].map(({ kind, label }) => {
    const values = attributes.data.attributes.filter((a) => a.kind === kind);
    if (!values.length) return null;
    const active = filters[kind] ?? [];
    return <section key={kind} aria-label={label}><h3 className="text-sm font-semibold mb-3">{label}</h3><div className="flex flex-wrap gap-1.5">{values.map((a) => <Link key={a.name} prefetch={false} href={filterHref(base, sp, kind, a.name)} className={`chip ${active.includes(a.name) ? "chip-active" : ""}`} aria-current={active.includes(a.name) ? "true" : undefined} title={a.floors.length ? `${t.observedFloor}: ${a.floors.map((floor) => formatMoney(floor.price)).join(" · ")}` : undefined}>{a.name}<span className="count">{a.item_count ?? "—"}{a.listed_count ? ` · ${a.listed_count}` : ""}</span></Link>)}</div></section>;
  })}</>;
}

async function CollectionItems({ result, queryBase, base }: { result: ReturnType<typeof getItems>; queryBase: string; base: string }) {
  const t = getDictionary("en");
  const items = await result;
  if (!items.ok) return <DataState status={items.status} />;
  if (!items.data.items.length) return <div className="empty-state"><h2>No gifts in this view yet</h2><p>{t.noItems} This collection may still be waiting for item data.</p><Link href={base} className="button button-sm mt-4">Clear filters</Link></div>;
  return <ItemGrid key={queryBase} initialItems={items.data.items} initialCursor={items.data.next_cursor ?? null} queryBase={queryBase} loadMoreLabel={t.loadMore} loadingLabel={t.loading} errorLabel={t.loadFailed} itemsLabel={t.items.toLowerCase()} compareAddLabel={t.compareAdd} compareRemoveLabel={t.compareRemove} compareFullLabel={t.compareFull} />;
}

export default async function CollectionPage({ params, searchParams }: { params: Promise<{ id: string }>; searchParams: Promise<SearchParams> }) {
  const t = getDictionary("en");
  const { id } = await params;
  const sp = await searchParams;
  const base = `/collections/${encodeURIComponent(id)}`;
  const filters: ItemFilters = { model: parseListParam(sp.model), pattern: parseListParam(sp.pattern), backdrop: parseListParam(sp.backdrop), listed: sp.listed === "true" ? true : sp.listed === "false" ? false : undefined };
  // Independent public API reads start together and stream separately.
  const collection = getCollection(id);
  const attributes = getCollectionAttributes(id);
  const items = getItems(id, filters, 60);
  const queryBase = itemsQuery(id, filters, 60);
  return <div><link rel="preconnect" href="https://nft.fragment.com" crossOrigin="anonymous" /><Link href="/collections" className="breadcrumb">← {t.collections}</Link>
    <Suspense fallback={<div className="skeleton skeleton-title mt-5" />}><CollectionHeader id={id} result={collection} /></Suspense>
    <div className="mt-8 grid gap-6 lg:grid-cols-[230px_1fr]"><aside aria-label={t.filters} className="space-y-6 self-start"><div className="flex items-center justify-between"><h2 className="font-semibold text-sm">{t.filters}</h2><Link href={base} prefetch={false} className="hint hover:underline">Reset</Link></div><Link href={filterHref(base, sp, "listed", "true")} prefetch={false} className={`chip ${filters.listed === true ? "chip-active" : ""}`} aria-current={filters.listed === true ? "true" : undefined}>{t.onlyListed}</Link><Suspense fallback={<div className="skeleton skeleton-row" />}><AttributeFilters base={base} sp={sp} filters={filters} result={attributes} /></Suspense></aside>
    <section aria-label={t.items}><Suspense fallback={<PageSkeleton />}><CollectionItems result={items} queryBase={queryBase} base={base} /></Suspense></section></div>
  </div>;
}
