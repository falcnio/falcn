import Link from "next/link";
import { GitHubIcon } from "./Icons";

export function Brand() {
  return <Link href="/" className="brand" aria-label="Falcn home">
    <span className="brand-mark" aria-hidden="true" />
    falc<span>n</span>
  </Link>;
}

export function MarketingHeader({ home = false }: { home?: boolean }) {
  return <header className="marketing-header"><div className="marketing-width marketing-header-inner">
    <Brand />
    <nav aria-label="Primary">
      <Link href="/" aria-current={home ? "page" : undefined}>Home</Link>
      <Link href="/developers" prefetch={false}>Docs</Link>
      <Link href="/collections" prefetch={false}>Explore</Link>
    </nav>
    <Link className="button header-login" href="/login" prefetch={false} aria-label="Sign in with GitHub">
      <GitHubIcon width="17" /><span>Sign in</span>
    </Link>
  </div></header>;
}

export function MarketingFooter() {
  return <footer className="marketing-footer marketing-width">
    <nav aria-label="Footer"><Link href="/coverage" prefetch={false}>Coverage</Link><Link href="/status" prefetch={false}>Status</Link><Link href="/developers" prefetch={false}>API docs</Link></nav>
  </footer>;
}
