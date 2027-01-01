import Link from "next/link";
import type { CSSProperties } from "react";
import CopyButton from "@/components/CopyButton";
import { RememberedLink } from "@/components/ListMemory";
import UsernameCard from "@/components/UsernameCard";
import type { UnownedName } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import { LivePrice } from "./LivePrice";

export const unownedStatus: Record<UnownedName["status"], { label: string; note: string }> = {
  available: { label: "Available", note: "Can be auctioned on Fragment" },
  taken: { label: "Taken", note: "Someone on Telegram uses it" },
  unavailable: { label: "Unavailable", note: "Not for sale" },
};

const link = (name: string) => `/usernames/${encodeURIComponent(name)}`;
const stagger = (index: number) => ({ "--i": Math.min(index, 14) }) as CSSProperties;

export function UnownedList({ names, grid }: { names: UnownedName[]; grid: boolean }) {
  if (grid) {
    return (
      <div className="name-grid">
        {names.map((item, index) => (
          <article key={item.username} className="name-card" style={stagger(index)}>
            <Link href={link(item.username)} prefetch={false}><UsernameCard username={item.username} /></Link>
            <div>
              <Link href={link(item.username)} prefetch={false}>{`@${item.username}`}</Link>
              <span className={`status-${item.status}`}>{unownedStatus[item.status].label}</span>
              <small>{item.minimum_bid ? <>From <LivePrice price={item.minimum_bid} /></> : unownedStatus[item.status].note}</small>
            </div>
          </article>
        ))}
      </div>
    );
  }
  return (
    <table className="market-table">
      <thead><tr><th>Username</th><th>Minimum bid</th><th>About</th><th>Status</th></tr></thead>
      <tbody>
        {names.map((item, index) => (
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
            <td>{item.minimum_bid ? <span className="market-price"><LivePrice price={item.minimum_bid} /></span> : <span className="market-none">Not for sale</span>}</td>
            <td><small>{unownedStatus[item.status].note}</small></td>
            <td><span className={`status-${item.status}`}>{unownedStatus[item.status].label}</span></td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

export function UnownedDetail({ item, observedAt }: { item: UnownedName; observedAt: string }) {
  const value = encodeURIComponent(item.username);
  const status = unownedStatus[item.status];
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
              {item.minimum_bid && <div><dt>Minimum bid</dt><dd><strong><LivePrice price={item.minimum_bid} /></strong></dd></div>}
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
              <div><dt>Owner wallet</dt><dd>None, this name is not an NFT</dd></div>
              <div><dt>Status read</dt><dd>{formatDateTime(observedAt)}</dd></div>
            </dl>
          </section>
          <div className="name-actions">
            <a className="button button-primary" href={`https://fragment.com/username/${value}`} target="_blank" rel="noreferrer">Open on Fragment ↗</a>
          </div>
          <p className="hint">Status and minimum bid come from Fragment. The background is the colour Fragment gives this name.</p>
        </div>
      </div>
    </div>
  );
}
