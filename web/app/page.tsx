import Link from "next/link";
import { Suspense } from "react";
import { PageSkeleton } from "@/components/Skeleton";
import { getCollections, getCoverage } from "@/lib/api";
import { formatMoney } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";

// The hero/search form is static and streams instantly; the catalog
// grid is a separate async section so a slow gateway (projection load
// on the same Postgres) shows skeletons for the grid only instead of
// blocking the whole page. Home fetches one lighter page (50) and
// pages with the existing cursor link.
async function CollectionsSection({
  query,
  cursor,
  withListings,
}: {
  query: string;
  cursor?: string;
  withListings: boolean;
}) {
  const t = getDictionary("en");
  const [first, coverage] = await Promise.all([
    getCollections(50, cursor),
    getCoverage(),
  ]);
  // Under projection load the 50-row floors attach can exceed the
  // gateway list budget; one lighter retry (same cursor) usually
  // lands inside it and keeps the catalog browsable.
  const result = first.ok ? first : await getCollections(10, cursor);
  const collections = result.ok ? result.data.collections : [];
  const needle = query.toLocaleLowerCase();
  const visible = collections.filter((collection) =>
    (!withListings || collection.listed_count > 0) &&
    [collection.title, collection.slug_prefix, collection.id].some((value) => value?.toLocaleLowerCase().includes(needle)))
    .sort((a, b) => b.listed_count - a.listed_count || (a.title ?? a.id).localeCompare(b.title ?? b.id));
  const itemSlug = /^[A-Za-z][A-Za-z0-9]*-[1-9][0-9]*$/.test(query) ? query : null;
  const more = new URLSearchParams();
  if (result.ok && result.data.next_cursor) more.set("cursor", result.data.next_cursor);
  if (query) more.set("q", query);
  if (withListings) more.set("listed", "true");

  return (
    <>
      {coverage.ok ? (
        <div className="stat-row fade-up" aria-label={t.coverage}>
          <div className="stat-tile">
            <div className="stat-value">{coverage.data.totals.collections.toLocaleString("en-US")}</div>
            <div className="stat-label">{t.collections}</div>
          </div>
          <div className="stat-tile">
            <div className="stat-value">{coverage.data.totals.known ?? "—"}</div>
            <div className="stat-label">{t.known}</div>
          </div>
          <div className="stat-tile">
            <div className="stat-value">
              {coverage.data.totals.coverage_ratio === null
                ? "—"
                : `${(coverage.data.totals.coverage_ratio * 100).toFixed(2)}%`}
            </div>
            <div className="stat-label">{t.ratio}</div>
          </div>
        </div>
      ) : null}

      {itemSlug ? (
        <Link href={`/items/${encodeURIComponent(itemSlug)}`} className="button button-primary mt-6 fade-up">
          {t.openItem}: {itemSlug} →
        </Link>
      ) : null}

      <div className="mt-10 mb-4 flex items-center justify-between gap-4">
        <h2 className="text-xl font-bold">
          {t.collections} <span className="opacity-50 font-semibold">{visible.length}</span>
        </h2>
        {query || withListings ? (
          <Link href="/" className="text-sm font-semibold hover:underline" style={{ color: "var(--accent)" }}>
            {t.clearFilters}
          </Link>
        ) : null}
      </div>

      {!result.ok ? (
        <p className="card mt-4">{t.unavailable}</p>
      ) : visible.length === 0 ? (
        <p className="card mt-4 opacity-80">{t.noCollections}</p>
      ) : (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {visible.map((collection, i) => {
            const title = collection.title || collection.id;
            return (
              <Link
                key={collection.id}
                href={`/collections/${encodeURIComponent(collection.id)}`}
                className="card collection-tile fade-up"
                style={{ "--i": Math.min(i, 11) } as React.CSSProperties}
              >
                <span className="tile-head">
                  <span className="tile-initial" aria-hidden>
                    {title.replace(/[^A-Za-z0-9]/g, "").slice(0, 2).toUpperCase() || "•"}
                  </span>
                  <span className="text-lg font-bold leading-tight">{title}</span>
                  <span className="tile-arrow" aria-hidden>→</span>
                </span>
                <span className="text-sm opacity-70">{collection.slug_prefix ?? "—"}</span>
                <span className="mt-1 text-sm font-semibold" style={{ color: collection.listed_count > 0 ? "var(--good)" : "var(--muted)" }}>
                  {collection.listed_count > 0
                    ? `${collection.listed_count.toLocaleString("en-US")} ${t.sampledListings.toLowerCase()}`
                    : t.noSampledListings}
                </span>
                {collection.floors.length ? (
                  <span className="mt-1 block text-sm opacity-80">
                    {t.observedFloor}: {collection.floors.map((floor) => formatMoney(floor.price)).join(" · ")}
                  </span>
                ) : null}
              </Link>
            );
          })}
        </div>
      )}
      {result.ok && result.data.next_cursor ? (
        <Link href={`/?${more}`} className="button mt-6">{t.moreCollections}</Link>
      ) : null}
    </>
  );
}

export default async function HomePage({ searchParams }: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const t = getDictionary("en");
  const params = await searchParams;
  const query = (typeof params.q === "string" ? params.q : "").trim().slice(0, 256);
  const cursor = typeof params.cursor === "string" ? params.cursor : undefined;
  const withListings = params.listed === "true";

  return (
    <div>
      <section className="hero fade-up">
        <p className="hero-eyebrow">Telegram collectibles</p>
        <h1>
          Find your next <span className="grad-text">gift</span>.
        </h1>
        <p className="mt-4 max-w-2xl text-lg" style={{ color: "var(--muted)" }}>{t.tagline}</p>
        <form action="/" className="mt-7 max-w-3xl space-y-3" role="search">
          <div className="flex gap-2">
            <label htmlFor="collection-search" className="sr-only">{t.search}</label>
            <input
              id="collection-search"
              name="q"
              defaultValue={query}
              placeholder={`${t.searchPlaceholder}  ( / )`}
              className="search-input"
              maxLength={256}
              type="search"
              data-search-input
            />
            <button className="button button-primary flex-none" type="submit">{t.search}</button>
          </div>
          <div className="flex flex-wrap items-center gap-4">
            <label className="inline-flex items-center gap-2 text-sm" style={{ color: "var(--muted)" }}>
              <input type="checkbox" name="listed" value="true" defaultChecked={withListings} />
              {t.withListings}
            </label>
            <Link href="/search" className="text-sm font-semibold hover:underline" style={{ color: "var(--accent)" }}>
              {t.searchPage} with filters →
            </Link>
            <Link href="/lookup" className="text-sm font-semibold hover:underline" style={{ color: "var(--accent)" }}>
              {t.lookup} →
            </Link>
          </div>
        </form>
      </section>

      <Suspense
        fallback={
          <div aria-busy="true" aria-label={t.loading}>
            <PageSkeleton />
          </div>
        }
      >
        <CollectionsSection query={query} cursor={cursor} withListings={withListings} />
      </Suspense>
    </div>
  );
}
