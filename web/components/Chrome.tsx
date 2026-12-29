"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useState } from "react";
import {
  readCompare,
  clearCompare,
  slugifyCompareHref,
  COMPARE_EVENT,
  COMPARE_MAX,
} from "@/lib/compare";

export function ThemeToggle({ label }: { label: string }) {
  const [dark, setDark] = useState<boolean | null>(null);
  useEffect(() => {
    const stored = window.localStorage.getItem("falcn-theme");
    const isDark =
      stored === "dark" ||
      (!stored && window.matchMedia("(prefers-color-scheme: dark)").matches);
    setDark(isDark);
  }, []);
  return (
    <button
      type="button"
      className="icon-button"
      aria-label={label}
      aria-pressed={dark ?? undefined}
      onClick={() => {
        const next = !(document.documentElement.dataset.theme === "dark" ||
          (!document.documentElement.dataset.theme && window.matchMedia("(prefers-color-scheme: dark)").matches));
        document.documentElement.dataset.theme = next ? "dark" : "light";
        try {
          window.localStorage.setItem("falcn-theme", next ? "dark" : "light");
        } catch {
          /* ignore */
        }
        setDark(next);
      }}
    >
      {dark === null ? "◐" : dark ? "☀" : "☾"}
    </button>
  );
}

// Fixed compare tray: appears when ≥1 item is selected anywhere.
export function CompareTray({ label, clearLabel }: { label: string; clearLabel: string }) {
  const [slugs, setSlugs] = useState<string[]>([]);
  useEffect(() => {
    const sync = () => setSlugs(readCompare());
    sync();
    const onChange = (e: Event) => {
      const detail = (e as CustomEvent<string[]>).detail;
      setSlugs(Array.isArray(detail) ? detail.slice(0, COMPARE_MAX) : readCompare());
    };
    window.addEventListener(COMPARE_EVENT, onChange);
    window.addEventListener("storage", sync);
    return () => {
      window.removeEventListener(COMPARE_EVENT, onChange);
      window.removeEventListener("storage", sync);
    };
  }, []);
  if (!slugs.length) return null;
  return (
    <div className="compare-tray fade-up" role="region" aria-label={label}>
      <span>
        {label} · {slugs.length}/{COMPARE_MAX}
      </span>
      <Link href={slugifyCompareHref(slugs)} className="button button-primary button-sm">
        {label} →
      </Link>
      <button type="button" className="button button-ghost button-sm" onClick={clearCompare}>
        {clearLabel}
      </button>
    </div>
  );
}

export function SiteNav({ items }: { items: { href: string; label: string }[] }) {
  const pathname = usePathname();
  return (
    <nav className="main-nav" aria-label="Primary">
      {items.map((item) => {
        const active =
          item.href === "/"
            ? pathname === "/"
            : pathname === item.href || pathname.startsWith(`${item.href}/`);
        return (
          <Link
            key={item.href}
            href={item.href}
            className="nav-link"
            aria-current={active ? "page" : undefined}
          >
            {item.label}
          </Link>
        );
      })}
    </nav>
  );
}

// Keyboard shortcuts (plan §19.1): "/" focuses search, "?" is left to
// the browser. Never hijacks typing in form fields.
export function GlobalShortcuts() {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      const typing =
        target &&
        (target.tagName === "INPUT" ||
          target.tagName === "TEXTAREA" ||
          target.tagName === "SELECT" ||
          target.isContentEditable);
      if (e.key === "/" && !typing && !e.metaKey && !e.ctrlKey && !e.altKey) {
        e.preventDefault();
        const input = document.querySelector<HTMLInputElement>("[data-search-input]");
        if (input) input.focus();
        else window.location.assign("/search");
      }
      if (e.key === "Escape" && target instanceof HTMLElement) target.blur();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  return null;
}
