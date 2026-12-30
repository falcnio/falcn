import Link from "next/link";
import ItemCard from "@/components/ItemCard";
import DataState from "@/components/DataState";
import { batchGetItems, itemSummaryFromDetail, parseListParam } from "@/lib/api";
import { formatMoney, lowestByCurrency } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";

export const metadata = { title: "Batch lookup" };

const SLUG = /^[A-Za-z][A-Za-z0-9]*-[0-9]+$/;
const MAX = 500;

export default async function LookupPage({
  searchParams,
}: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const t = getDictionary("en");
  const sp = await searchParams;
  const raw = typeof sp.slugs === "string" ? sp.slugs : "";
  const requested = [...new Set(parseListParam(raw).filter((s) => SLUG.test(s)))].slice(0, MAX);
  const truncated = parseListParam(raw).length > MAX;
  const result = requested.length ? await batchGetItems(requested) : null;
  const missing =
    result?.ok ? result.data.entries.filter((e) => !e.item).map((e) => e.slug) : [];

  return (
    <div>
      <h1 className="fade-up mt-4 text-3xl font-extrabold tracking-tight">{t.lookup}</h1>
      <p className="hint mt-1 fade-up" style={{ "--i": 1 } as React.CSSProperties}>
        {t.lookupSubtitle}
      </p>
      <form action="/lookup" className="card mt-5 max-w-2xl fade-up" style={{ "--i": 2 } as React.CSSProperties}>
        <label htmlFor="lookup-slugs" className="field-label">{t.item} slugs</label>
        <textarea
          id="lookup-slugs"
          name="slugs"
          rows={5}
          className="textarea-input mono"
          placeholder={t.lookupPlaceholder}
          defaultValue={raw}
          maxLength={20000}
          data-search-input
        />
        <div className="mt-3 flex flex-wrap gap-2">
          <button type="submit" className="button button-primary">{t.lookupButton}</button>
          {raw ? <Link href="/lookup" className="button button-ghost">{t.clearFilters}</Link> : null}
        </div>
        {truncated ? (
          <p className="hint mt-2">Only the first {MAX} slugs were requested (API batch limit).</p>
        ) : null}
      </form>

      {requested.length && result && !result.ok ? (
        <div className="mt-5"><DataState status={result.status} /></div>
      ) : null}

      {result?.ok ? (
        <>
          <p className="mt-6 text-sm" style={{ color: "var(--muted)" }} aria-live="polite">
            <strong style={{ color: "var(--text)" }}>{result.data.found}</strong> {t.foundItems}
            {" · "}
            <strong style={{ color: "var(--text)" }}>{missing.length}</strong> {t.notFoundItems}
            {" · "}
            {result.data.requested} requested
          </p>
          {missing.length ? (
            <p className="mt-3 flex flex-wrap gap-1.5 items-center text-sm">
              <span className="font-semibold">{t.notFoundItems}:</span>
              {missing.map((slug) => (
                <span key={slug} className="chip mono">{slug}</span>
              ))}
            </p>
          ) : null}
          <div className="item-grid mt-5">
            {result.data.entries
              .filter((e) => e.item)
              .map((e, i) => (
                <div key={e.slug}>
                  <ItemCard
                    item={itemSummaryFromDetail(e.item as NonNullable<typeof e.item>)}
                    media={e.item?.media ?? undefined}
                    index={i}
                    compareLabels={{ add: t.compareAdd, remove: t.compareRemove, full: t.compareFull }}
                  />
                  {e.item && lowestByCurrency(e.item.listings).length ? (
                    <p className="hint mt-1 text-center">
                      {t.floors}: {lowestByCurrency(e.item.listings).map((m) => formatMoney(m)).join(" · ")}
                    </p>
                  ) : null}
                </div>
              ))}
          </div>
        </>
      ) : null}
    </div>
  );
}
