import { MarketingHeader, MarketingFooter } from "@/components/Marketing";
export default function PublicLayout({ children }: { children: React.ReactNode }) {
  return <><MarketingHeader /><main id="main-content" className="public-content marketing-width">{children}</main><MarketingFooter /></>;
}
