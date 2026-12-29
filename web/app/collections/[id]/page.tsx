import Link from "next/link";
import { notFound } from "next/navigation";
import ItemGrid from "@/components/ItemGrid";
import {
  getCollection,
  getCollectionAttributes,
  getItems,
  itemsQuery,
  parseListParam,
  resolveMedia,
  type ItemFilters,
  type MediaHotlink,
} from "@/lib/api";
import { formatMoney } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";

export const revalidate = 60;

type SearchParams = Record<string, string | string[] | undefined>;

function toggleHref(
  base: string,
  current: SearchParams,
  kind: "model" | "pattern" | "backdrop",
  value: string,
): string {
  const params = new URLSearchParams();
  for (const [k, v] of Object.entries(current)) {
    if (v !== undefined) params.set(k, Array.isArray(v) ? v.join(",") : v);
  }
  const list = parseListParam(params.get(kind) ?? undefined);
  const next = list.includes(value)
    ? list.filter((v) => v !== value)
    : [...list, value];
  if (next.length) params.set(kind, next.join(","));
  else params.delete(kind);
  const qs = params.toString();
  return qs ? `${base}?${qs}` : base;
}

function listedHref(base: string, current: SearchParams, listed: boolean): string {
  const params = new URLSearchParams();
  for (const [k, v] of Object.entries(current)) {
    if (v !== undefined) params.set(k, Array.isArray(v) ? v.join(",") : v);
  }
  if (params.get("listed") === String(listed)) params.delete("listed");
  else params.set("listed", String(listed));
  const qs = params.toString();
  return qs ? `${base}?${qs}` : base;
}

export default async function CollectionPage({
  params,
  searchParams,
}: {
  params: Promise<{ id: string }>;
  searchParams: Promise<SearchParams>;
}) {
  const t = getDictionary("en");
  const { id } = await params;
  const sp = await searchParams;
  const base = `/collections/${encodeURIComponent(id)}`;

  const filters: ItemFilters = {
    model: parseListParam(sp.model),
    pattern: parseListParam(sp.pattern),
    backdrop: parseListParam(sp.backdrop),
    listed: sp.listed === "true" ? true : sp.listed === "false" ? false : undefined,
  };

  const collection = await getCollection(id);
  if (!collection.ok && collection.status === 404) notFound();
  if (!collection.ok) {
    return (
      <div className="fade-up">
        <Link href="/" className="breadcrumb">← {t.collections}</Link>
        <h1 className="mt-3 text-2xl font-bold break-all">{id}</h1>
        <p className="card mt-4">{t.unavailable}</p>
      </div>
    );
  }

  const [attributes, items] = await Promise.all([
    getCollectionAttributes(id),
    getItems(id, filters, 100),
  ]);
  const posters = items.ok && items.data.items.length
    ? await resolveMedia(items.data.items.map((item) => item.slug)) : null;
  const media: Record<string, MediaHotlink> = {};
  if (posters?.ok) for (const entry of posters.data.entries) {
    if (entry.media) media[entry.slug] = entry.media;
  }
  const queryBase = itemsQuery(id, filters, 100);
  const title = collection.data.title || collection.data.id;

  const kinds = [
    { kind: "model" as const, label: t.attributesModel },
    { kind: "pattern" as const, label: t.attributesPattern },
    { kind: "backdrop" as const, label: t.attributesBackdrop },
  ];

  return (
    <div>
      <Link href="/" className="breadcrumb fade-up">← {t.collections}</Link>
      <header className="fade-up mt-3" style={{ "--i": 1 } as React.CSSProperties}>
        <div className="flex flex-wrap items-center gap-3">
          <span className="tile-initial" style={{ width: "3rem", height: "3rem", fontSize: "1.05rem" }} aria-hidden>
            {title.replace(/[^A-Za-z0-9]/g, "").slice(0, 2).toUpperCase() || "•"}
          </span>
          <h1 className="text-3xl font-extrabold tracking-tight">{title}</h1>
          {collection.data.slug_prefix ? (
            <span className="chip mono">{collection.data.slug_prefix}</span>
          ) : null}
        </div>
        <div className="stat-row">
          <div className="stat-tile">
            <div className="stat-value">{collection.data.issued ?? "—"}</div>
            <div className="stat-label">{t.issued}</div>
          </div>
          <div className="stat-tile">
            <div className="stat-value">{collection.data.total ?? "—"}</div>
            <div className="stat-label">Total supply</div>
          </div>
          <div className="stat-tile">
            <div className="stat-value">{collection.data.listed_count ?? "—"}</div>
            <div className="stat-label">{t.listed}</div>
          </div>
          {collection.data.floors?.length ? (
            <div className="stat-tile">
              <div className="stat-value" style={{ fontSize: "1.05rem", paddingTop: "0.35rem" }}>
                {collection.data.floors.map((f) => formatMoney(f.price)).join(" · ")}
              </div>
              <div className="stat-label">{t.observedFloor}</div>
            </div>
          ) : null}
        </div>
        {collection.data.issued === null ? (
          <p className="hint mt-2">Issued supply is unavailable for this collection — shown as unavailable, never estimated.</p>
        ) : null}
      </header>

      <div className="mt-8 grid gap-6 lg:grid-cols-[280px_1fr]">
        <aside aria-label={t.filters} className="space-y-6 lg:sticky lg:top-24 self-start">
          <div className="flex items-center justify-between">
            <h2 className="font-bold">{t.filters}</h2>
            <Link href={base} className="text-sm font-semibold hover:underline" style={{ color: "var(--accent)" }}>
              {t.clearFilters}
            </Link>
          </div>
          <Link
            href={listedHref(base, sp, true)}
            className={`chip ${filters.listed === true ? "chip-active" : ""}`}
            aria-pressed={filters.listed === true}
          >
            {t.onlyListed}
          </Link>
          {attributes.ok
            ? kinds.map(({ kind, label }) => {
                const values = attributes.data.attributes.filter((a) => a.kind === kind);
                if (!values.length) return null;
                const active = filters[kind] ?? [];
                return (
                  <section key={kind} aria-label={label}>
                    <h3 className="text-sm font-bold mb-2">{label}</h3>
                    <div className="flex flex-wrap gap-1.5">
                      {values.map((a) => (
                        <Link
                          key={a.name}
                          href={toggleHref(base, sp, kind, a.name)}
                          className={`chip ${active.includes(a.name) ? "chip-active" : ""}`}
                          aria-current={active.includes(a.name) ? "true" : undefined}
                          title={a.floors.length ? `${t.observedFloor}: ${a.floors.map((floor) => formatMoney(floor.price)).join(" · ")}` : undefined}
                        >
                          {a.name}
                          <span className="count">
                            {a.item_count ?? "—"}
                            {a.listed_count ? ` · ${a.listed_count}` : ""}
                          </span>
                        </Link>
                      ))}
                    </div>
                  </section>
                );
              })
            : null}
        </aside>

        <section aria-label={t.items}>
          {!items.ok ? (
            <p className="card">{t.unavailable}</p>
          ) : items.data.items.length === 0 ? (
            <p className="card">{t.noItems}</p>
          ) : (
            <ItemGrid
              key={queryBase}
              initialItems={items.data.items}
              initialCursor={items.data.next_cursor ?? null}
              initialMedia={media}
              queryBase={queryBase}
              loadMoreLabel={t.loadMore}
              loadingLabel={t.loading}
              errorLabel={t.loadFailed}
              itemsLabel={t.items.toLowerCase()}
              compareAddLabel={t.compareAdd}
              compareRemoveLabel={t.compareRemove}
              compareFullLabel={t.compareFull}
            />
          )}
        </section>
      </div>
    </div>
  );
}
