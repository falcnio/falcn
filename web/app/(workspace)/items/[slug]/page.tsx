import Link from "next/link";
import { notFound } from "next/navigation";
import { Suspense } from "react";
import DataState from "@/components/DataState";
import MediaViewer from "@/components/MediaViewer";
import {
  getItem,
  getItemHistory,
  getItemMedia,
  type FreshnessField,
} from "@/lib/api";
import { formatAgeMs, formatDateTime, formatMoney, formatPermille } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";

export const revalidate = 60;

export async function generateMetadata({ params }: { params: Promise<{ slug: string }> }) {
  return { title: (await params).slug };
}

function isHexColor(v: string): boolean {
  return /^#[0-9a-fA-F]{6}$/.test(v);
}

function activityLabel(type: string): string {
  const labels: Record<string, string> = {
    "item.minted": "Item observed",
    "item.owner_changed": "Ownership observation",
    "listing.created": "Listing observed",
    "listing.price_changed": "Price changed",
    "listing.removed": "Listing removed",
    "sale.completed": "Sale recorded",
  };
  return labels[type] ?? type.replaceAll(".", " ").replaceAll("_", " ");
}

function FreshnessBadge({ freshness }: { freshness?: FreshnessField }) {
  const t = getDictionary("en");
  if (!freshness?.state) return null;
  const labels: Record<string, string> = {
    fresh: t.freshnessFresh,
    delayed: t.freshnessDelayed,
    stale: t.freshnessStale,
    unavailable: t.freshnessUnavailable,
  };
  const age = formatAgeMs(freshness.age_ms);
  return (
    <span className={`fresh-badge fresh-${freshness.state}`}>
      {labels[freshness.state] ?? freshness.state}
      {age ? <span className="opacity-75">· {age} old</span> : null}
    </span>
  );
}

export default async function ItemPage({
  params,
  searchParams,
}: {
  params: Promise<{ slug: string }>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const t = getDictionary("en");
  const { slug } = await params;
  const sp = await searchParams;
  const historyCursor = typeof sp.history_cursor === "string" ? sp.history_cursor : undefined;
  const result = await getItem(slug);
  if (!result.ok && result.status === 404) notFound();
  if (!result.ok) {
    return (
      <div className="fade-up">
        <h1 className="text-2xl font-bold break-all">{slug}</h1>
        <div className="mt-4"><DataState status={result.status} /></div>
      </div>
    );
  }

  const item = result.data;
  const attrs = [
    { label: t.attributesModel, detail: item.attributes.model },
    { label: t.attributesPattern, detail: item.attributes.pattern },
    { label: t.attributesBackdrop, detail: item.attributes.backdrop },
  ];
  const activeFlags = [
    item.flags?.on_chain ? "on-chain" : null,
    item.flags?.hosted ? "hosted" : null,
    item.flags?.crafted ? "crafted" : null,
    item.flags?.burned ? "burned" : null,
    item.flags?.has_theme ? "has-theme" : null,
  ].filter((f): f is string => Boolean(f));

  return (
    <div>
      {item.collection ? (
        <Link
          href={`/collections/${encodeURIComponent(item.collection.id)}`}
          className="breadcrumb fade-up"
        >
          ← {item.collection.title || item.collection.id}
        </Link>
      ) : null}
      <div className="fade-up mt-2 flex flex-wrap items-center gap-3" style={{ "--i": 1 } as React.CSSProperties}>
        <h1 className="text-3xl font-extrabold tracking-tight break-all">{item.slug}</h1>
        <FreshnessBadge freshness={item.freshness} />
        {item.is_stale ? <span className="fresh-badge fresh-stale">{t.stale}</span> : null}
      </div>
      {item.collection?.slug_prefix ? (
        <p className="hint mt-1">
          #{item.num} · {item.collection.slug_prefix}
        </p>
      ) : null}

      <div className="mt-6 grid items-start gap-6 lg:grid-cols-[380px_1fr]">
        <div className="fade-up lg:sticky lg:top-24" style={{ "--i": 2 } as React.CSSProperties}>
          <Suspense fallback={<div className="skeleton aspect-square rounded-xl" />}><ItemMediaPanel item={item} /></Suspense>
        </div>

        <div className="space-y-6">
          <section className="card fade-up text-sm" aria-label={t.item} style={{ "--i": 2 } as React.CSSProperties}>
            <dl className="detail-grid">
              <dt>{t.state}</dt>
              <dd>
                <span className="chip">{item.state ?? "—"}</span>
              </dd>
              <dt>{t.owner}</dt>
              <dd>
                {item.owner?.kind === "hidden" ? t.notDisclosed : item.owner?.kind ?? "—"}
                {item.owner?.wallet ? (
                  <span className="mono ml-2 break-all">{item.owner.wallet}</span>
                ) : null}
              </dd>
              <dt>{t.nftAddress}</dt>
              <dd className="mono break-all">{item.nft_address ?? "—"}</dd>
              <dt>{t.lastChecked}</dt>
              <dd>{formatDateTime(item.checked_at) ?? "—"}</dd>
              <dt>{t.updated}</dt>
              <dd>{formatDateTime(item.updated_at) ?? "—"}</dd>
            </dl>
            {activeFlags.length ? (
              <p className="mt-3 flex flex-wrap gap-2">
                {activeFlags.map((f) => (
                  <span key={f} className="chip">
                    {f}
                  </span>
                ))}
              </p>
            ) : null}
            {item.offer_min_stars ? (
              <p className="mt-3 font-semibold">Offer min: {item.offer_min_stars} STARS</p>
            ) : null}
          </section>

          <section className="card fade-up" aria-label={t.attributes} style={{ "--i": 3 } as React.CSSProperties}>
            <h2 className="font-bold">{t.attributes}</h2>
            <dl className="mt-3 space-y-4 text-sm">
              {attrs.map(({ label, detail }) => (
                <div key={label}>
                  <div className="flex flex-wrap items-baseline gap-x-3">
                    <dt className="w-20 opacity-70 font-semibold">{label}</dt>
                    <dd className="font-semibold">{detail.name}</dd>
                    <dd className="opacity-75">
                      {detail.rarity?.tier ?? formatPermille(detail.rarity?.permille) ?? "—"}
                    </dd>
                    {detail.colors
                      ? Object.entries(detail.colors)
                          .filter(([, v]) => isHexColor(v))
                          .map(([name, v]) => (
                            <span
                              key={name}
                              title={`${name} ${v}`}
                              className="inline-block h-4 w-4 rounded-full border border-current/30"
                              style={{ backgroundColor: v }}
                            />
                          ))
                        : null}
                  </div>
                  {typeof detail.rarity?.permille === "number" ? (
                    <div className="rarity-bar ml-24" aria-hidden>
                      <div
                        className="rarity-fill"
                        style={{ width: `${Math.max(0, Math.min(100, detail.rarity.permille / 10))}%` }}
                      />
                    </div>
                  ) : null}
                </div>
              ))}
            </dl>
          </section>

          <section className="card fade-up" aria-label={t.listings} style={{ "--i": 4 } as React.CSSProperties}>
            <h2 className="font-bold">{t.listings}</h2>
            {item.listings && item.listings.length ? (
              <ul className="mt-3 space-y-2 text-sm">
                {item.listings.map((l, i) => (
                  <li key={`${l.market}-${i}`} className="flex flex-wrap items-center gap-x-3 gap-y-1">
                    <span className="font-semibold">{l.market}</span>
                    <span className="mono font-medium">{formatMoney(l.price)}</span>
                    <span className="opacity-60">
                      {formatDateTime(l.listed_at) ?? formatDateTime(l.price_changed_at) ?? ""}
                    </span>
                    <FreshnessBadge freshness={l.freshness} />
                    {l.is_stale ? <span className="fresh-badge fresh-stale">{t.stale}</span> : null}
                  </li>
                ))}
              </ul>
            ) : (
              <p className="mt-2 text-sm opacity-80">{t.noListings}</p>
            )}
          </section>

          <Suspense fallback={<section className="card"><h2 className="font-semibold">Recorded activity</h2><div className="skeleton skeleton-row mt-4" /></section>}><ItemHistory slug={slug} historyCursor={historyCursor} /></Suspense>
        </div>
      </div>
    </div>
  );
}

async function ItemMediaPanel({ item }: { item: import("@/lib/api").ItemDetailExt }) {
  const t = getDictionary("en");
  const fallback = item.media ? null : await getItemMedia(item.slug);
  const media = item.media ?? (fallback?.ok ? fallback.data : null);
  if (!media) return <div className="empty-state"><p>A preview is not available for this item yet.</p></div>;
  return <MediaViewer posterUrl={media.poster_url} lottieUrl={media.lottie_url} credit={media.credit} title={item.slug} playLabel={t.playAnimation} stopLabel={t.stopAnimation} />;
}

async function ItemHistory({ slug, historyCursor }: { slug: string; historyCursor?: string }) {
  const t = getDictionary("en");
  const history = await getItemHistory(slug, historyCursor);
  return (
          <section className="card fade-up" aria-label={t.history} style={{ "--i": 5 } as React.CSSProperties}>
            <h2 className="font-bold">{t.history}</h2>
            {!history.ok ? (
              <p className="mt-3 text-sm opacity-70">{t.historyUnavailable}</p>
            ) : history.data.events.length === 0 ? (
              <p className="mt-3 text-sm opacity-70">{t.noHistory}</p>
            ) : (
              <ol className="timeline">
                {history.data.events.map((event) => (
                  <li key={event.event_id}>
                    <p className="font-semibold">{activityLabel(event.event_type)}</p>
                    <time dateTime={event.event_time} className="mt-0.5 block text-xs opacity-60">
                      {formatDateTime(event.event_time)} · {event.source} · #{event.seq}
                    </time>
                  </li>
                ))}
              </ol>
            )}
            {history.ok ? (
              <div className="mt-4 flex flex-wrap gap-2">
                {historyCursor ? (
                  <Link href={`/items/${encodeURIComponent(slug)}`} className="button button-sm">
                    ← {t.backToLatest}
                  </Link>
                ) : null}
                {history.data.next_cursor ? (
                  <Link
                    href={`/items/${encodeURIComponent(slug)}?history_cursor=${encodeURIComponent(history.data.next_cursor)}`}
                    className="button button-sm"
                  >
                    {t.olderActivity} →
                  </Link>
                ) : null}
              </div>
            ) : null}
          </section>
  );
}
