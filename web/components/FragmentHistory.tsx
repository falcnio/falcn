import type { FragmentEntry, FragmentPage, FragmentWallet } from "@/lib/api";
import { formatDateTime, formatMoney } from "@/lib/format";
import { walletForm } from "@/lib/ton";
import AddressText from "./AddressText";

// The wallet in the form Fragment writes it, under its domain when it has one.
export function Wallet({ wallet }: { wallet: FragmentWallet }) {
  const address = walletForm(wallet.address);
  return (
    <a className="address-link wallet-link" href={`https://tonviewer.com/${address}`} target="_blank" rel="noreferrer">
      {wallet.name && <strong>{wallet.name}</strong>}
      <AddressText address={address} />
    </a>
  );
}

export function History({ title, headings, entries, more, source }: {
  title: string; headings: [string, string]; entries: FragmentEntry[]; more: boolean; source: string;
}) {
  if (!entries.length) return null;
  return (
    <section className="name-panel">
      <h2>{title}</h2>
      <table className="history-table">
        <thead><tr><th>{headings[0]}</th><th>Date</th><th>{headings[1]}</th></tr></thead>
        <tbody>
          {entries.map((entry, index) => (
            <tr key={index}>
              <td>{entry.price ? <strong>{formatMoney(entry.price)}</strong> : entry.minted ? "Minted" : entry.transferred ? "Transferred" : "—"}</td>
              <td>{formatDateTime(entry.at)}</td>
              <td>{entry.wallet ? <Wallet wallet={entry.wallet} /> : "—"}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {more && <p className="history-more">Older ones may not be listed. <a className="text-link" href={source} target="_blank" rel="noreferrer">See them on Fragment ↗</a></p>}
    </section>
  );
}

export default function FragmentHistory({ page }: { page: FragmentPage }) {
  const source = `https://fragment.com/${page.number ? `number/${page.number}` : `username/${page.username}`}`;
  return (
    <>
      {page.status === "auction" && !page.bids.length && <section className="name-panel"><h2>Bid history</h2><p className="history-more">No bids yet.</p></section>}
      <History title="Bid history" headings={["Price", "From"]} entries={page.bids} more={page.more_bids} source={source} />
      <History title="Ownership history" headings={["Sale price", "Buyer"]} entries={page.ownership} more={page.more_ownership} source={source} />
      <History title="Latest offers" headings={["Offer", "Offered by"]} entries={page.offers} more={page.more_offers} source={source} />
    </>
  );
}
