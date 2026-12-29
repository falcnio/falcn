import type { Metadata, Viewport } from "next";
import Link from "next/link";
import Script from "next/script";
import { Suspense } from "react";
import FxChip, { FxChipFallback } from "@/components/FxChip";
import { CompareTray, GlobalShortcuts, SiteNav, ThemeToggle } from "@/components/Chrome";
import { getDictionary } from "@/lib/i18n";
import "./globals.css";

export const metadata: Metadata = {
  title: {
    default: "Falcn — Telegram collectibles",
    template: "%s · Falcn",
  },
  description:
    "API-first data for Telegram collectible gifts, usernames and +888 numbers.",
};

export const viewport: Viewport = {
  themeColor: [
    { media: "(prefers-color-scheme: dark)", color: "#070b15" },
    { media: "(prefers-color-scheme: light)", color: "#eef1f8" },
  ],
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  const t = getDictionary("en");
  const nav = [
    { href: "/", label: t.collections },
    { href: "/search", label: t.searchPage },
    { href: "/usernames", label: t.usernames },
    { href: "/numbers", label: t.numbers },
    { href: "/coverage", label: t.coverage },
    { href: "/lookup", label: t.lookup },
    { href: "/developers", label: t.developers },
    { href: "/status", label: t.statusPage },
  ];
  return (
    <html lang="en" suppressHydrationWarning>
      <body>
        <Script id="theme-init" strategy="beforeInteractive">
          {`try{var t=localStorage.getItem("falcn-theme");if(t==='dark'||t==='light')document.documentElement.dataset.theme=t;}catch(e){}`}
        </Script>
        <link rel="preconnect" href="https://nft.fragment.com" crossOrigin="anonymous" />
        <header className="site-header">
          <div className="site-header-inner">
            <Link href="/" className="logo" aria-label="Falcn home">
              <span className="logo-mark" aria-hidden>
                <svg width="18" height="18" viewBox="0 0 24 24" fill="none" aria-hidden>
                  <path
                    d="M3 5.5 12 3l9 2.5-4.2 5.6a3.2 3.2 0 0 1-4.8 0L3 5.5Z"
                    fill="currentColor"
                    opacity="0.95"
                  />
                  <path d="M8 14.5 12 21l4-6.5-2.2 1.4a2 2 0 0 1-3.6 0L8 14.5Z" fill="currentColor" opacity="0.7" />
                </svg>
              </span>
              Falcn
            </Link>
            <SiteNav items={nav} />
            <Suspense fallback={<FxChipFallback />}>
              <FxChip />
            </Suspense>
            <ThemeToggle label={t.themeToggle} />
          </div>
        </header>
        <main className="mx-auto w-full max-w-6xl px-4 pb-24">
          <p className="preview-banner">
            <span className="live-dot" aria-hidden />
            {t.previewNotice}
          </p>
          {children}
        </main>
        <footer className="mx-auto w-full max-w-6xl px-4 pb-10">
          <div className="card mt-2 grid gap-6 sm:grid-cols-3 text-sm">
            <div>
              <p className="font-bold mb-2">Falcn</p>
              <p className="hint">{t.footer}</p>
              <p className="hint mt-2">
                <span className="kbd">/</span> {t.keyboardHint}
              </p>
            </div>
            <nav aria-label="Explore" className="flex flex-col gap-1.5">
              <p className="font-bold mb-1">{t.collections}</p>
              <Link className="hint hover:underline" href="/search">{t.searchPage}</Link>
              <Link className="hint hover:underline" href="/lookup">{t.lookup}</Link>
              <Link className="hint hover:underline" href="/compare">{t.compare}</Link>
              <Link className="hint hover:underline" href="/coverage">{t.coverage}</Link>
            </nav>
            <nav aria-label="Developers" className="flex flex-col gap-1.5">
              <p className="font-bold mb-1">{t.developers}</p>
              <Link className="hint hover:underline" href="/developers">{t.developers}</Link>
              <Link className="hint hover:underline" href="/backend/v1/schema">{t.openSchema}</Link>
              <Link className="hint hover:underline" href="/status">{t.systemStatus}</Link>
            </nav>
          </div>
        </footer>
        <CompareTray label={t.compare} clearLabel={t.clearCompare} />
        <GlobalShortcuts />
      </body>
    </html>
  );
}
