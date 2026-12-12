import type { NextConfig } from "next";

// The web tier is a thin SSR client of the public API (ADR 0041, plan
// §11.1): server components fetch LOCHIN_API_URL directly, and browser
// islands fetch the same-origin /backend/* rewrite below so no API key
// or CORS handling ever reaches the client.
const apiBase = (process.env.LOCHIN_API_URL ?? "http://127.0.0.1:8080").replace(/\/$/, "");

const nextConfig: NextConfig = {
  output: "standalone",
  images: {
    remotePatterns: [{ protocol: "https", hostname: "nft.fragment.com" }],
  },
  async rewrites() {
    return [
      {
        source: "/backend/:path*",
        destination: `${apiBase}/:path*`,
      },
    ];
  },
};

export default nextConfig;
