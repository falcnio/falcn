import type { Metadata } from "next";
import Link from "next/link";
import { getDictionary } from "@/lib/i18n";
import "./globals.css";

export const metadata: Metadata = {
  title: "Falcn — Telegram collectibles",
  description:
    "API-first data for Telegram collectible gifts, usernames and +888 numbers.",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  const t = getDictionary("en");
  return (
    <html lang="en">
      <body>
        <header className="mx-auto flex w-full max-w-6xl flex-wrap items-center gap-4 px-4 py-4">
          <Link href="/" className="text-xl font-bold">
            Falcn
          </Link>
          <nav className="flex gap-4 text-sm" aria-label="Primary">
            <Link href="/">{t.collections}</Link>
            <Link href="/usernames">{t.usernames}</Link>
            <Link href="/numbers">{t.numbers}</Link>
            <Link href="/coverage">{t.coverage}</Link>
          </nav>
        </header>
        <main className="mx-auto w-full max-w-6xl px-4 pb-16">
          <p className="mb-5 rounded-lg border border-current/15 px-4 py-3 text-xs opacity-70">{t.previewNotice}</p>
          {children}
        </main>
        <footer className="mx-auto w-full max-w-6xl px-4 pb-8 text-sm opacity-70">
          <p>{t.footer}</p>
        </footer>
      </body>
    </html>
  );
}
