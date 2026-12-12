import type { components } from "./api-types";

export type Money = components["schemas"]["Money"];

// Exact-money display (plan §7.3): amounts are integer minor-unit
// strings. Group digits for readability WITHOUT any float conversion
// or assumed decimal scaling — the minor-unit integer is shown as-is.
export function formatMoney(money: Money): string {
  const negative = money.amount.startsWith("-");
  const digits = (negative ? money.amount.slice(1) : money.amount).replace(
    /\B(?=(\d{3})+(?!\d))/g,
    ",",
  );
  return `${negative ? "-" : ""}${digits} ${money.currency}`;
}

// permille is an integer 0..1000; percent with one decimal is exact
// string arithmetic on a small integer (this is not money).
export function formatPermille(permille: number | null | undefined): string | null {
  if (permille === null || permille === undefined) return null;
  const whole = Math.trunc(permille / 10);
  const tenth = Math.abs(permille % 10);
  return `${whole}.${tenth}%`;
}

export function formatDateTime(iso: string | null | undefined): string | null {
  if (!iso) return null;
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toUTCString();
}
