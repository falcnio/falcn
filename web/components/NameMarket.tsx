import Link from "next/link";
import type { CSSProperties } from "react";
import { redirect } from "next/navigation";
import AddressLine from "@/components/AddressLine";
import NumberArt from "@/components/NumberArt";
import UsernameCard from "@/components/UsernameCard";
import { Icon } from "@/components/Icons";
import { FragmentList, fragmentStatus } from "@/components/FragmentNames";
import { getName, getNames, getUnownedUsernames, searchNames, type NameDetail } from "@/lib/api";
import { LivePrice } from "./LivePrice";
import { getDictionary } from "@/lib/i18n";
import { formatDay, nameDisplay, type NameKind } from "@/lib/name-display";
import { friendlyAddress } from "@/lib/ton";

type SearchParams = Record<string, string | string[] | undefined>;
const STATES = ["for_sale", "owned", "auction", "available", "assigned"];
// These tabs are Fragment's own lists, not our NFT records.
const FRAGMENT_TABS = ["auction", "for_sale", "sold"] as const;
const SHOWN = 100;

function cleanQuery(kind: NameKind, raw: string): string {
  if (kind === "username") return raw.trim().replace(/^@|^https?:\/\/t\.me\/|^t\.me\/|\.t\.me$/g, "").toLowerCase();
  // As typed: a tab searches for these digits anywhere in a number.
  return raw.replace(/\D/g, "");
}

function owner(item: NameDetail): string | null {
  // The bounceable "EQ" form, as Telegram shows the owner.
  return friendlyAddress(item.owner_wallet) ?? item.owner_wallet ?? null;
}

export default async function NameMarket({ kind, searchParams }: { kind: NameKind; searchParams: SearchParams }) {
  const t = getDictionary("en");
  const base = kind === "username" ? "/usernames" : "/numbers";
  const q = typeof searchParams.q === "string" ? cleanQuery(kind, searchParams.q) : "";
  const unowned = kind === "username" && searchParams.state === "unowned";
  const requested = typeof searchParams.state === "string" ? searchParams.state : "";
  const fragmentTab = FRAGMENT_TABS.find((tab) => tab === requested);
  const state = unowned ? "unowned" : fragmentTab ?? (STATES.includes(requested) ? requested : "");
  const grid = searchParams.view === "grid";
  const cursor = typeof searchParams.cursor === "string" ? searchParams.cursor : undefined;
  const states: Record<string, string> = { for_sale: t.forSale, owned: t.owned, auction: fragmentStatus.auction.label, sold: fragmentStatus.sold.label, available: t.available, assigned: t.assigned };

  // A whole number may leave out +888.
  const exact = kind === "number" && q && !q.startsWith("888") ? `888${q}` : q;
  const whole = kind === "username" ? q.length >= 4 : /^888(\d{4}|\d{8})$/.test(exact);
  const searchable = q.length >= (kind === "username" ? 4 : 3);
  const found = q && !unowned && !fragmentTab ? await getName(kind, exact) : null;
  // Only the search box opens an exact match. A tab keeps the search and shows
  // the match in its own list, so the chosen category never changes by itself.
  if (found?.ok && searchParams.lookup === "1") redirect(`${base}/${encodeURIComponent(found.data.value)}`);
  // Fragment knows every state of a name: it answers its own tabs, and a
  // search under All.
  const everyState = !state && whole;
  const market = fragmentTab && (!q || searchable) ? await searchNames(kind, q, fragmentTab)
    : everyState ? await searchNames(kind, exact) : null;
  // If Fragment cannot be read, an NFT record of ours still answers the search.
  const fromFragment = !!fragmentTab || (everyState && (!!market?.ok || !found?.ok));
  const search = unowned && searchable ? await getUnownedUsernames(q) : null;
  const list = unowned || fromFragment ? null
    : !found ? await getNames(kind, { state: state || undefined, limit: 48, cursor })
    : found.ok ? { ok: true as const, data: { names: !state || found.data.state === state ? [found.data] : [], next_cursor: null } }
    : found.status === 404 ? { ok: true as const, data: { names: [], next_cursor: null } }
    : found;
  const empty = !found ? t.noNames
    : found.ok ? `${nameDisplay(kind, exact)} is not under “${states[state]}”.`
    : kind === "number" && !whole ? `Type the whole number here, or search for part of it under On auction, For sale or Sold.`
    : `${nameDisplay(kind, exact)}: ${t.nameNotFound}`;
  const failed = (status: number) => status === 429 ? "Fragment search is busy. Try again shortly."
    : status === 400 ? (kind === "username" ? "Usernames have 4 to 32 letters, digits or underscores." : "Search with 3 to 15 digits.") : t.unavailable;

  function href(next: { state?: string; view?: string; cursor?: string }) {
    const params = new URLSearchParams();
    const merged = { q, state, view: grid ? "grid" : "", cursor: "", ...next };
    for (const [key, value] of Object.entries(merged)) if (value) params.set(key, value);
    return params.size ? `${base}?${params}` : base;
  }
  const tabs = kind === "username"
    ? [["", t.all], ["auction", states.auction], ["for_sale", t.forSale], ["sold", states.sold], ["owned", t.owned], ["unowned", "Not owned"]]
    : [["", t.all], ["auction", states.auction], ["for_sale", t.forSale], ["sold", states.sold], ["owned", t.owned]];

  return (
    <div className="market">
      <header className="market-hero fade-up">
        <h1>{kind === "username" ? "Collectible Usernames" : "Anonymous Numbers"}</h1>
        <p>{kind === "username"
          ? "Owner wallets, sale prices and artwork of Telegram usernames recorded on the TON blockchain."
          : "Owner wallets, sale prices and artwork of +888 numbers recorded on the TON blockchain."}</p>
        <form action={base} className="market-search" role="search">
          <Icon name="search" width="19" />
          {kind === "number" && <span className="prefix" aria-hidden="true">+888</span>}
          <input type="hidden" name="lookup" value="1" />
          {state && <input type="hidden" name="state" value={state} />}
          {grid && <input type="hidden" name="view" value="grid" />}
          <input key={q} type="search" name="q" data-search-input aria-label={t.search} defaultValue={q}
            placeholder={kind === "username" ? "Enter a Telegram username…" : "Enter a number…"} />
          <button type="submit" className="button button-primary button-sm">{t.search}</button>
        </form>
      </header>

      <div className="market-tools">
        <h2>{unowned ? "Not owned" : state ? states[state] : q ? `Results for ${nameDisplay(kind, exact)}` : kind === "username" ? "All usernames" : "All numbers"}</h2>
        <nav className="segmented" aria-label="Status">
          {tabs.map(([key, label]) => (
            <Link key={key || "all"} href={href({ state: key })} prefetch={false} aria-current={state === key ? "true" : undefined}>{label}</Link>
          ))}
        </nav>
        <nav className="segmented" aria-label="View">
          <Link href={href({ view: "" })} prefetch={false} aria-current={grid ? undefined : "true"}>List</Link>
          <Link href={href({ view: "grid" })} prefetch={false} aria-current={grid ? "true" : undefined}>Cards</Link>
        </nav>
      </div>

      {fromFragment ? (
        !market ? <p className="card">{kind === "username" ? "Type at least 4 letters." : "Type at least 3 digits."}</p>
          : !market.ok ? <p className="card">{failed(market.status)}</p>
          : !market.data.results.length ? <p className="card">{q
            ? `Fragment shows no ${fragmentTab ? `“${states[fragmentTab]}” ` : ""}name for “${q}”.`
            : `Fragment lists nothing under “${states[state]}” right now.`}</p>
          : <>
              <p className="hint mb-3" role="status">{`${market.data.results.length > SHOWN ? `First ${SHOWN} of ${market.data.results.length}` : market.data.results.length} ${q ? `for “${q}”, ` : ""}as read from Fragment`}</p>
              <FragmentList names={market.data.results.slice(0, SHOWN)} grid={grid} />
            </>
      ) : !list ? (
        !search ? (
          <div className="card unowned-intro">
            <p>{q ? "Type at least 4 letters." : "Search a name to see it and similar names that nobody holds as an NFT: available, taken or unavailable."}</p>
            {!q && <p className="unowned-examples">Try {["otabek", "crypto", "durov"].map((name) => <Link key={name} className="chip" prefetch={false} href={href({ state: "unowned" }) + `&q=${name}`}>{name}</Link>)}</p>}
          </div>
        ) : !search.ok ? <p className="card">{failed(search.status)}</p>
          : !search.data.results.length ? <p className="card">{`Every name Fragment shows for “${q}” is already an NFT.`}</p>
          : <>
              <p className="hint mb-3" role="status">{`${search.data.results.length} not owned for “${q}”, as read from Fragment`}</p>
              <FragmentList names={search.data.results.map(({ username, status, minimum_bid }) => ({ username, status, price: minimum_bid }))} grid={grid} />
            </>
      ) : !list.ok ? <p className="card">{t.unavailable}</p>
        : !list.data.names.length ? <p className="card">{empty}</p>
        : grid ? (
          <div className="name-grid">
            {list.data.names.map((item, index) => {
              const label = nameDisplay(kind, item.value);
              const link = `${base}/${encodeURIComponent(item.value)}`;
              const wallet = owner(item);
              return (
                <article key={item.value} className="name-card" style={{ "--i": Math.min(index, 14) } as CSSProperties}>
                  <Link href={link} prefetch={false}>{kind === "username" ? <UsernameCard username={item.value} /> : <NumberArt value={item.value} label={label} />}</Link>
                  <div>
                    <Link href={link} prefetch={false}>{label}</Link>
                    <span>{item.price ? <span className="market-price"><LivePrice price={item.price} /></span> : <span className={`status-${item.state}`}>{states[item.state] ?? item.state}</span>}</span>
                    {wallet ? <AddressLine address={wallet} /> : <small>Owner not recorded</small>}
                  </div>
                </article>
              );
            })}
          </div>
        ) : (
          <table className="market-table">
            <thead>
              <tr><th>{kind === "username" ? "Username" : "Number"}</th><th>{t.price}</th><th>{t.owner}</th><th>Status</th></tr>
            </thead>
            <tbody>
              {list.data.names.map((item, index) => {
                const label = nameDisplay(kind, item.value);
                const wallet = owner(item);
                return (
                  <tr key={item.value} style={{ "--i": Math.min(index, 14) } as CSSProperties}>
                    <td>
                      <div className="name-cell">
                        {kind === "username" ? <UsernameCard username={item.value} bare /> : <NumberArt value={item.value} label={label} />}
                        <div>
                          <Link href={`${base}/${encodeURIComponent(item.value)}`} prefetch={false}>{label}</Link>
                          {kind === "username"
                            ? <a className="name-sub" href={`https://t.me/${encodeURIComponent(item.value)}`} target="_blank" rel="noreferrer">{`${item.value}.t.me`}</a>
                            : <small>Anonymous number</small>}
                        </div>
                      </div>
                    </td>
                    <td data-label={t.price}>{item.price ? <><span className="market-price"><LivePrice price={item.price} /></span><small>Sale price</small></> : <span className="market-none">Not listed</span>}</td>
                    <td data-label={t.owner}>{wallet ? <AddressLine address={wallet} /> : <small>Not recorded</small>}</td>
                    <td data-label="Status"><span className={`status-${item.state}`}>{states[item.state] ?? item.state}</span><small>{`Checked ${formatDay(item.updated_at)}`}</small></td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}

      <div className="mt-5 flex gap-2">
        {cursor && <Link href={href({})} className="button">← First page</Link>}
        {list?.ok && list.data.next_cursor && <Link href={href({ cursor: list.data.next_cursor })} className="button">{t.nextPage} →</Link>}
      </div>
    </div>
  );
}
