import Link from "next/link";
import {
  batchGetItems,
  parseListParam,
  resolveMedia,
  type MediaHotlink,
} from "@/lib/api";
import { formatDateTime, formatMoney, formatPermille, lowestByCurrency } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";
import { collectionName } from "@/lib/names";

export const metadata = { title: "Compare gifts" };

const SLUG = /^[A-Za-z][A-Za-z0-9]*-[0-9]+$/;

export default async function ComparePage({
  searchParams,
}: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const t = getDictionary("en");
  const sp = await searchParams;
  const all = parseListParam(sp.slugs).filter((s) => SLUG.test(s));
  const slugs = [...new Set(all)].slice(0, 4);
  const truncated = all.length > 4;
  const result = slugs.length ? await batchGetItems(slugs) : null;
  const found = result?.ok ? result.data.entries.filter((e) => e.item) : [];
  const missing = result?.ok ? result.data.entries.filter((e) => !e.item).map((e) => e.slug) : [];

  const media: Record<string, MediaHotlink> = {};
  if (found.length) {
    for (const e of found) {
      if (e.item?.media) media[e.slug] = e.item.media;
    }
    const need = found.filter((e) => !media[e.slug]).map((e) => e.slug);
    if (need.length) {
      const posters = await resolveMedia(need);
      if (posters.ok) {
        for (const e of posters.data.entries) if (e.media) media[e.slug] = e.media;
      }
    }
  }

  return (
    <div>
      <h1 className="fade-up mt-4 text-3xl font-extrabold tracking-tight">{t.compareTitle}</h1>
      <p className="hint mt-1 fade-up" style={{ "--i": 1 } as React.CSSProperties}>
        {t.compareEmpty} Slugs are case-sensitive.
      </p>
      <form action="/compare" className="mt-5 flex max-w-xl gap-2 fade-up" style={{ "--i": 2 } as React.CSSProperties} role="search">
        <label htmlFor="compare-slugs" className="sr-only">{t.compare}</label>
        <input
          id="compare-slugs"
          name="slugs"
          className="search-input mono"
          placeholder="ChillFlame-28811, SakuraFlower-42"
          defaultValue={slugs.join(", ")}
          maxLength={512}
          data-search-input
        />
        <button type="submit" className="button button-primary flex-none">{t.compare}</button>
      </form>
      {truncated ? <p className="hint mt-2">Only the first 4 items are compared (plan §19.1 limit).</p> : null}

      {slugs.length === 0 ? (
        <p className="card mt-5 fade-up">{t.compareEmpty}</p>
      ) : result && !result.ok ? (
        <p className="card mt-5">{t.unavailable}</p>
      ) : (
        <>
          {missing.length ? (
            <p className="mt-5 flex flex-wrap items-center gap-1.5 text-sm">
              <span className="font-semibold">{t.notFoundItems}:</span>
              {missing.map((slug) => (
                <span key={slug} className="chip mono">{slug}</span>
              ))}
            </p>
          ) : null}
          <div className="mt-5 grid gap-4 md:grid-cols-2 xl:grid-cols-4">
            {found.map((e, i) => {
              const item = e.item as NonNullable<typeof e.item>;
              const m = media[e.slug];
              const attr = (d: { name: string; rarity?: { tier?: string | null; permille?: number | null } }) =>
                `${d.name}${d.rarity?.tier ? ` · ${d.rarity.tier}` : formatPermille(d.rarity?.permille) ? ` · ${formatPermille(d.rarity?.permille)}` : ""}`;
              return (
                <article
                  key={e.slug}
                  className="card fade-up"
                  style={{ "--i": Math.min(i, 5) } as React.CSSProperties}
                  aria-label={item.slug}
                >
                  <div className="gift-poster rounded-xl mb-3" style={{ borderRadius: "0.8rem" }}>
                    {m?.poster_url ? (
                      // eslint-disable-next-line @next/next/no-img-element
                      <img src={m.poster_url} alt={item.slug} loading="lazy" decoding="async" />
                    ) : (
                      <span className="gift-num">#{item.num}</span>
                    )}
                  </div>
                  <h2 className="font-extrabold break-all">
                    <Link href={`/items/${encodeURIComponent(item.slug)}`} className="row-link">
                      {item.slug}
                    </Link>
                  </h2>
                  <p className="hint mt-0.5">
                    {item.collection ? collectionName(item.collection) : "—"} · #{item.num}
                  </p>
                  <dl className="detail-grid mt-4" style={{ gridTemplateColumns: "max-content 1fr" }}>
                    <dt>{t.attributesModel}</dt>
                    <dd>{attr(item.attributes.model)}</dd>
                    <dt>{t.attributesPattern}</dt>
                    <dd>{attr(item.attributes.pattern)}</dd>
                    <dt>{t.attributesBackdrop}</dt>
                    <dd>{attr(item.attributes.backdrop)}</dd>
                    <dt>{t.state}</dt>
                    <dd>{item.state ?? "—"}</dd>
                    <dt>{t.owner}</dt>
                    <dd>{item.owner?.kind ?? "—"}</dd>
                    <dt>{t.listings}</dt>
                    <dd>{item.listings?.length ?? 0}</dd>
                    <dt>{t.floors}</dt>
                    <dd className="mono">
                      {lowestByCurrency(item.listings).length
                        ? lowestByCurrency(item.listings).map((x) => formatMoney(x)).join(" · ")
                        : "—"}
                    </dd>
                    <dt>{t.updated}</dt>
                    <dd>{formatDateTime(item.updated_at) ?? "—"}</dd>
                  </dl>
                </article>
              );
            })}
          </div>
        </>
      )}
    </div>
  );
}
