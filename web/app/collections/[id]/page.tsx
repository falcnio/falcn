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
      <div>
        <h1 className="text-2xl font-bold break-all">{id}</h1>
        <p className="mt-3 opacity-80">{t.unavailable}</p>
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

  const kinds = [
    { kind: "model" as const, label: t.attributesModel },
    { kind: "pattern" as const, label: t.attributesPattern },
    { kind: "backdrop" as const, label: t.attributesBackdrop },
  ];

  return (
    <div>
      <h1 className="text-2xl font-bold">{collection.data.title || collection.data.id}</h1>
      <p className="mt-2 text-sm opacity-80">
        {t.issued}: {collection.data.issued ?? "—"} / {collection.data.total ?? "—"} ·{" "}
        {t.listed}: {collection.data.listed_count ?? "—"}
        {collection.data.floors && collection.data.floors.length > 0 ? (
          <>
            {" · "}
            {t.observedFloor}:{" "}
            {collection.data.floors
              .map((f) => `${f.market} ${formatMoney(f.price)}`)
              .join(" · ")}
          </>
        ) : null}
      </p>

      <div className="mt-6 grid gap-6 lg:grid-cols-[260px_1fr]">
        <aside aria-label={t.filters} className="space-y-6">
          <div className="flex items-center justify-between">
            <h2 className="font-semibold">{t.filters}</h2>
            <Link href={base} className="text-sm underline">
              {t.clearFilters}
            </Link>
          </div>
          <Link
            href={listedHref(base, sp, true)}
            className="chip"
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
                  <section key={kind}>
                    <h3 className="text-sm font-semibold">{label}</h3>
                    <ul className="mt-2 space-y-1 text-sm">
                      {values.map((a) => (
                        <li key={a.name}>
                          <Link
                            href={toggleHref(base, sp, kind, a.name)}
                            className="underline-offset-2 hover:underline"
                            aria-current={active.includes(a.name) ? "true" : undefined}
                          >
                            <span className={active.includes(a.name) ? "font-bold" : undefined}>
                              {a.name}
                            </span>{" "}
                            <span className="opacity-60">
                              ({a.item_count ?? "—"}
                              {a.listed_count ? ` · ${a.listed_count} ${t.listed}` : ""})
                            </span>
                            {a.floors.length ? <span className="block text-xs opacity-60">
                              {a.floors.map((floor) => formatMoney(floor.price)).join(" · ")}
                            </span> : null}
                          </Link>
                        </li>
                      ))}
                    </ul>
                  </section>
                );
              })
            : null}
        </aside>

        <section aria-label={t.items}>
          {!items.ok ? (
            <p className="opacity-80">{t.unavailable}</p>
          ) : items.data.items.length === 0 ? (
            <p className="opacity-80">{t.noItems}</p>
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
            />
          )}
        </section>
      </div>
    </div>
  );
}
