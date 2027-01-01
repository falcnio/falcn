import { Suspense, type ReactNode } from "react";
import AddressLine from "@/components/AddressLine";
import CopyButton from "@/components/CopyButton";
import { RememberedLink } from "@/components/ListMemory";
import NamePurchaseRows from "@/components/NamePurchaseRows";
import NumberArt from "@/components/NumberArt";
import UsernameCard from "@/components/UsernameCard";
import type { NameDetail } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import { LivePrice } from "./LivePrice";
import { getDictionary } from "@/lib/i18n";
import { nameDisplay } from "@/lib/name-display";
import { friendlyAddress } from "@/lib/ton";

// Four-character groups in a checkerboard of emphasis, as Telegram writes them.
function AddressGroups({ address }: { address: string }) {
  return (
    <span className="tg-groups" aria-hidden="true">
      {(address.match(/.{1,4}/g) ?? []).map((group, i) => (
        <span key={i} data-dim={(Math.floor(i / 4) + (i % 4)) % 2 === 1}>{group}</span>
      ))}
    </span>
  );
}

export default function NameDetailView({ item, fragment, history }: { item: NameDetail; fragment?: ReactNode; history?: ReactNode }) {
  const t = getDictionary("en");
  const kind = item.kind;
  const value = encodeURIComponent(item.value);
  const label = nameDisplay(kind, item.value);
  const states: Record<string, string> = { for_sale: t.forSale, owned: t.owned, auction: t.auction, available: t.available, assigned: t.assigned };
  const wallet = friendlyAddress(item.owner_wallet) ?? item.owner_wallet;
  const nft = friendlyAddress(item.nft_address) ?? item.nft_address;
  const links: [string, string, string][] = kind === "username" ? [
    ["Telegram username", `@${item.value}`, `https://t.me/${value}`],
    ["Web address", `t.me/${item.value}`, `https://t.me/${value}`],
    ["TON Web 3.0 address", `${item.value}.t.me`, `https://tonviewer.com/${value}.t.me`],
  ] : [];
  return (
    <div>
      <RememberedLink href={kind === "username" ? "/usernames" : "/numbers"} className="breadcrumb">← {kind === "username" ? t.usernames : t.numbers}</RememberedLink>
      <div className="name-head">
        <h1>{kind === "username" ? `${item.value}.t.me` : label}</h1>
        <span className={`status-badge status-${item.state}`}>{states[item.state] ?? item.state}</span>
      </div>
      <div className="name-layout">
        {kind === "username" ? (
          <section className="tg-card">
            <UsernameCard username={item.value} />
            <div className="tg-card-body">
              <dl className="tg-table">
                <div>
                  <dt>Owner</dt>
                  <dd>{wallet ? <CopyButton text={wallet} className="tg-address" label={`Copy owner address ${wallet}`}><AddressGroups address={wallet} /></CopyButton> : "Not recorded"}</dd>
                </div>
                {/* Telegram answers separately, so the page never waits for it. */}
                <Suspense fallback={null}><NamePurchaseRows kind={kind} value={item.value} /></Suspense>
              </dl>
              <CopyButton text={`https://t.me/${item.value}`} className="button button-primary">Copy Link</CopyButton>
              {wallet && <a className="text-link" href={"https://tonviewer.com/" + wallet} target="_blank" rel="noreferrer">View owner on Tonviewer ↗</a>}
            </div>
          </section>
        ) : <NumberArt value={item.value} label={label} />}
        <div className="name-panels">
          {fragment}
          {item.price && (
            <section className="name-panel">
              <h2>Sale price</h2>
              <dl><div><dt className="price-value"><LivePrice price={item.price} /></dt><dd><small>{`As checked ${formatDateTime(item.updated_at) ?? "—"}`}</small></dd></div></dl>
            </section>
          )}
          {kind === "number" && (
            <section className="name-panel">
              <h2>Owner wallet</h2>
              {wallet ? <AddressLine address={wallet} full /> : <p className="wallet-full">No owner recorded.</p>}
            </section>
          )}
          <section className="name-panel">
            <h2>Details</h2>
            <dl>
              {links.map(([name, text, url]) => (
                <div key={name}><dt>{name}</dt><dd><a href={url} target="_blank" rel="noreferrer">{text}</a></dd></div>
              ))}
              {kind === "number" && <div><dt>Anonymous number</dt><dd>{label}</dd></div>}
              {kind === "number" && <Suspense fallback={null}><NamePurchaseRows kind={kind} value={item.value} /></Suspense>}
              <div><dt>{t.nftAddress}</dt><dd>{nft ? <AddressLine address={nft} /> : "—"}</dd></div>
              {item.auction_ends_at && <div><dt>{t.auctionEnds}</dt><dd>{formatDateTime(item.auction_ends_at)}</dd></div>}
              <div><dt>{t.updated}</dt><dd>{formatDateTime(item.updated_at) ?? "—"}</dd></div>
            </dl>
          </section>
          {history}
          <div className="name-actions">
            <a className="button button-primary" href={`https://fragment.com/${kind}/${value}`} target="_blank" rel="noreferrer">Open on Fragment ↗</a>
          </div>
          <p className="hint">{t.openInExplorerHint}</p>
        </div>
      </div>
    </div>
  );
}
