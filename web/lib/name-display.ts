export type NameKind = "username" | "number";

export function formatNumberDisplay(value: string): string {
  if (value.startsWith("888") && value.length === 11) {
    return `+${value.slice(0, 3)} ${value.slice(3, 7)} ${value.slice(7)}`;
  }
  // The short numbers, as Fragment writes them: +888 8 666.
  if (value.startsWith("888") && value.length === 7) {
    return `+888 ${value.slice(3, 4)} ${value.slice(4)}`;
  }
  return `+${value}`;
}

export function nameDisplay(kind: NameKind, value: string): string {
  return kind === "username" ? `@${value}` : formatNumberDisplay(value);
}

export function formatDay(iso: string | null | undefined): string {
  const date = iso ? new Date(iso) : null;
  return date && !Number.isNaN(date.getTime())
    ? date.toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" })
    : "—";
}
