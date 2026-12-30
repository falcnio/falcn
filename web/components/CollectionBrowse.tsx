"use client";

import { useEffect, useRef, useState, type MouseEvent } from "react";
import { useSearchParams } from "next/navigation";
import ItemGrid from "@/components/ItemGrid";
import DataState from "@/components/DataState";
import { PageSkeleton } from "@/components/Skeleton";
import { itemsQuery, collectionPageSize, collectionFilters, type ApiResult, type CollectionAttributes, type ItemPage, type TelegramPage } from "@/lib/api";
import { formatMoney } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";

function navigate(event: MouseEvent<HTMLAnchorElement>) {
  if (event.ctrlKey || event.metaKey || event.altKey || event.shiftKey || event.button !== 0) return;
  event.preventDefault();
  window.history.pushState(null, "", event.currentTarget.href);
}

export function CollectionFilters({ base, result }: { base: string; result: ApiResult<CollectionAttributes> }) {
  const t = getDictionary("en");
  const params = useSearchParams();
  const filters = collectionFilters(params);
  function toggle(kind: "model" | "pattern" | "backdrop", name: string) {
    const next = new URLSearchParams(params);
    const values = filters[kind];
    const selected = values.includes(name) ? values.filter(v => v !== name) : [...values, name];
    if (selected.length) next.set(kind, selected.join(","));
    else next.delete(kind);
    return next.size ? `${base}?${next}` : base;
  }
  function scope(telegram: boolean) {
    const next = new URLSearchParams(params);
    next.delete("market");
    next.delete("listed");
    if (telegram && !filters.market) next.set("market", "telegram");
    if (!telegram && (!filters.listed || filters.market)) next.set("listed", "true");
    return next.size ? `${base}?${next}` : base;
  }
  return <>
    <div className="flex items-center justify-between">
      <h2 className="font-semibold text-sm">{t.filters}</h2>
      <a href={base} onClick={navigate} className="hint hover:underline">Reset</a>
    </div>
    <div className="flex flex-wrap gap-1.5">
      <a href={scope(false)} onClick={navigate} className={filters.listed && !filters.market ? "chip chip-active" : "chip"} aria-current={filters.listed && !filters.market ? "true" : undefined}>{t.onlyListed}</a>
      <a href={scope(true)} onClick={navigate} className={filters.market ? "chip chip-active" : "chip"} aria-current={filters.market ? "true" : undefined}>Telegram resale</a>
    </div>
    {!result.ok ? <p className="hint">Attribute options couldn’t be loaded.</p> :
      (["model", "pattern", "backdrop"] as const).map(kind => {
        const values = result.data.attributes.filter(a => a.kind === kind);
        if (!values.length) return null;
        const label = { model: t.attributesModel, pattern: t.attributesPattern, backdrop: t.attributesBackdrop }[kind];
        return <section key={kind} aria-label={label}>
          <h3 className="text-sm font-semibold mb-3">{label}</h3>
          <div className="flex flex-wrap gap-1.5">{values.map(a => {
            const active = filters[kind].includes(a.name);
            return <a key={a.name} href={toggle(kind, a.name)} onClick={navigate}
              className={active ? "chip chip-active" : "chip"} aria-current={active ? "true" : undefined}
              title={a.floors.length ? `${t.observedFloor}: ${a.floors.map(f => formatMoney(f.price)).join(" · ")}` : undefined}>
              {a.name}<span className="count">{a.item_count ?? "—"}{a.listed_count ? ` · ${a.listed_count}` : ""}</span>
            </a>;
          })}</div>
        </section>;
      })}
  </>;
}

type Props = { id: string; initialQuery: string; initial: ApiResult<ItemPage> };

export function CollectionBrowse(props: Props) {
  const firstRender = useRef(true);
  useEffect(() => { firstRender.current = false; }, []);
  const filters = collectionFilters(useSearchParams());
  const query = itemsQuery(props.id, filters, collectionPageSize);
  // The page key isolates late responses, pagination and poster requests.
  return <Results key={query} {...props} initialQuery={firstRender.current ? props.initialQuery : ""} query={query} filters={filters} />;
}

function Results({ id, initial, initialQuery, query, filters }: Props & {
  query: string;
  filters: ReturnType<typeof collectionFilters>;
}) {
  const t = getDictionary("en");
  const [page, setPage] = useState<ApiResult<ItemPage> | null>(query === initialQuery ? initial : null);
  const [needsFetch] = useState(query !== initialQuery);
  const [verified, setVerified] = useState<TelegramPage | null>(null);
  const [checking, setChecking] = useState(false);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const check = filters.listed !== false && (!!filters.listed || filters.model.length + filters.pattern.length + filters.backdrop.length > 0);

  useEffect(() => {
    const controller = new AbortController();
    const signal = controller.signal;
    if (needsFetch) {
      void fetch(`/backend/v1/items?${query}`, { signal, cache: "no-store" }).then(async response => {
        const result: ApiResult<ItemPage> = response.ok ? { ok: true, data: await response.json() } : { ok: false, status: response.status };
        if (!signal.aborted) setPage(result);
      }).catch(() => { if (!signal.aborted) setPage({ ok: false, status: 0 }); });
    }
    return () => controller.abort();
  }, [query, needsFetch]);

  useEffect(() => {
    if (!check && !attempt) return;
    const controller = new AbortController();
    const { model, pattern, backdrop } = filters;
    setChecking(true);
    setFailed(false);
    void fetch("/backend/v1/items:refreshTelegram", {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ collection: id, model, pattern, backdrop, limit: collectionPageSize }),
      signal: controller.signal,
    }).then(async response => {
      if (!response.ok) throw new Error("Telegram unavailable");
      const data: TelegramPage = await response.json();
      if (!controller.signal.aborted) setVerified(data);
    }).catch(() => { if (!controller.signal.aborted) setFailed(true); })
      .finally(() => { if (!controller.signal.aborted) setChecking(false); });
    return () => controller.abort();
  }, [id, query, check, attempt]);

  const firstPage = filters.market && verified;
  const visible = firstPage ? { ok: true as const, data: { items: firstPage.items, next_cursor: null } } : page;
  return <>
    <div className="mb-3 flex flex-wrap gap-2 items-center">
      <p className="hint" role="status">{checking ? "Checking Telegram resale…" :
        failed ? "Telegram check unavailable. Showing previous observations." :
        verified ? `Telegram resale checked ${new Date(verified.observed_at).toLocaleTimeString()} · ${verified.items.length} matches on first page` :
        "Saved observations"}</p>
      {filters.listed !== false && <button type="button" className="chip" disabled={checking} onClick={() => setAttempt(n => n + 1)}>Check Telegram</button>}
    </div>
    {verified && !filters.market && verified.items.length > 0 && <details className="mb-3">
      <summary className="hint cursor-pointer">View checked Telegram listings</summary>
      {verified.items.map(item => <a key={item.slug} href={`/items/${encodeURIComponent(item.slug)}`} className="block text-sm py-1">
        {item.slug} · {item.offers?.map(o => [o.price, o.price_2].filter(p => p !== undefined).map(formatMoney).join(" · "))}
      </a>)}
    </details>}
    {firstPage && firstPage.has_more && <p className="hint mb-3">Showing the first Telegram page. <button type="button" className="text-link" onClick={() => setVerified(null)}>Browse saved listings</button></p>}
    {!visible ? <PageSkeleton /> : !visible.ok ? <DataState status={visible.status} /> :
      !visible.data.items.length ? <div className="empty-state"><h2>{firstPage ? "No matching Telegram listings" : "No saved matches"}</h2></div> :
      <ItemGrid key={firstPage ? firstPage.observed_at : query} initialItems={visible.data.items} initialCursor={visible.data.next_cursor}
        checkedItems={verified?.items}
        queryBase={query} loadMoreLabel={t.loadMore} loadingLabel={t.loading} errorLabel={t.loadFailed}
        itemsLabel={t.items.toLowerCase()} compareAddLabel={t.compareAdd} compareRemoveLabel={t.compareRemove} compareFullLabel={t.compareFull} />}
  </>;
}
