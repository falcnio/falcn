import { Wallet } from "@/components/FragmentHistory";
import type { ChainAccount, ChainChange, ChainOwnership } from "@/lib/api";
import { formatDateTime, formatMoney } from "@/lib/format";
import { friendlyAddress } from "@/lib/ton";

// A chain address as a wallet reads, under its .ton domain when it has one.
export function ChainWallet({ account }: { account: ChainAccount }) {
  return <Wallet wallet={{ address: friendlyAddress(account.address, false) ?? account.address, name: account.name }} />;
}

function changeLabel(change: ChainChange): string {
  switch (change.kind) {
    case "mint": return "Minted";
    case "listed": return change.to.kind === "auction" ? "Put up for auction" : "Listed on a marketplace";
    case "unlisted": return "Taken off sale";
    case "sold": return "Sold";
  }
  if (change.to.kind === "telegram") return "Moved into Telegram";
  if (change.from?.kind === "telegram") return "Taken out of Telegram";
  return "Transferred";
}

export default function ChainHistory({ ownership }: { ownership: ChainOwnership }) {
  if (!ownership.changes.length) return null;
  return (
    <section className="name-panel">
      <h2>Ownership history</h2>
      <table className="history-table">
        <thead><tr><th>Change</th><th>Date</th><th>New holder</th></tr></thead>
        <tbody>
          {ownership.changes.map((change) => (
            <tr key={`${change.tx_hash}-${change.kind}`}>
              <td>{changeLabel(change)}{change.price ? <> · <strong>{formatMoney(change.price)}</strong></> : null}</td>
              <td>{formatDateTime(change.at)}</td>
              <td><ChainWallet account={change.to} /></td>
            </tr>
          ))}
        </tbody>
      </table>
      {!ownership.complete && <p className="history-more">Some changes may be missing.</p>}
    </section>
  );
}
