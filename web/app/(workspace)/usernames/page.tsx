import Link from "next/link";
import { getName, getNames, type NameDetail } from "@/lib/api";
import { formatDateTime, formatMoney, shortenMiddle } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";
import { nameDisplay, stateBadgeClass } from "@/components/NameDetailView";

export const revalidate = 60;
export const metadata = { title: "Usernames" };

const STATES = ["", "for_sale", "owned", "auction", "available", "assigned"] as const;

function NameRow({ item }: { item: NameDetail }) {
  return (
    <tr>
      <td>
        <Link href={`/usernames/${encodeURIComponent(item.value)}`} className="row-link">
          {nameDisplay("username", item.value)}
        </Link>
      </td>
      <td>
        <span className={stateBadgeClass(item.state)}>{item.state}</span>
      </td>
      <td className="mono">{item.price ? formatMoney(item.price) : "—"}</td>
      <td className="mono opacity-75" title={item.owner_wallet ?? undefined}>
        {item.owner_wallet ? shortenMiddle(item.owner_wallet) : "—"}
      </td>
      <td className="text-xs opacity-65">{formatDateTime(item.updated_at) ?? "—"}</td>
    </tr>
  );
}

export default async function UsernamesPage({
  searchParams,
}: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const t = getDictionary("en");
  const sp = await searchParams;
  const rawQuery = (typeof sp.q === "string" ? sp.q : "").trim().replace(/^@/, "").toLowerCase();
  const state = typeof sp.state === "string" && STATES.includes(sp.state as (typeof STATES)[number]) ? sp.state : "";
  const cursor = typeof sp.cursor === "string" ? sp.cursor : undefined;

  const [lookup, list] = await Promise.all([rawQuery ? getName("username", rawQuery) : Promise.resolve(null), getNames("username", { state: state || undefined, limit: 50, cursor })]);

  const stateLabels: Record<string, string> = {
    "": t.all,
    for_sale: t.forSale,
    owned: t.owned,
    auction: t.auction,
    available: t.available,
    assigned: t.assigned,
  };

  const nextHref = list.ok && list.data.next_cursor
    ? `/usernames?${new URLSearchParams({ ...(state ? { state } : {}), cursor: list.data.next_cursor }).toString()}`
    : null;

  return (
    <div>
      <h1 className="fade-up mt-4 text-3xl font-extrabold tracking-tight">{t.usernames}</h1>
      <p className="hint mt-1 fade-up" style={{ "--i": 1 } as React.CSSProperties}>
        Fragment @usernames from projected on-chain records. Open any row for full detail.
      </p>
      <form action="/usernames" className="fade-up mt-5 flex max-w-xl gap-2" role="search" style={{ "--i": 2 } as React.CSSProperties}>
        <label htmlFor="username-search" className="sr-only">{t.search}</label>
        <input
          id="username-search"
          name="q"
          defaultValue={rawQuery}
          placeholder={`${t.usernamePlaceholder}  ( / )`}
          className="search-input"
          type="search"
          data-search-input
        />
        <button className="button button-primary flex-none" type="submit">{t.search}</button>
      </form>

      {lookup ? (
        <div className="card mt-4 text-sm fade-up">
          {lookup.ok ? (
            <dl className="detail-grid">
              <dt>{t.usernames}</dt>
              <dd>
                <Link href={`/usernames/${encodeURIComponent(lookup.data.value)}`} className="row-link">
                  @{lookup.data.value}
                </Link>
              </dd>
              <dt>{t.state}</dt>
              <dd><span className={stateBadgeClass(lookup.data.state)}>{lookup.data.state}</span></dd>
              <dt>{t.price}</dt>
              <dd className="mono">{lookup.data.price ? formatMoney(lookup.data.price) : "—"}</dd>
              <dt>{t.owner}</dt>
              <dd className="mono break-all">{lookup.data.owner_wallet ?? "—"}</dd>
              <dt>{t.nftAddress}</dt>
              <dd className="mono break-all">{lookup.data.nft_address ?? "—"}</dd>
            </dl>
          ) : (
            <p className="opacity-75">{lookup.status === 404 ? t.nameNotFound : t.unavailable}</p>
          )}
        </div>
      ) : null}

      <div className="mt-6 flex flex-wrap gap-2 fade-up" style={{ "--i": 3 } as React.CSSProperties}>
        {STATES.map((s) => (
          <Link
            key={s || "all"}
            href={s ? `/usernames?state=${s}` : "/usernames"}
            className={`chip ${state === s ? "chip-active" : ""}`}
            aria-current={state === s ? "true" : undefined}
          >
            {stateLabels[s]}
          </Link>
        ))}
      </div>

      {!list.ok ? (
        <p className="card mt-4">{t.unavailable}</p>
      ) : list.data.names.length === 0 ? (
        <p className="card mt-4 opacity-80">{t.noNames}</p>
      ) : (
        <div className="card mt-4 overflow-x-auto p-0 fade-up" style={{ "--i": 4 } as React.CSSProperties}>
          <table className="data-table">
            <thead>
              <tr>
                <th>{t.usernames}</th>
                <th>{t.state}</th>
                <th>{t.price}</th>
                <th>{t.owner}</th>
                <th>{t.updated}</th>
              </tr>
            </thead>
            <tbody>
              {list.data.names.map((item) => (
                <NameRow key={item.value} item={item} />
              ))}
            </tbody>
          </table>
        </div>
      )}

      {nextHref ? (
        <Link href={nextHref} className="button mt-5">{t.nextPage} →</Link>
      ) : null}
    </div>
  );
}
