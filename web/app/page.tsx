import Link from "next/link";
import { getCollections } from "@/lib/api";
import { formatMoney } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";

export default async function HomePage({ searchParams }: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const t = getDictionary("en");
  const params = await searchParams;
  const query = (typeof params.q === "string" ? params.q : "").trim().slice(0, 256);
  const cursor = typeof params.cursor === "string" ? params.cursor : undefined;
  const withListings = params.listed === "true";
  const result = await getCollections(200, cursor);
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
    <div>
      <section className="py-8 sm:py-14">
        <p className="text-xs font-semibold uppercase tracking-[0.2em] opacity-55">Telegram collectibles</p>
        <h1 className="mt-3 text-4xl font-bold tracking-tight sm:text-5xl">Find your next gift.</h1>
        <p className="mt-4 max-w-2xl text-lg opacity-70">{t.tagline}</p>
        <form action="/" className="mt-6 max-w-3xl space-y-3" role="search">
          <div className="flex gap-2">
            <label htmlFor="collection-search" className="sr-only">{t.search}</label>
            <input id="collection-search" name="q" defaultValue={query} placeholder={t.searchPlaceholder}
              className="search-input" maxLength={256} type="search" />
            <button className="button" type="submit">{t.search}</button>
          </div>
          <label className="inline-flex items-center gap-2 text-sm opacity-75">
            <input type="checkbox" name="listed" value="true" defaultChecked={withListings} />
            {t.withListings}
          </label>
        </form>
      </section>
      {itemSlug ? <Link href={`/items/${encodeURIComponent(itemSlug)}`} className="button mt-5">
        {t.openItem}: {itemSlug} →
      </Link> : null}
      <div className="mt-8 flex items-center justify-between gap-4">
        <h2 className="text-xl font-semibold">{t.collections} <span className="opacity-50">{visible.length}</span></h2>
        {query || withListings ? <Link href="/" className="text-sm underline">{t.clearFilters}</Link> : null}
      </div>
      {!result.ok ? <p className="mt-4">{t.unavailable}</p> : visible.length === 0 ?
        <p className="mt-4 opacity-70">{t.noCollections}</p> : (
          <div className="mt-4 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {visible.map((collection) => (
              <Link key={collection.id} href={`/collections/${encodeURIComponent(collection.id)}`} className="card block hover:border-blue-400">
                <span className="text-lg font-semibold">{collection.title || collection.id}</span>
                <span className="mt-1 block text-sm opacity-55">{collection.slug_prefix ?? "—"}</span>
                <span className="mt-5 block text-sm opacity-75">{collection.listed_count > 0
                  ? `${collection.listed_count.toLocaleString("en-US")} ${t.sampledListings.toLowerCase()}`
                  : t.noSampledListings}</span>
                {collection.floors.length ? <span className="mt-2 block text-sm">
                  {t.observedFloor}: {collection.floors.map((floor) => formatMoney(floor.price)).join(" · ")}
                </span> : null}
              </Link>
            ))}
          </div>
        )}
      {result.ok && result.data.next_cursor ? <Link href={`/?${more}`} className="button mt-6">{t.moreCollections}</Link> : null}
    </div>
  );
}
