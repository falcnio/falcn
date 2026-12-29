// Compare tray state (plan §19.1: compare up to 4 items).
// Client-only: slugs live in localStorage, mirrored to a compare page
// via ?slugs= so links stay shareable. No account or server state.
export const COMPARE_KEY = "falcn:compare";
export const COMPARE_EVENT = "falcn-compare-change";
export const COMPARE_MAX = 4;

export function readCompare(): string[] {
  try {
    const raw = window.localStorage.getItem(COMPARE_KEY);
    const parsed = raw ? (JSON.parse(raw) as unknown) : [];
    return Array.isArray(parsed)
      ? parsed.filter((v): v is string => typeof v === "string").slice(0, COMPARE_MAX)
      : [];
  } catch {
    return [];
  }
}

export function toggleCompare(slug: string): { list: string[]; full: boolean } {
  const current = readCompare();
  let next: string[];
  let full = false;
  if (current.includes(slug)) {
    next = current.filter((s) => s !== slug);
  } else if (current.length >= COMPARE_MAX) {
    next = current;
    full = true;
  } else {
    next = [...current, slug];
  }
  try {
    window.localStorage.setItem(COMPARE_KEY, JSON.stringify(next));
  } catch {
    /* storage unavailable: tray falls back to in-page state via event detail */
  }
  window.dispatchEvent(new CustomEvent<string[]>(COMPARE_EVENT, { detail: next }));
  return { list: next, full };
}

export function clearCompare(): void {
  try {
    window.localStorage.removeItem(COMPARE_KEY);
  } catch {
    /* ignore */
  }
  window.dispatchEvent(new CustomEvent<string[]>(COMPARE_EVENT, { detail: [] }));
}

export function slugifyCompareHref(slugs: string[]): string {
  return slugs.length ? `/compare?slugs=${encodeURIComponent(slugs.join(","))}` : "/compare";
}
