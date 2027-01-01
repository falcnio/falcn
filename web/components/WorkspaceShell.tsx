"use client";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { Suspense, useEffect, useState } from "react";
import { RememberedLink, RememberView } from "./ListMemory";
import { Brand } from "./Marketing";
import GitHubAvatar from "./GitHubAvatar";
import { Icon, type IconName } from "@/components/Icons";
import { CompareTray, GlobalShortcuts, ThemeToggle } from "@/components/Chrome";

const navigation: { href: string; label: string; icon: IconName }[] = [
  { href: "/collections", label: "Collections", icon: "grid" },
  { href: "/search", label: "Search gifts", icon: "search" },
  { href: "/usernames", label: "Usernames", icon: "at" },
  { href: "/numbers", label: "+888 numbers", icon: "hash" },
  { href: "/compare", label: "Compare", icon: "compare" },
  { href: "/lookup", label: "Batch lookup", icon: "gift" },
  { href: "/docs", label: "API docs", icon: "code" },
  { href: "/account", label: "API key", icon: "at" },
];

export function WorkspaceShell({ children, username, image, signOutAction, syntheticPreview = false }: {
  children: React.ReactNode;
  username: string;
  image?: string | null;
  signOutAction: () => Promise<void>;
  syntheticPreview?: boolean;
}) {
  const pathname = usePathname();
  const [open, setOpen] = useState(false);
  const active = navigation.find((item) => pathname === item.href || pathname.startsWith(`${item.href}/`));
  useEffect(() => {
    const close = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    if (open) window.addEventListener("keydown", close);
    return () => window.removeEventListener("keydown", close);
  }, [open]);
  return <div className="workspace">
    <header className="workspace-topbar">
      <div className="workspace-bar">
        <Brand />
        <button className="icon-button mobile-menu" aria-label={open ? "Close navigation" : "Open navigation"}
          aria-expanded={open} aria-controls="workspace-navigation" onClick={() => setOpen(!open)}>
          {open ? "×" : "☰"}
        </button>
        {open && <button className="nav-backdrop" aria-label="Dismiss menu" onClick={() => setOpen(false)} />}
        <nav id="workspace-navigation" className={open ? "is-open" : ""} aria-label="Workspace">
          {navigation.map(item => <RememberedLink key={item.href} href={item.href} prefetch={false}
            aria-current={active?.href === item.href ? "page" : undefined} onClick={() => setOpen(false)}>
            <Icon name={item.icon} />{item.label}
          </RememberedLink>)}
        </nav>
        <div className="topbar-actions">
          <ThemeToggle label="Toggle theme" />
          <Link href="/account" prefetch={false} className="user-avatar" title={`${username}: account and API keys`} aria-label={`Signed in as ${username}. Account and API keys`}>
            <GitHubAvatar name={username} image={image} />
          </Link>
          <form action={signOutAction}><button className="icon-button" aria-label="Sign out" title="Sign out"><Icon name="logout" width="17" /></button></form>
        </div>
      </div>
    </header>
    <div className="workspace-body">
      <main id="main-content" className="workspace-content">
        <div className="workspace-notice">
          {syntheticPreview ? "Synthetic design preview · Sample records only" : "Saved observations · Check marketplace prices before trading"}
        </div>
        {children}
      </main>
      <footer className="workspace-footer"><span>Falcn · Telegram collectibles</span><Link href="/coverage" prefetch={false}>Coverage</Link><Link href="/status" prefetch={false}>Status</Link></footer>
    </div>
    <Suspense fallback={null}><RememberView /></Suspense>
    <CompareTray label="Compare" clearLabel="Clear" /><GlobalShortcuts />
  </div>;
}
