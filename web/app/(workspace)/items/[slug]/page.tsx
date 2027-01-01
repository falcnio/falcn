import Link from "next/link";
import { notFound } from "next/navigation";
import { Suspense } from "react";
import { FreshnessBadge, LiveListings } from "@/components/LiveListings";
import AddressLine from "@/components/AddressLine";
import ChainHistory, { ChainWallet } from "@/components/ChainHistory";
import DataState from "@/components/DataState";
import { History, Wallet } from "@/components/FragmentHistory";
import { ItemBackLink } from "@/components/ListMemory";
import MediaViewer from "@/components/MediaViewer";
import {
  getItem,
  getItemFragment,
  getItemHistory,
  getItemMedia,
  getItemOwnership,
} from "@/lib/api";
import { formatDateTime, formatMoney, formatPermille } from "@/lib/format";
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
            <LiveListings slug={item.slug} listings={listings} />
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

          <Suspense fallback={<section className="card"><h2 className="font-semibold">On the blockchain</h2><div className="skeleton skeleton-row mt-4" /></section>}><OnChain slug={item.slug} onChain={Boolean(item.nft_address)} /></Suspense>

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

// Who holds the NFT and how it got there, from the TON blockchain. Fragment adds
// its sale price, and stands in when the chain cannot be read. Only a gift seen
// on chain is asked for, so others never cause a read.
async function OnChain({ slug, onChain }: { slug: string; onChain: boolean }) {
  // Fragment first: the chain history takes its prices from the stored page.
  const fragment = onChain ? await getItemFragment(slug) : null;
  const chain = onChain ? await getItemOwnership(slug) : null;
  const gift = fragment?.ok ? fragment.data : null;
  const ownership = chain?.ok ? chain.data : null;
  const source = `https://fragment.com/gift/${encodeURIComponent(slug.toLowerCase())}`;
  const minted = ownership ? ownership.minted_at : gift?.minted_at;
  const market = ownership?.holder?.kind === "sale" || ownership?.holder?.kind === "auction";
  return (
    <>
      <section className="card fade-up text-sm" aria-label="On the blockchain">
        <h2 className="font-bold mb-3">On the blockchain</h2>
        {!onChain ? (
          <p className="opacity-70">This gift has not been seen on the TON blockchain, so there is no on-chain history.</p>
        ) : !ownership && !gift ? (
          <p className="opacity-70">On-chain history is unavailable right now.</p>
        ) : (
          <dl className="detail-grid">
            <dt>Held by</dt>
            <dd>
              {ownership?.holder ? <ChainWallet account={ownership.holder} /> : !ownership && gift?.owner ? <Wallet wallet={gift.owner} /> : "—"}
              {ownership?.holder?.kind === "telegram" ? <span className="block mt-1 text-xs opacity-60">The gift is kept in Telegram.</span> : null}
              {market ? <span className="block mt-1 text-xs opacity-60">A marketplace’s contract holds it while it is for sale.</span> : null}
              {!ownership ? <span className="block mt-1 text-xs opacity-60">While listed on a marketplace, this is its sale contract.</span> : null}
            </dd>
            {ownership?.seller ? (
              <>
                <dt>Listed by</dt>
                <dd><ChainWallet account={ownership.seller} /></dd>
              </>
            ) : null}
            <dt>Minted</dt>
            <dd>{formatDateTime(minted) ?? "—"}</dd>
            {gift?.sale_price ? (
              <>
                <dt>Last sale on Fragment</dt>
                <dd>{formatMoney(gift.sale_price)}{gift.purchased_at ? ` · ${formatDateTime(gift.purchased_at)}` : ""}</dd>
              </>
            ) : null}
            <dt>{ownership ? "Read from the blockchain" : "Read from Fragment"}</dt>
            <dd>
              {formatDateTime(ownership ? ownership.observed_at : gift?.observed_at)}
              {gift ? <> · <a className="underline" href={source} target="_blank" rel="noreferrer">Open on Fragment ↗</a></> : null}
              {ownership?.stored ? <span className="block mt-1 text-xs opacity-60">The blockchain could not be read just now; this is what was read then.</span> : null}
              {!ownership && gift?.stored ? <span className="block mt-1 text-xs opacity-60">Fragment could not be read just now; this is what was read then.</span> : null}
            </dd>
          </dl>
        )}
      </section>
      {ownership ? <ChainHistory ownership={ownership} /> : gift ? <History title="Ownership history" headings={["Change", "New holder"]} entries={gift.ownership} more={gift.more_ownership} source={source} /> : null}
    </>
  );
}

async function ItemHistory({ slug, historyCursor }: { slug: string; historyCursor?: string }) {
  const t = getDictionary("en");
  const history = await getItemHistory(slug, historyCursor);
  // Past transfers read from the chain have their own table above.
  const events = history.ok ? history.data.events.filter((event) => (event.payload as { basis?: string }).basis !== "history") : [];
  return (
          <section className="card fade-up" aria-label={t.history} style={{ "--i": 5 } as React.CSSProperties}>
            <h2 className="font-bold">{t.history}</h2>
            {!history.ok ? (
              <p className="mt-3 text-sm opacity-70">{t.historyUnavailable}</p>
            ) : events.length === 0 ? (
              <p className="mt-3 text-sm opacity-70">{t.noHistory}</p>
            ) : (
              <ol className="timeline">
                {events.map((event) => (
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
