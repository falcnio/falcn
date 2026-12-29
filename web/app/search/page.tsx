import Link from "next/link";
import ItemCard from "@/components/ItemCard";
import {
  getCollections,
  parseListParam,
  resolveMedia,
  searchItems,
  type MediaHotlink,
  type SearchParams,
  type SearchSortField,
} from "@/lib/api";
import { formatMoney } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";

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
  };
}

function withParams(sp: SP, mutate: (p: URLSearchParams) => void): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(sp)) {
    if (v !== undefined) p.set(k, Array.isArray(v) ? v.join(",") : v);
  }
  p.delete("cursor");
  mutate(p);
  const qs = p.toString();
  return qs ? `/search?${qs}` : "/search";
}

function toggleValue(list: string[], value: string): string[] {
  return list.includes(value) ? list.filter((v) => v !== value) : [...list, value];
}

export default async function SearchPage({ searchParams }: { searchParams: Promise<SP> }) {
  const t = getDictionary("en");
  const sp = await searchParams;
  const query = paramsToSearch(sp);
  const sortValue =
    typeof sp.sort === "string" && SORTS[sp.sort]
      ? sp.sort
      : `${query.sortField ?? ""}:${query.sortDir ?? ""}`;

  const [result, collections] = await Promise.all([searchItems(query), getCollections(200)]);
  const media: Record<string, MediaHotlink> = {};
  if (result.ok && result.data.items.length) {
    const posters = await resolveMedia(result.data.items.map((i) => i.slug));
    if (posters.ok) {
      for (const e of posters.data.entries) if (e.media) media[e.slug] = e.media;
    }
  }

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

  const nextHref =
    result.ok && result.data.next_cursor
      ? withParams(sp, (p) => p.set("cursor", result.data.next_cursor as string))
      : null;

  return (
    <div>
      <h1 className="fade-up mt-4 text-3xl font-extrabold tracking-tight">{t.searchPage}</h1>
      <p className="hint mt-1 fade-up" style={{ "--i": 1 } as React.CSSProperties}>
        {t.searchSubtitle}
      </p>

      <div className="mt-6 grid items-start gap-6 lg:grid-cols-[280px_1fr]">
        <aside aria-label={t.filters} className="space-y-6 lg:sticky lg:top-24 self-start">
          <form action="/search" className="card space-y-4 fade-up" aria-label={t.filters} style={{ "--i": 1 } as React.CSSProperties}>
            {/* preserve facet toggles chosen via links */}
            {(["model", "pattern", "backdrop", "market"] as const).map((f) =>
              selected[f].length ? (
                <input key={f} type="hidden" name={f} value={selected[f].join(",")} />
              ) : null,
            )}
            <div>
              <label htmlFor="search-collection" className="field-label">{t.collection}</label>
              <select id="search-collection" name="collection" className="select-input" defaultValue={selected.collection[0] ?? ""}>
                <option value="">{t.all}</option>
                {collections.ok
                  ? collections.data.collections.map((c) => (
                      <option key={c.id} value={c.id}>
                        {c.title || c.id}
                      </option>
                    ))
                  : null}
              </select>
            </div>
            <div>
              <label htmlFor="search-listed" className="field-label">{t.listed}</label>
              <select id="search-listed" name="listed" className="select-input" defaultValue={query.listed === undefined ? "" : String(query.listed)}>
                <option value="">{t.all}</option>
                <option value="true">{t.onlyListed}</option>
                <option value="false">Not listed</option>
              </select>
            </div>
            <div>
              <label htmlFor="search-currency" className="field-label">{t.currency}</label>
              <select id="search-currency" name="currency" className="select-input" defaultValue={query.currency ?? ""}>
                <option value="">{t.all}</option>
                <option value="STARS">STARS</option>
                <option value="GRAM">GRAM</option>
              </select>
            </div>
            <div>
              <label htmlFor="search-sort" className="field-label">{t.sort}</label>
              <select id="search-sort" name="sort" className="select-input" defaultValue={sortValue}>
                <option value=":">{t.sortDefault}</option>
                <option value="num:asc">{t.sortNumAsc}</option>
                <option value="num:desc">{t.sortNumDesc}</option>
                <option value="listing.price.stars:asc">{t.sortPriceAsc} (STARS)</option>
                <option value="listing.price.stars:desc">{t.sortPriceDesc} (STARS)</option>
                <option value="listing.price.gram:asc">{t.sortPriceAsc} (GRAM)</option>
                <option value="listing.price.gram:desc">{t.sortPriceDesc} (GRAM)</option>
                <option value="listing.price.usd:asc">{t.sortPriceAsc} (USD)</option>
                <option value="listing.price.usd:desc">{t.sortPriceDesc} (USD)</option>
              </select>
            </div>
            <div className="grid grid-cols-2 gap-2">
              <div>
                <label htmlFor="search-num-min" className="field-label">{t.numMin}</label>
                <input id="search-num-min" name="num_min" type="number" min={0} className="text-input" defaultValue={query.numMin ?? ""} />
              </div>
              <div>
                <label htmlFor="search-num-max" className="field-label">{t.numMax}</label>
                <input id="search-num-max" name="num_max" type="number" min={0} className="text-input" defaultValue={query.numMax ?? ""} />
              </div>
            </div>
            <div className="flex gap-2">
              <button type="submit" className="button button-primary flex-1">{t.search}</button>
              <Link href="/search" className="button button-ghost">{t.clearFilters}</Link>
            </div>
          </form>

          {result.ok
            ? result.data.facets.map((facet) => {
                if (!facet.values.length) return null;
                const label = facetLabels[facet.field] ?? facet.field;
                const active = selected[facet.field] ?? [];
                return (
                  <section key={facet.field} aria-label={label}>
                    <h3 className="text-sm font-bold mb-2">{label}</h3>
                    <div className="flex flex-wrap gap-1.5">
                      {facet.values.map((v) => {
                        const isActive = active.includes(v.value);
                        const href = withParams(sp, (p) => {
                          const next = toggleValue(active, v.value);
                          if (next.length) p.set(facet.field, next.join(","));
                          else p.delete(facet.field);
                        });
                        return (
                          <Link
                            key={v.value}
                            href={href}
                            className={`chip ${isActive ? "chip-active" : ""}`}
                            aria-current={isActive ? "true" : undefined}
                            title={v.floors.length ? `${t.observedFloor}: ${v.floors.map((f) => formatMoney(f.price)).join(" · ")}` : undefined}
                          >
                            {v.value} <span className="count">{v.count.toLocaleString("en-US")}</span>
                          </Link>
                        );
                      })}
                    </div>
                  </section>
                );
              })
            : null}
        </aside>

        <section aria-label={t.searchPage}>
          {!result.ok ? (
            <p className="card">{t.unavailable}</p>
          ) : (
            <>
              <p className="text-sm mb-4" style={{ color: "var(--muted)" }} aria-live="polite">
                <strong style={{ color: "var(--text)" }}>{result.data.total.toLocaleString("en-US")}</strong>{" "}
                {t.results} · {t.totalExact}
              </p>
              {result.data.items.length === 0 ? (
                <p className="card">{t.noItems}</p>
              ) : (
                <div className="item-grid">
                  {result.data.items.map((item, i) => (
                    <ItemCard
                      key={item.slug}
                      item={item}
                      media={media[item.slug]}
                      index={i}
                      compareLabels={{ add: t.compareAdd, remove: t.compareRemove, full: t.compareFull }}
                    />
                  ))}
                </div>
              )}
              <div className="mt-6 flex gap-2">
                {query.cursor ? (
                  <Link href={withParams(sp, () => {})} className="button">← {t.previousPage}</Link>
                ) : null}
                {nextHref ? (
                  <Link href={nextHref} className="button">{t.nextPage} →</Link>
                ) : null}
              </div>
            </>
          )}
        </section>
      </div>
    </div>
  );
}
