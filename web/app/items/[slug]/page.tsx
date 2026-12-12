import Link from "next/link";
import { notFound } from "next/navigation";
import MediaViewer from "@/components/MediaViewer";
import { getItem } from "@/lib/api";
import { formatDateTime, formatMoney, formatPermille } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";

export const revalidate = 60;

function isHexColor(v: string): boolean {
  return /^#[0-9a-fA-F]{6}$/.test(v);
}

export default async function ItemPage({
  params,
}: {
  params: Promise<{ slug: string }>;
}) {
  const t = getDictionary("en");
  const { slug } = await params;
  const result = await getItem(slug);
  if (!result.ok && result.status === 404) notFound();
  if (!result.ok) {
    return (
      <div>
        <h1 className="text-2xl font-bold break-all">{slug}</h1>
        <p className="mt-3 opacity-80">{t.unavailable}</p>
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
          className="text-sm underline"
        >
          ← {item.collection.title || item.collection.id}
        </Link>
      ) : null}
      <h1 className="mt-2 text-2xl font-bold break-all">{item.slug}</h1>

      <div className="mt-6 grid items-start gap-6 lg:grid-cols-[380px_1fr]">
        <MediaViewer
          posterUrl={item.media?.poster_url}
          lottieUrl={item.media?.lottie_url}
          credit={item.media?.credit}
          title={item.slug}
          playLabel={t.playAnimation}
          stopLabel={t.stopAnimation}
        />

        <div className="space-y-6">
          <section className="card text-sm" aria-label={t.item}>
            <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-2">
              <dt className="opacity-70">{t.state}</dt>
              <dd>{item.state ?? "—"}</dd>
              <dt className="opacity-70">{t.owner}</dt>
              <dd>
                {item.owner?.kind ?? "—"}
                {item.owner?.wallet ? (
                  <span className="ml-2 font-mono text-xs break-all">{item.owner.wallet}</span>
                ) : null}
              </dd>
              <dt className="opacity-70">{t.nftAddress}</dt>
              <dd className="font-mono text-xs break-all">{item.nft_address ?? "—"}</dd>
              <dt className="opacity-70">{t.asOf}</dt>
              <dd>
                seq {item.seq ?? "—"} · checked {formatDateTime(item.checked_at) ?? "—"} ·
                updated {formatDateTime(item.updated_at) ?? "—"}
              </dd>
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
              <p className="mt-3">Offer min: {item.offer_min_stars} STARS</p>
            ) : null}
          </section>

          <section className="card" aria-label={t.attributes}>
            <h2 className="font-semibold">{t.attributes}</h2>
            <dl className="mt-3 space-y-3 text-sm">
              {attrs.map(({ label, detail }) => (
                <div key={label} className="flex flex-wrap items-baseline gap-x-3">
                  <dt className="w-20 opacity-70">{label}</dt>
                  <dd className="font-medium">{detail.name}</dd>
                  <dd className="opacity-70">
                    {detail.rarity?.tier ??
                      formatPermille(detail.rarity?.permille) ??
                      "—"}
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
              ))}
            </dl>
          </section>

          <section className="card" aria-label={t.listings}>
            <h2 className="font-semibold">{t.listings}</h2>
            {item.listings && item.listings.length ? (
              <ul className="mt-3 space-y-2 text-sm">
                {item.listings.map((l, i) => (
                  <li key={`${l.market}-${i}`} className="flex flex-wrap gap-x-3">
                    <span className="font-medium">{l.market}</span>
                    <span>{formatMoney(l.price)}</span>
                    <span className="opacity-60">
                      {formatDateTime(l.listed_at) ?? formatDateTime(l.price_changed_at) ?? ""}
                    </span>
                  </li>
                ))}
              </ul>
            ) : (
              <p className="mt-2 text-sm opacity-80">{t.noListings}</p>
            )}
          </section>
        </div>
      </div>
    </div>
  );
}
