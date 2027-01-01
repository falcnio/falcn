import Link from "next/link";
import type { CSSProperties } from "react";
import { redirect } from "next/navigation";
import AddressLine from "@/components/AddressLine";
import NumberArt from "@/components/NumberArt";
import UsernameCard from "@/components/UsernameCard";
import { Icon } from "@/components/Icons";
import { UnownedList } from "@/components/UnownedNames";
import { getName, getNames, getUnownedUsernames, type NameDetail } from "@/lib/api";
import { LivePrice } from "./LivePrice";
import { getDictionary } from "@/lib/i18n";
import { formatDay, nameDisplay, type NameKind } from "@/lib/name-display";
import { friendlyAddress } from "@/lib/ton";

type SearchParams = Record<string, string | string[] | undefined>;
const STATES = ["for_sale", "owned", "auction", "available", "assigned"];

function cleanQuery(kind: NameKind, raw: string): string {
  if (kind === "username") return raw.trim().replace(/^@|^https?:\/\/t\.me\/|^t\.me\/|\.t\.me$/g, "").toLowerCase();
  const digits = raw.replace(/\D/g, "");
  return digits && !digits.startsWith("888") ? `888${digits}` : digits;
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
  const state = unowned ? "unowned" : typeof searchParams.state === "string" && STATES.includes(searchParams.state) ? searchParams.state : "";
  const grid = searchParams.view === "grid";
  const cursor = typeof searchParams.cursor === "string" ? searchParams.cursor : undefined;
  const states: Record<string, string> = { for_sale: t.forSale, owned: t.owned, auction: t.auction, available: t.available, assigned: t.assigned };

  const found = q && !unowned ? await getName(kind, q) : null;
  // Only the search box opens an exact match. A tab keeps the search and shows
  // the match in its own list, so the chosen category never changes by itself.
  if (found?.ok && searchParams.lookup === "1") redirect(`${base}/${encodeURIComponent(found.data.value)}`);
  // A username with no NFT record may still have a status on Fragment.
  const unrecorded = !state && kind === "username" && q.length >= 4 && found?.ok === false && found.status === 404;
  const search = (unowned && q.length >= 4) || unrecorded ? await getUnownedUsernames(q) : null;
  const list = unowned || unrecorded ? null
    : !found ? await getNames(kind, { state: state || undefined, limit: 48, cursor })
    : found.ok ? { ok: true as const, data: { names: !state || found.data.state === state ? [found.data] : [], next_cursor: null } }
    : found.status === 404 ? { ok: true as const, data: { names: [], next_cursor: null } }
    : found;
  const empty = !found ? t.noNames
    : found.ok ? `${nameDisplay(kind, q)} is not under “${states[state]}”.`
    : `${nameDisplay(kind, q)}: ${t.nameNotFound}`;

  function href(next: { state?: string; view?: string; cursor?: string }) {
    const params = new URLSearchParams();
    const merged = { q, state, view: grid ? "grid" : "", cursor: "", ...next };
    for (const [key, value] of Object.entries(merged)) if (value) params.set(key, value);
    return params.size ? `${base}?${params}` : base;
  }
  const tabs = [["", t.all], ["for_sale", t.forSale], ["owned", t.owned], ...(kind === "username" ? [["unowned", "Not owned"]] : [])];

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
        <h2>{unowned ? "Not owned" : state ? states[state] : q ? `Results for ${nameDisplay(kind, q)}` : kind === "username" ? "All usernames" : "All numbers"}</h2>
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

      {!list ? (
        !search ? (
          <div className="card unowned-intro">
            <p>{q ? "Type at least 4 letters." : "Search a name to see it and similar names that nobody holds as an NFT: available, taken or unavailable."}</p>
            {!q && <p className="unowned-examples">Try {["otabek", "crypto", "durov"].map((name) => <Link key={name} className="chip" prefetch={false} href={href({ state: "unowned" }) + `&q=${name}`}>{name}</Link>)}</p>}
          </div>
        ) : !search.ok ? <p className="card">{search.status === 429 ? "Username search is busy. Try again shortly." : t.unavailable}</p>
          : !search.data.results.length ? <p className="card">{unrecorded
            ? `No record of @${q} here, and Fragment shows no unowned name like it.`
            : `Every name Fragment shows for “${q}” is already an NFT.`}</p>
          : <>
              <p className="hint mb-3" role="status">{`${unrecorded ? `No NFT record of @${q} here. ` : ""}${search.data.results.length} not owned for “${q}”, as read from Fragment`}</p>
              <UnownedList names={search.data.results} grid={grid} />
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
