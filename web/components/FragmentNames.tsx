import Link from "next/link";
import { cache, type CSSProperties } from "react";
import CopyButton from "@/components/CopyButton";
import { RememberedLink } from "@/components/ListMemory";
import NumberArt from "@/components/NumberArt";
import UsernameCard from "@/components/UsernameCard";
import { getNamePage, searchNames, type FragmentName, type FragmentPage } from "@/lib/api";
import { formatDateTime, formatMoney, type Money } from "@/lib/format";
import { nameDisplay, type NameKind } from "@/lib/name-display";
import FragmentHistory, { Wallet } from "./FragmentHistory";
import { LivePrice } from "./LivePrice";

export const fragmentStatus: Record<FragmentName["status"], { label: string; note: string; price: string }> = {
  available: { label: "Available", note: "Can be auctioned on Fragment", price: "Minimum bid" },
  auction: { label: "On auction", note: "Open for bids on Fragment", price: "Minimum bid" },
  for_sale: { label: "For sale", note: "Offered for sale by its owner", price: "Asking price" },
  sold: { label: "Sold", note: "Bought through Fragment", price: "Sale price" },
  taken: { label: "Taken", note: "Someone on Telegram uses it", price: "Price" },
  unavailable: { label: "Unavailable", note: "Not for sale", price: "Price" },
};

// A username or a +888 number, with everything needed to show it.
function named(item: { username?: string; number?: string }) {
  const kind: NameKind = item.number ? "number" : "username";
  const value = item.number ?? item.username ?? "";
  return { kind, value, label: nameDisplay(kind, value), path: `/${kind}s/${encodeURIComponent(value)}` };
}

const stagger = (index: number) => ({ "--i": Math.min(index, 14) }) as CSSProperties;
const dayTime = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit", timeZone: "UTC" });

// A past sale keeps its GRAM amount: today's rate would misstate its value.
function Price({ item }: { item: FragmentName }) {
  if (!item.price) return null;
  return item.status === "sold" ? <>{formatMoney(item.price)}</> : <LivePrice price={item.price} />;
}

function when(item: FragmentName): { label: string; text: string } | null {
  const at = item.sold_at ?? item.ends_at;
  return at ? { label: item.sold_at ? "Sold" : "Ends", text: `${dayTime.format(new Date(at))} UTC` } : null;
}

export function FragmentList({ names, grid }: { names: FragmentName[]; grid: boolean }) {
  if (grid) {
    return (
      <div className="name-grid">
        {names.map((item, index) => {
          const time = when(item);
          const { kind, value, label, path } = named(item);
          return (
            <article key={value} className="name-card" style={stagger(index)}>
              <Link href={path} prefetch={false}>{kind === "username" ? <UsernameCard username={value} /> : <NumberArt value={value} label={label} />}</Link>
              <div>
                <Link href={path} prefetch={false}>{label}</Link>
                <span className={`status-${item.status}`}>{fragmentStatus[item.status].label}</span>
                <small>{item.price ? <>{`${fragmentStatus[item.status].price} `}<Price item={item} /></> : fragmentStatus[item.status].note}</small>
                {time && <small>{`${time.label} ${time.text}`}</small>}
              </div>
            </article>
          );
        })}
      </div>
    );
  }
  return (
    <table className="market-table">
      <thead><tr><th>{names[0]?.number ? "Number" : "Username"}</th><th>Price</th><th>Ends or sold</th><th>Status</th></tr></thead>
      <tbody>
        {names.map((item, index) => {
          const time = when(item);
          const { kind, value, label, path } = named(item);
          return (
            <tr key={value} style={stagger(index)}>
              <td>
                <div className="name-cell">
                  {kind === "username" ? <UsernameCard username={value} bare /> : <NumberArt value={value} label={label} />}
                  <div>
                    <Link href={path} prefetch={false}>{label}</Link>
                    {kind === "username"
                      ? <a className="name-sub" href={`https://t.me/${encodeURIComponent(value)}`} target="_blank" rel="noreferrer">{`${value}.t.me`}</a>
                      : <small>Anonymous number</small>}
                  </div>
                </div>
              </td>
              <td data-label="Price">{item.price ? <><span className="market-price"><Price item={item} /></span><small>{fragmentStatus[item.status].price}</small></> : <span className="market-none">Not for sale</span>}</td>
              <td data-label="Ends or sold">{time ? <><span>{time.text}</span><small>{time.label}</small></> : <small>{fragmentStatus[item.status].note}</small>}</td>
              <td data-label="Status">
                <span className={`status-${item.status}`}>{fragmentStatus[item.status].label}</span>
                {item.resale && <small>Resale</small>}
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

// One read serves both places a page shows it.
const readPage = cache(getNamePage);

// The search knows a name's state and price even when its page cannot be read.
function fromSearch(item: FragmentName, observedAt: string): FragmentPage {
  return {
    username: item.username, number: item.number, status: item.status, ends_at: item.ends_at, source: "fragment.com", observed_at: observedAt,
    minimum_bid: item.status === "available" || item.status === "auction" ? item.price : undefined,
    asking_price: item.status === "for_sale" ? item.price : undefined,
    sale_price: item.status === "sold" ? item.price : undefined,
    bids: [], more_bids: false, ownership: [], more_ownership: false, offers: [], more_offers: false,
  };
}

// Fragment's answer for a name: its page, or failing that its search row.
export async function readFragment(kind: NameKind, value: string): Promise<{ ok: true; page: FragmentPage; partial: boolean } | { ok: false; status: number }> {
  const page = await readPage(kind, value);
  if (page.ok) return { ok: true, page: page.data, partial: false };
  const search = await searchNames(kind, value);
  if (!search.ok) return { ok: false, status: search.status };
  const item = search.data.results.find((entry) => named(entry).value === value);
  return item ? { ok: true, page: fromSearch(item, search.data.observed_at), partial: true } : { ok: false, status: 404 };
}

function Facts({ page }: { page: FragmentPage }) {
  const current = (label: string, price: Money | undefined) => price && <div><dt>{label}</dt><dd><strong><LivePrice price={price} /></strong></dd></div>;
  return (
    <>
      {current("Highest bid", page.highest_bid)}
      {current("Bid step", page.bid_step)}
      {current("Minimum bid", page.minimum_bid)}
      {current("Asking price", page.asking_price)}
      {page.sale_price && <div><dt>Sale price</dt><dd><strong>{formatMoney(page.sale_price)}</strong></dd></div>}
      {page.owner && <div><dt>Owner</dt><dd><Wallet wallet={page.owner} /></dd></div>}
      {page.purchased_at && <div><dt>Purchased on</dt><dd>{formatDateTime(page.purchased_at)}</dd></div>}
      {page.ends_at && <div><dt>{page.status === "auction" ? "Auction ends" : "Offer ends"}</dt><dd>{formatDateTime(page.ends_at)}</dd></div>}
    </>
  );
}

// Said when Fragment could not be read and our stored copy answers.
function StoredNotice({ page }: { page: FragmentPage }) {
  return page.stored ? <p className="card">Fragment cannot be read right now. This is what it showed on {formatDateTime(page.observed_at)}.</p> : null;
}

// Our record of an NFT can trail Fragment, so its page also shows what
// Fragment says now. It stays out of the way when Fragment cannot be read.
export async function FragmentState({ kind, value }: { kind: NameKind; value: string }) {
  const found = await readFragment(kind, value);
  if (!found.ok) return null;
  const { page } = found;
  return (
    <section className="name-panel">
      <h2>{page.stored ? "On Fragment when last read" : "On Fragment now"}</h2>
      <dl>
        <div><dt>Status</dt><dd><span className={`status-${page.status}`}>{fragmentStatus[page.status].label}</span></dd></div>
        <Facts page={page} />
        <div><dt>Status read</dt><dd>{formatDateTime(page.observed_at)}</dd></div>
      </dl>
    </section>
  );
}

export async function FragmentRecords({ kind, value }: { kind: NameKind; value: string }) {
  const found = await readFragment(kind, value);
  return found.ok && !found.partial ? <FragmentHistory page={found.page} /> : null;
}

// A name we hold no NFT record for, as Fragment shows it.
export function FragmentDetail({ page, partial }: { page: FragmentPage; partial: boolean }) {
  const { kind, value, label } = named(page);
  const status = fragmentStatus[page.status];
  const telegram = `https://t.me/${encodeURIComponent(value)}`;
  const facts = (
    <>
      <div><dt>Status</dt><dd>{status.note}</dd></div>
      <Facts page={page} />
    </>
  );
  return (
    <div>
      <RememberedLink href={`/${kind}s`} className="breadcrumb">← {kind === "username" ? "Usernames" : "Numbers"}</RememberedLink>
      <div className="name-head">
        <h1>{kind === "username" ? `${value}.t.me` : label}</h1>
        <span className={`status-badge status-${page.status}`}>{status.label}</span>
      </div>
      <div className="name-layout">
        {kind === "username" ? (
          <section className="tg-card">
            <UsernameCard username={value} />
            <div className="tg-card-body">
              <dl className="tg-table">{facts}</dl>
              <CopyButton text={telegram} className="button button-primary">Copy Link</CopyButton>
            </div>
          </section>
        ) : <NumberArt value={value} label={label} />}
        <div className="name-panels">
          <StoredNotice page={page} />
          {kind === "number" && <section className="name-panel"><h2>On Fragment</h2><dl>{facts}</dl></section>}
          {partial ? <p className="card">Bid and owner history cannot be read right now.</p> : <FragmentHistory page={page} />}
          <section className="name-panel">
            <h2>Details</h2>
            <dl>
              {kind === "username" ? (
                <>
                  <div><dt>Telegram username</dt><dd><a href={telegram} target="_blank" rel="noreferrer">{`@${value}`}</a></dd></div>
                  <div><dt>Web address</dt><dd><a href={telegram} target="_blank" rel="noreferrer">{`t.me/${value}`}</a></dd></div>
                </>
              ) : <div><dt>Anonymous number</dt><dd>{label}</dd></div>}
              <div><dt>Status read</dt><dd>{formatDateTime(page.observed_at)}</dd></div>
            </dl>
          </section>
          <div className="name-actions">
            <a className="button button-primary" href={`https://fragment.com/${kind}/${encodeURIComponent(value)}`} target="_blank" rel="noreferrer">Open on Fragment ↗</a>
          </div>
          <p className="hint">Status, prices and wallets come from Fragment.</p>
        </div>
      </div>
    </div>
  );
}
