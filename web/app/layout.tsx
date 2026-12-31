import type { Metadata, Viewport } from "next";
import Script from "next/script";
import "@fontsource/anton/latin-400.css";
import "@fontsource-variable/manrope";
import "@fontsource-variable/sora";
import "@fontsource-variable/newsreader";
import "./globals.css";

export const metadata: Metadata = {
  title: { default: "Falcn — Telegram gift explorer and API", template: "%s · Falcn" },
  icons: {
    icon: { url: "/falcn-mark.svg", type: "image/svg+xml", sizes: "any" },
    apple: { url: "/apple-icon.png", type: "image/png", sizes: "180x180" },
  },
  description: "Explore Telegram gifts, compare traits and saved listings, and build with the Falcn API.",
};
export const viewport: Viewport = { themeColor: "#000000" };

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return <html lang="en" suppressHydrationWarning><body>
    <Script id="theme-init" strategy="beforeInteractive">{`try{var t=localStorage.getItem("falcn-theme");if(t==='dark'||t==='light')document.documentElement.dataset.theme=t;}catch(e){}`}</Script>
    <a className="skip-link" href="#main-content">Skip to content</a>
    {children}
  </body></html>;
}
