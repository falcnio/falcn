import Link from "next/link";
import { notFound } from "next/navigation";
import { Suspense } from "react";
import AddressLine from "@/components/AddressLine";
import DataState from "@/components/DataState";
import { ItemBackLink } from "@/components/ListMemory";
import MediaViewer from "@/components/MediaViewer";
import {
  getItem,
  getItemHistory,
  getItemMedia,
  type FreshnessField,
} from "@/lib/api";
import { formatAgeMs, formatDateTime, formatMoney, formatPermille } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";
import { friendlyAddress } from "@/lib/ton";
import { collectionName } from "@/lib/names";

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
    "item.custody_changed": "Held in Telegram",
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
    item.flags?.hosted ? "Hosted" : null,
    item.flags?.crafted ? "Crafted" : null,
    item.flags?.burned ? "Burned" : null,
    item.flags?.has_theme ? "Has theme" : null,
  ].filter((f): f is string => Boolean(f));
  const states: Record<string, string> = { on_chain: "On the TON blockchain", in_telegram: "In Telegram" };
  const nftAddress = friendlyAddress(item.nft_address);
  const ownerAddress = friendlyAddress(item.owner?.wallet, false) ?? item.owner?.wallet;
  const listings = item.listings ?? [];

  return (
    <div>
      {item.collection ? (
        <ItemBackLink href={`/collections/${encodeURIComponent(item.collection.id)}`} name={collectionName(item.collection)} />
      ) : null}

      <div className="item-layout">
        <div className="item-art fade-up" style={{ "--i": 1 } as React.CSSProperties}>
          <Suspense fallback={<div className="skeleton aspect-square rounded-xl" />}><ItemMediaPanel item={item} /></Suspense>
        </div>

        <div className="item-info">
          <header className="fade-up" style={{ "--i": 1 } as React.CSSProperties}>
            <h1 className="text-3xl font-extrabold tracking-tight break-all">{item.collection ? collectionName(item.collection) : item.slug} <span className="item-number">#{item.num}</span></h1>
            <p className="item-tags">
              <span className="chip mono">{item.slug}</span>
              {item.state ? <span className="chip">{states[item.state] ?? item.state}</span> : null}
              {activeFlags.map((flag) => <span key={flag} className="chip">{flag}</span>)}
              <FreshnessBadge freshness={item.freshness} />
            </p>
          </header>

          <section className="price-panel fade-up" aria-label={t.listings} style={{ "--i": 2 } as React.CSSProperties}>
            {listings.length ? listings.map((l, i) => (
              <div key={`${l.market}-${i}`} className="price-row">
                <div>
                  <p className="price-label">For sale on <span className="capitalize">{l.market}</span></p>
                  <p className="price-value">{formatMoney(l.price)}</p>
                </div>
                <div className="price-meta">
                  <FreshnessBadge freshness={l.freshness} />
                  {l.is_stale && l.freshness?.state !== "stale" ? <span className="fresh-badge fresh-stale">{t.stale}</span> : null}
                  <span>Listed {formatDateTime(l.listed_at) ?? formatDateTime(l.price_changed_at) ?? "—"}</span>
                </div>
              </div>
            )) : <p className="price-label">{t.noListings}</p>}
            {item.offer_min_stars ? <p className="price-label">Offers from {item.offer_min_stars} STARS</p> : null}
          </section>

          <section className="fade-up" aria-label={t.attributes} style={{ "--i": 3 } as React.CSSProperties}>
            <dl className="trait-cards">
              {attrs.map(({ label, detail }) => (
                <div key={label} className="trait-card">
                  <dt>{label}</dt>
                  <dd className="trait-name">{detail.name}</dd>
                  <dd className="trait-rarity">{detail.rarity?.tier ?? formatPermille(detail.rarity?.permille) ?? "—"}</dd>
                  {detail.colors ? (
                    <dd className="trait-swatches">
                      {Object.entries(detail.colors).filter(([, v]) => isHexColor(v)).map(([name, v]) => (
                        <span key={name} title={`${name} ${v}`} style={{ backgroundColor: v }} />
                      ))}
                    </dd>
                  ) : null}
                  {typeof detail.rarity?.permille === "number" ? (
                    <dd className="rarity-bar" aria-hidden>
                      <div className="rarity-fill" style={{ width: `${Math.max(0, Math.min(100, detail.rarity.permille / 10))}%` }} />
                    </dd>
                  ) : null}
                </div>
              ))}
            </dl>
          </section>

          <section className="card fade-up text-sm" aria-label={t.item} style={{ "--i": 4 } as React.CSSProperties}>
            <h2 className="font-bold mb-3">Details</h2>
            <dl className="detail-grid">
              <dt>{t.owner}</dt>
              <dd>
                {ownerAddress ? <AddressLine address={ownerAddress} /> : item.owner?.kind === "hidden" ? t.notDisclosed : item.owner?.kind ?? "—"}
              </dd>
              <dt>{t.nftAddress}</dt>
              <dd>{nftAddress ? <AddressLine address={nftAddress} /> : <span className="mono break-all">{item.nft_address ?? "—"}</span>}</dd>
              <dt>{t.lastChecked}</dt>
              <dd>{formatDateTime(item.checked_at) ?? "—"}</dd>
              <dt>{t.updated}</dt>
              <dd>{formatDateTime(item.updated_at) ?? "—"}</dd>
            </dl>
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
