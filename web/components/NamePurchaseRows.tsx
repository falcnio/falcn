import { getNamePurchase } from "@/lib/api";
import { formatMoney } from "@/lib/format";
import { formatDay, type NameKind } from "@/lib/name-display";

function dollars(amount: string): string {
  const [whole, fraction = ""] = amount.split(".");
  return `$${whole.replace(/\B(?=(\d{3})+(?!\d))/g, ",")}.${fraction.replace(/0+$/, "").padEnd(2, "0")}`;
}

// The "Purchased" and "Bought for" rows of Telegram's card. They are left out
// when Telegram has nothing to show or cannot be asked right now.
export default async function NamePurchaseRows({ kind, value }: { kind: NameKind; value: string }) {
  const result = await getNamePurchase(kind, value);
  if (!result.ok) return null;
  const { purchased_at, price, fiat } = result.data;
  return (
    <>
      <div><dt>Purchased</dt><dd>{formatDay(purchased_at)}</dd></div>
      <div><dt>Bought for</dt><dd><strong>{formatMoney(price)}</strong>{fiat ? ` (${dollars(fiat.amount)})` : null}</dd></div>
    </>
  );
}
