import type { components } from "./api-types";

export type Money = components["schemas"]["Money"];

// API amounts are exact major-unit decimal strings. Group only the whole part
// and drop trailing fraction zeros ("75000.000000000" read as millions); no
// floating-point conversion, so the value is unchanged.
export function formatMoney(money: Money): string {
  const negative = money.amount.startsWith("-");
  const [whole, fraction] = (negative ? money.amount.slice(1) : money.amount).split(".");
  const digits = groupWhole(negative ? whole : whole);
  const decimals = fraction?.replace(/0+$/, "");
  return `${negative ? "-" : ""}${digits}${decimals ? `.${decimals}` : ""} ${money.currency}`;
}

function groupWhole(whole: string): string {
  return whole.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

// Exact comparison of non-negative decimal strings ("12.5" vs "12.50")
// without floating point: normalize to scaled integer strings.
export function compareDecimal(a: string, b: string): number {
  const norm = (v: string): [string, string] => {
    const neg = v.startsWith("-");
    const [w, f = ""] = (neg ? v.slice(1) : v).split(".");
    return [`${neg ? "-" : ""}${w.replace(/^0+(?=\d)/, "")}`, f];
  };
  const [wa, fa] = norm(a);
  const [wb, fb] = norm(b);
  const scale = Math.max(fa.length, fb.length);
  const ia = BigInt(`${wa.replace("-", "")}${fa.padEnd(scale, "0") || "0"}`) * (wa.startsWith("-") ? -1n : 1n);
  const ib = BigInt(`${wb.replace("-", "")}${fb.padEnd(scale, "0") || "0"}`) * (wb.startsWith("-") ? -1n : 1n);
  return ia < ib ? -1 : ia > ib ? 1 : 0;
}

// Decimal multiplication keeps all native and quote digits. Only the compact
// on-screen amount is rounded. The full reference value stays in the tooltip.
export function multiplyDecimal(amount: string, rate: string): string {
  const [a, af = ""] = amount.split(".");
  const [r, rf = ""] = rate.split(".");
  const scale = af.length + rf.length;
  const product = (BigInt(a + af) * BigInt(r + rf)).toString().padStart(scale + 1, "0");
  if (!scale) return product;
  return (product.slice(0, -scale) + "." + product.slice(-scale)).replace(/0+$/, "").replace(/[.]$/, "");
}

export function formatGiftUSD(value: string): string {
  const [whole, fraction = ""] = value.split(".");
  const precision = whole === "0" ? 6 : 2;
  const digits = BigInt(whole + fraction.padEnd(precision, "0").slice(0, precision));
  const rounded = digits + (fraction[precision] >= "5" ? 1n : 0n);
  if (rounded === 0n && value !== "0") return "< $0.000001";
  const text = rounded.toString().padStart(precision + 1, "0");
  return `≈ $${groupWhole(text.slice(0, -precision))}.${text.slice(-precision)}`;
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

export function formatAgeMs(ageMs: number | null | undefined): string | null {
  if (ageMs === null || ageMs === undefined || !Number.isFinite(ageMs) || ageMs < 0) return null;
  if (ageMs < 1_000) return `${Math.trunc(ageMs)}ms`;
  if (ageMs < 60_000) return `${Math.trunc(ageMs / 1_000)}s`;
  if (ageMs < 3_600_000) return `${Math.trunc(ageMs / 60_000)}m`;
  if (ageMs < 86_400_000) return `${Math.trunc(ageMs / 3_600_000)}h`;
  return `${Math.trunc(ageMs / 86_400_000)}d`;
}

export function shortenMiddle(value: string, head = 12, tail = 6): string {
  if (value.length <= head + tail + 1) return value;
  return `${value.slice(0, head)}…${value.slice(-tail)}`;
}
