"use client";

import Link from "next/link";
import { usePathname, useSearchParams } from "next/navigation";
import { useEffect, useSyncExternalStore, type ComponentProps } from "react";

// Filters live in list URLs, but the site's own links point at the bare pages.
// This remembers, per browser tab, how each page was last filtered.
const key = "falcn:views";
const changed = "falcn:views-changed";

type Views = { last?: string; pages?: Record<string, string> };

function read(): string {
  try { return window.sessionStorage.getItem(key) ?? ""; } catch { return ""; }
}

function parse(raw: string): Views {
  try { return (JSON.parse(raw) as Views | null) ?? {}; } catch { return {}; }
}

function subscribe(notify: () => void) {
  window.addEventListener(changed, notify);
  return () => window.removeEventListener(changed, notify);
}

// Empty on the server and during hydration, so links first render unfiltered.
function useViews(): Views {
  return parse(useSyncExternalStore(subscribe, read, () => ""));
}

// "lookup" makes a names page open an exact match at once. Remembered, it would
// send the visitor straight back to the page they are leaving.
function withoutLookup(url: string): string {
  const [path, query = ""] = url.split("?");
  const params = new URLSearchParams(query);
  if (!params.has("lookup")) return url;
  params.delete("lookup");
  return params.size ? `${path}?${params}` : path;
}

// Gift pages are left out: "last" stays the page the gift was opened from.
export function RememberView() {
  const pathname = usePathname();
  const query = useSearchParams().toString();
  useEffect(() => {
    if (pathname.startsWith("/items/")) return;
    const url = withoutLookup(query ? `${pathname}?${query}` : pathname);
    const pages = { ...parse(read()).pages, [pathname]: url };
    try { window.sessionStorage.setItem(key, JSON.stringify({ last: url, pages })); } catch { return; }
    window.dispatchEvent(new Event(changed));
  }, [pathname, query]);
  return null;
}

// A link to a page as it was last filtered. On that page itself it stays bare,
// so clicking the current menu entry still starts over.
export function RememberedLink({ href, ...props }: Omit<ComponentProps<typeof Link>, "href"> & { href: string }) {
  const pathname = usePathname();
  const { pages } = useViews();
  return <Link {...props} href={pathname === href ? href : withoutLookup(pages?.[href] ?? href)} />;
}

// The way back from a gift: to the search results it was opened from, or else
// to its collection.
export function ItemBackLink({ href, name }: { href: string; name: string }) {
  const { last, pages } = useViews();
  const fromSearch = last === "/search" || last?.startsWith("/search?");
  return (
    <Link href={fromSearch && last ? last : pages?.[href] ?? href} prefetch={false} className="breadcrumb fade-up">
      ← {fromSearch ? "Search results" : name}
    </Link>
  );
}
