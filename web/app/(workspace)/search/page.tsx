import Link from "next/link";
import { cache, Suspense } from "react";
import SearchFilters, { type FilterValues } from "@/components/SearchFilters";
import ItemGrid from "@/components/ItemGrid";
import DataState from "@/components/DataState";
import { PageSkeleton } from "@/components/Skeleton";
import {
  getCollection,
  getCollectionAttributes,
  getCollectionGrid,
  parseListParam,
  searchItems,
  type SearchParams,
  type SearchSortField,
} from "@/lib/api";
import { FloorLink } from "@/components/LivePrice";
import { getDictionary } from "@/lib/i18n";
import { collectionName } from "@/lib/names";

export const metadata = { title: "Search gifts" };

type SP = Record<string, string | string[] | undefined>;

const SORTS: Record<string, { field: SearchSortField; dir: "asc" | "desc" }> = {
  "num:asc": { field: "num", dir: "asc" },
  "num:desc": { field: "num", dir: "desc" },
  "listing.price.stars:asc": { field: "listing.price.stars", dir: "asc" },
  "listing.price.stars:desc": { field: "listing.price.stars", dir: "desc" },
  "listing.price.gram:asc": { field: "listing.price.gram", dir: "asc" },
  "listing.price.gram:desc": { field: "listing.price.gram", dir: "desc" },
  "listing.price.usd:asc": { field: "listing.price.usd", dir: "asc" },
  "listing.price.usd:desc": { field: "listing.price.usd", dir: "desc" },
};

function intParam(v: string | string[] | undefined): number | undefined {
  const raw = Array.isArray(v) ? v[0] : v;
  if (!raw) return undefined;
  const n = Number(raw);
  return Number.isInteger(n) && n >= 0 && n <= 10_000_000 ? n : undefined;
}

function paramsToSearch(sp: SP): SearchParams {
  const sortRaw = typeof sp.sort === "string" ? sp.sort : "";
  const sort = SORTS[sortRaw];
  return {
    collection: parseListParam(sp.collection),
    model: parseListParam(sp.model),
    pattern: parseListParam(sp.pattern),
    backdrop: parseListParam(sp.backdrop),
    market: parseListParam(sp.market),
    listed: sp.listed === "true" ? true : sp.listed === "false" ? false : undefined,
    currency: sp.currency === "STARS" || sp.currency === "GRAM" ? sp.currency : undefined,
    numMin: intParam(sp.num_min),
    numMax: intParam(sp.num_max),
    sortField: sort?.field,
    sortDir: sort?.dir,
    cursor: typeof sp.cursor === "string" ? sp.cursor : undefined,
    limit: 60,
    // Global facet scans are opt-in; get useful results on the first read.
    facetsLimit: sp.counts === "true" ? 25 : 0,
  };
}

function withParams(sp: SP, mutate: (p: URLSearchParams) => void): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(sp)) {
    if (v !== undefined) p.set(k, Array.isArray(v) ? v.join(",") : v);
  }
  p.delete("cursor");
  p.delete("back");
  mutate(p);
  const qs = p.toString();
  return qs ? `/search?${qs}` : "/search";
}

// A range typed backwards means the same range. Swapping it in the URL values
// keeps the fields, chips and results in step.
function ordered(sp: SP): SP {
  const min = intParam(sp.num_min), max = intParam(sp.num_max);
  return min !== undefined && max !== undefined && min > max ? { ...sp, num_min: String(max), num_max: String(min) } : sp;
}

const collectionNames = cache(async () => {
  const grid = await getCollectionGrid(false);
  return new Map<string, string>(grid.ok ? grid.data.collections.map(c => [c.id, collectionName(c)]) : []);
});

// Cursors only run forwards, so the URL keeps the ones already passed. "-"
// stands for the first page.
const maxBack = 40;

function toggleValue(list: string[], value: string): string[] {
  return list.includes(value) ? list.filter((v) => v !== value) : [...list, value];
}

// Trait choices come from the chosen collection, read on the server.
async function Filters({ values }: { values: FilterValues }) {
  let traits = null;
  let title = "";
  if (values.collection && !values.collection.includes(",")) {
    const [result, collection] = await Promise.all([getCollectionAttributes(values.collection), getCollection(values.collection)]);
    // traitOptions lives in a client module, so shape on the client.
    if (result.ok) traits = result.data.attributes;
    if (collection.ok) title = collection.data.title || collection.data.slug_prefix || "";
  }
  return <SearchFilters initial={values} attributes={traits} />;
}

// Each chosen value is a link that removes just that value.
async function ActiveFilters({ sp, query }: { sp: SP; query: SearchParams }) {
  const names = query.collection?.length ? await collectionNames() : new Map<string, string>();
  const chips: { label: string; href: string }[] = [];
  for (const field of ["collection", "model", "pattern", "backdrop", "market"] as const) {
    for (const value of query[field] ?? []) {
      chips.push({ label: field === "collection" ? names.get(value) ?? value : value, href: withParams(sp, (p) => {
        const next = (query[field] ?? []).filter((v) => v !== value);
        if (next.length) p.set(field, next.join(","));
        else p.delete(field);
        if (field === "collection") for (const trait of ["model", "pattern", "backdrop"]) p.delete(trait);
      }) });
    }
  }
  const single = (label: string, key: string) => chips.push({ label, href: withParams(sp, (p) => p.delete(key)) });
  if (query.listed !== undefined) single(query.listed ? "For sale" : "Not listed", "listed");
  if (query.currency) single(query.currency, "currency");
  if (query.numMin !== undefined) single("From #" + query.numMin, "num_min");
  if (query.numMax !== undefined) single("To #" + query.numMax, "num_max");
  if (!chips.length) return null;
  return (
    <ul className="active-filters" aria-label="Active filters">
      {chips.map((chip) => (
        <li key={chip.href}>
          <Link href={chip.href} prefetch={false} scroll={false} className="chip chip-active" aria-label={"Remove " + chip.label}>
            {chip.label} <span aria-hidden="true">×</span>
          </Link>
        </li>
      ))}
    </ul>
  );
}

async function SearchResults({ sp, query }: { sp: SP; query: SearchParams }) {
  const t = getDictionary("en");
  const result = await searchItems(query);

  const facetLabels: Record<string, string> = {
    collection: t.collection,
    model: t.attributesModel,
    pattern: t.attributesPattern,
    backdrop: t.attributesBackdrop,
    market: "Market",
  };
  const selected: Record<string, string[]> = {
    collection: query.collection ?? [],
    model: query.model ?? [],
    pattern: query.pattern ?? [],
    backdrop: query.backdrop ?? [],
    market: query.market ?? [],
  };

  if (!result.ok) {
    return (
      <div><DataState status={result.status} />{query.facetsLimit !== 0 ? <Link href={withParams(sp, (p) => p.delete("counts"))} className="button mt-3">Search without facet counts →</Link> : null}</div>
    );
  }

  const nextCursor = result.data.next_cursor;
  const back = query.cursor ? parseListParam(sp.back) : [];
  const nextHref = nextCursor
    ? withParams(sp, (p) => {
        p.set("cursor", nextCursor);
        p.set("back", [...back, query.cursor ?? "-"].slice(-maxBack).join(","));
      })
    : null;
  const previous = back.at(-1);
  const previousHref = withParams(sp, (p) => {
    if (!previous || previous === "-") return;
    p.set("cursor", previous);
    p.set("back", back.slice(0, -1).join(","));
  });
  const names = result.data.facets.some((facet) => facet.field === "collection" && facet.values.length)
    ? await collectionNames()
    : new Map<string, string>();

  return (
    <>
      <p className="text-sm mb-4" style={{ color: "var(--muted)" }} aria-live="polite">
        <strong style={{ color: "var(--text)" }}>{result.data.total.toLocaleString("en-US")}</strong>{" "}
        {t.results} · {t.totalExact}
      </p>
      {result.data.items.length === 0 ? (
        <p className="card">{t.noItems}</p>
      ) : (
        <ItemGrid key={JSON.stringify(query)} initialItems={result.data.items} initialCursor={null} queryBase="" loadMoreLabel={t.loadMore} loadingLabel={t.loading} errorLabel={t.loadFailed} itemsLabel="" compareAddLabel={t.compareAdd} compareRemoveLabel={t.compareRemove} compareFullLabel={t.compareFull} />
      )}
      {query.facetsLimit === 0 ? (
        <p className="hint mt-6"><Link className="text-link" prefetch={false} scroll={false} href={withParams(sp, (p) => p.set("counts", "true"))}>Show attribute counts and floors →</Link></p>
      ) : (
        <details className="facet-insights" open>
          <summary>Counts and floors</summary>
      {result.data.facets.map((facet) => {
        if (!facet.values.length) return null;
        const label = facetLabels[facet.field] ?? facet.field;
        const active = selected[facet.field] ?? [];
        return (
          <section key={facet.field} aria-label={label} className="mt-6">
            <h3 className="text-sm font-bold mb-2">{label}</h3>
            <div className="flex flex-wrap gap-1.5">
              {facet.values.map((v) => {
                const isActive = active.includes(v.value);
                const href = withParams(sp, (p) => {
                  const next = toggleValue(active, v.value);
                  if (next.length) p.set(facet.field, next.join(","));
                  else p.delete(facet.field);
                  // Trait names belong to one collection.
                  if (facet.field === "collection") for (const trait of ["model", "pattern", "backdrop"]) p.delete(trait);
                });
                return (
                  <FloorLink
                    floors={v.floors}
                    label={t.observedFloor}
                    key={v.value}
                    href={href}
                    className={`chip fade-up ${isActive ? "chip-active" : ""}`}
                    aria-current={isActive ? "true" : undefined}
                  >
                    {(facet.field === "collection" && names.get(v.value)) || v.value} <span className="count">{v.count.toLocaleString("en-US")}</span>
                  </FloorLink>
                );
              })}
            </div>
          </section>
        );
      })}
        </details>
      )}
      <div className="mt-6 flex gap-2">
        {query.cursor ? (
          <Link href={previousHref} className="button">← {previous ? t.previousPage : "First page"}</Link>
        ) : null}
        {nextHref ? (
          <Link href={nextHref} className="button">{t.nextPage} →</Link>
        ) : null}
      </div>
    </>
  );
}

export default async function SearchPage({ searchParams }: { searchParams: Promise<SP> }) {
  const t = getDictionary("en");
  const sp = ordered(await searchParams);
  const query = paramsToSearch(sp);
  const sortValue = typeof sp.sort === "string" && SORTS[sp.sort] ? sp.sort : ":";
  const values: FilterValues = {
    collection: (query.collection ?? []).join(","),
    listed: query.listed === undefined ? "" : String(query.listed),
    currency: query.currency ?? "",
    sort: sortValue,
    num_min: query.numMin === undefined ? "" : String(query.numMin),
    num_max: query.numMax === undefined ? "" : String(query.numMax),
    counts: sp.counts === "true" ? "true" : "",
    model: query.model ?? [],
    pattern: query.pattern ?? [],
    backdrop: query.backdrop ?? [],
    market: query.market ?? [],
  };

  return (
    <div>
      <h1 className="mt-4 mb-5 text-3xl font-extrabold tracking-tight">{t.searchPage}</h1>
      <div className="search-layout">
        <Suspense fallback={<div className="search-filters hint" aria-busy="true">{t.loading}</div>}>
          <Filters values={values} />
        </Suspense>
        <div className="search-results">
          <Suspense fallback={null}>
            <ActiveFilters sp={sp} query={query} />
          </Suspense>
          {/* Keyed so a new search shows loading instead of the old results. */}
          <Suspense key={JSON.stringify(query)} fallback={<div aria-busy="true" aria-label={t.loading}><PageSkeleton wide /></div>}>
            <SearchResults sp={sp} query={query} />
          </Suspense>
        </div>
      </div>
    </div>
  );
}
