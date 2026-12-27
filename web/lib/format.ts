import type { components } from "./api-types";

export type Money = components["schemas"]["Money"];

// API amounts are exact major-unit decimal strings. Group only the whole
// part; preserve the fractional digits without floating-point conversion.
export function formatMoney(money: Money): string {
  const negative = money.amount.startsWith("-");
  const [whole, fraction] = (negative ? money.amount.slice(1) : money.amount).split(".");
  const digits = whole.replace(
    /\B(?=(\d{3})+(?!\d))/g,
    ",",
  );
  return `${negative ? "-" : ""}${digits}${fraction === undefined ? "" : `.${fraction}`} ${money.currency}`;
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
