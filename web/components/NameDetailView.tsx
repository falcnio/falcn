import type { NameDetail } from "@/lib/api";
import { formatDateTime, formatMoney } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";

export function formatNumberDisplay(value: string): string {
  if (value.startsWith("888") && value.length === 11) {
    return `+${value.slice(0, 3)} ${value.slice(3, 7)} ${value.slice(7)}`;
  }
  return `+${value}`;
}

export function nameDisplay(kind: "username" | "number", value: string): string {
  return kind === "username" ? `@${value}` : formatNumberDisplay(value);
}

export function stateBadgeClass(state: string): string {
  const map: Record<string, string> = {
    for_sale: "state-for-sale",
    owned: "state-owned",
    auction: "state-auction",
    available: "state-available",
    assigned: "state-assigned",
  };
  return `chip ${map[state] ?? ""}`;
}

export default function NameDetailView({ item }: { item: NameDetail }) {
  const t = getDictionary("en");
  const kind = item.kind;
  return (
    <section className="card fade-up" aria-label={kind === "username" ? t.usernames : t.numbers}>
      <dl className="detail-grid">
        <dt>{t.state}</dt>
        <dd>
          <span className={stateBadgeClass(item.state)}>{item.state}</span>
        </dd>
        <dt>{t.price}</dt>
        <dd className="mono">{item.price ? formatMoney(item.price) : "—"}</dd>
        <dt>{t.owner}</dt>
        <dd className="mono break-all">{item.owner_wallet ?? "—"}</dd>
        <dt>{t.nftAddress}</dt>
        <dd className="mono break-all">{item.nft_address ?? "—"}</dd>
        <dt>{t.auctionEnds}</dt>
        <dd>{formatDateTime(item.auction_ends_at) ?? "—"}</dd>
        <dt>{t.seq}</dt>
        <dd className="mono">{item.seq}</dd>
        <dt>{t.updated}</dt>
        <dd>{formatDateTime(item.updated_at) ?? "—"}</dd>
      </dl>
      <p className="hint mt-4">{t.openInExplorerHint}</p>
    </section>
  );
}
