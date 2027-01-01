import Link from "next/link";
import type { CSSProperties } from "react";
import CopyButton from "@/components/CopyButton";
import { RememberedLink } from "@/components/ListMemory";
import UsernameCard from "@/components/UsernameCard";
import { searchUsernames, type FragmentName } from "@/lib/api";
import { formatDateTime, formatMoney } from "@/lib/format";
import { LivePrice } from "./LivePrice";

export const fragmentStatus: Record<FragmentName["status"], { label: string; note: string; price: string }> = {
  available: { label: "Available", note: "Can be auctioned on Fragment", price: "Minimum bid" },
  auction: { label: "On auction", note: "Open for bids on Fragment", price: "Minimum bid" },
  for_sale: { label: "For sale", note: "Offered for sale by its owner", price: "Asking price" },
  sold: { label: "Sold", note: "Bought through Fragment", price: "Sale price" },
  taken: { label: "Taken", note: "Someone on Telegram uses it", price: "Price" },
  unavailable: { label: "Unavailable", note: "Not for sale", price: "Price" },
};

const link = (name: string) => `/usernames/${encodeURIComponent(name)}`;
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
          return (
            <article key={item.username} className="name-card" style={stagger(index)}>
              <Link href={link(item.username)} prefetch={false}><UsernameCard username={item.username} /></Link>
              <div>
                <Link href={link(item.username)} prefetch={false}>{`@${item.username}`}</Link>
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
      <thead><tr><th>Username</th><th>Price</th><th>Ends or sold</th><th>Status</th></tr></thead>
      <tbody>
        {names.map((item, index) => {
          const time = when(item);
          return (
            <tr key={item.username} style={stagger(index)}>
              <td>
                <div className="name-cell">
                  <UsernameCard username={item.username} bare />
                  <div>
                    <Link href={link(item.username)} prefetch={false}>{`@${item.username}`}</Link>
                    <a className="name-sub" href={`https://t.me/${encodeURIComponent(item.username)}`} target="_blank" rel="noreferrer">{`${item.username}.t.me`}</a>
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

function Facts({ item }: { item: FragmentName }) {
  return (
    <>
      {item.price && <div><dt>{fragmentStatus[item.status].price}</dt><dd><strong><Price item={item} /></strong></dd></div>}
      {item.sold_at && <div><dt>Sold on</dt><dd>{formatDateTime(item.sold_at)}</dd></div>}
      {item.ends_at && <div><dt>{item.status === "auction" ? "Auction ends" : "Offer ends"}</dt><dd>{formatDateTime(item.ends_at)}</dd></div>}
    </>
  );
}

// Our record of an NFT can trail Fragment, so its page also shows what
// Fragment says now. It stays out of the way when Fragment cannot be read.
export async function FragmentState({ username }: { username: string }) {
  const search = await searchUsernames(username);
  const item = search.ok ? search.data.results.find((entry) => entry.username === username) : undefined;
  if (!search.ok || !item) return null;
  return (
    <section className="name-panel">
      <h2>On Fragment now</h2>
      <dl>
        <div><dt>Status</dt><dd><span className={`status-${item.status}`}>{fragmentStatus[item.status].label}</span></dd></div>
        <Facts item={item} />
        <div><dt>Status read</dt><dd>{formatDateTime(search.data.observed_at)}</dd></div>
      </dl>
    </section>
  );
}

// A name we hold no NFT record for, as Fragment shows it.
export function FragmentDetail({ item, observedAt }: { item: FragmentName; observedAt: string }) {
  const value = encodeURIComponent(item.username);
  const status = fragmentStatus[item.status];
  return (
    <div>
      <RememberedLink href="/usernames" className="breadcrumb">← Usernames</RememberedLink>
      <div className="name-head">
        <h1>{`${item.username}.t.me`}</h1>
        <span className={`status-badge status-${item.status}`}>{status.label}</span>
      </div>
      <div className="name-layout">
        <section className="tg-card">
          <UsernameCard username={item.username} />
          <div className="tg-card-body">
            <dl className="tg-table">
              <div><dt>Status</dt><dd>{status.note}</dd></div>
              <Facts item={item} />
            </dl>
            <CopyButton text={`https://t.me/${item.username}`} className="button button-primary">Copy Link</CopyButton>
          </div>
        </section>
        <div className="name-panels">
          <section className="name-panel">
            <h2>Details</h2>
            <dl>
              <div><dt>Telegram username</dt><dd><a href={`https://t.me/${value}`} target="_blank" rel="noreferrer">{`@${item.username}`}</a></dd></div>
              <div><dt>Web address</dt><dd><a href={`https://t.me/${value}`} target="_blank" rel="noreferrer">{`t.me/${item.username}`}</a></dd></div>
              <div><dt>Owner wallet</dt><dd>Not recorded here</dd></div>
              <div><dt>Status read</dt><dd>{formatDateTime(observedAt)}</dd></div>
            </dl>
          </section>
          <div className="name-actions">
            <a className="button button-primary" href={`https://fragment.com/username/${value}`} target="_blank" rel="noreferrer">Open on Fragment ↗</a>
          </div>
          <p className="hint">Status and prices come from Fragment.</p>
        </div>
      </div>
    </div>
  );
}
