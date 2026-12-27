import Link from "next/link";
import { getName, getNames, type NameDetail } from "@/lib/api";
import { formatDateTime, formatMoney } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";

export const revalidate = 60;

const STATES = ["", "for_sale", "owned", "auction"] as const;

function NameRow({ item }: { item: NameDetail }) {
  return (
    <tr className="border-t border-current/10">
      <td className="py-2.5 pr-4 font-medium">@{item.value}</td>
      <td className="py-2.5 pr-4">
        <span className="chip">{item.state}</span>
      </td>
      <td className="py-2.5 pr-4 font-mono text-xs">
        {item.price ? formatMoney(item.price) : "—"}
      </td>
      <td className="py-2.5 pr-4 font-mono text-xs opacity-75">
        {item.owner_wallet ? `${item.owner_wallet.slice(0, 12)}…${item.owner_wallet.slice(-6)}` : "—"}
      </td>
      <td className="py-2.5 pr-4 text-xs opacity-65">
        {formatDateTime(item.updated_at) ?? "—"}
      </td>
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

  const lookup = rawQuery ? await getName("username", rawQuery) : null;
  const list = await getNames("username", { state: state || undefined, limit: 50, cursor });

  const stateLabels: Record<string, string> = {
    "": t.all,
    for_sale: t.forSale,
    owned: t.owned,
    auction: t.auction,
  };

  const nextHref = list.ok && list.data.next_cursor
    ? `/usernames?${new URLSearchParams({ ...(state ? { state } : {}), cursor: list.data.next_cursor }).toString()}`
    : null;

  return (
    <div>
      <h1 className="text-2xl font-bold">{t.usernames}</h1>
      <form action="/usernames" className="mt-4 flex max-w-xl gap-2" role="search">
        <label htmlFor="username-search" className="sr-only">{t.search}</label>
        <input
          id="username-search"
          name="q"
          defaultValue={rawQuery}
          placeholder={t.usernamePlaceholder}
          className="search-input"
          type="search"
        />
        <button className="button" type="submit">{t.search}</button>
      </form>

      {lookup ? (
        <div className="card mt-4 text-sm">
          {lookup.ok ? (
            <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-2">
              <dt className="opacity-70">{t.usernames}</dt>
              <dd className="font-semibold">@{lookup.data.value}</dd>
              <dt className="opacity-70">{t.state}</dt>
              <dd><span className="chip">{lookup.data.state}</span></dd>
              <dt className="opacity-70">{t.price}</dt>
              <dd className="font-mono">{lookup.data.price ? formatMoney(lookup.data.price) : "—"}</dd>
              <dt className="opacity-70">{t.owner}</dt>
              <dd className="font-mono text-xs break-all">{lookup.data.owner_wallet ?? "—"}</dd>
              <dt className="opacity-70">{t.nftAddress}</dt>
              <dd className="font-mono text-xs break-all">{lookup.data.nft_address ?? "—"}</dd>
            </dl>
          ) : (
            <p className="opacity-75">{lookup.status === 404 ? t.nameNotFound : t.unavailable}</p>
          )}
        </div>
      ) : null}

      <div className="mt-5 flex flex-wrap gap-2">
        {STATES.map((s) => (
          <Link
            key={s || "all"}
            href={s ? `/usernames?state=${s}` : "/usernames"}
            className="chip"
            aria-current={state === s ? "true" : undefined}
          >
            <span className={state === s ? "font-bold" : undefined}>{stateLabels[s]}</span>
          </Link>
        ))}
      </div>

      {!list.ok ? (
        <p className="mt-4 opacity-80">{t.unavailable}</p>
      ) : list.data.names.length === 0 ? (
        <p className="mt-4 opacity-70">{t.noNames}</p>
      ) : (
        <div className="card mt-4 overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead>
              <tr>
                <th className="py-2 pr-4">{t.usernames}</th>
                <th className="py-2 pr-4">{t.state}</th>
                <th className="py-2 pr-4">{t.price}</th>
                <th className="py-2 pr-4">{t.owner}</th>
                <th className="py-2 pr-4">{t.updated}</th>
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
