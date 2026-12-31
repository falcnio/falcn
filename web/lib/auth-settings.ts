// Server-only configuration. Authentication has no development bypass.
export function authConfigured(): boolean {
  const { AUTH_SECRET, AUTH_GITHUB_ID, AUTH_GITHUB_SECRET, AUTH_URL } = process.env;
  if (!AUTH_SECRET || AUTH_SECRET.trim().length < 32 || !AUTH_GITHUB_ID || !AUTH_GITHUB_SECRET || !AUTH_URL) return false;
  try {
    const url = new URL(AUTH_URL);
    const local = ["localhost", "127.0.0.1", "[::1]"].includes(url.hostname);
    return (url.protocol === "https:" || (local && url.protocol === "http:")) &&
      url.pathname === "/" && !url.search && !url.hash && !url.username && !url.password;
  } catch { return false; }
}

export function safeReturnTo(value: unknown): string {
  if (typeof value !== "string" || value.length > 2048 || !value.startsWith("/") || value.startsWith("//") || /[\\\x00-\x1f]/.test(value)) return "/collections";
  const url = new URL(value, "https://falcn.invalid");
  if (url.origin !== "https://falcn.invalid" || !/^\/(collections|items|search|lookup|compare|usernames|numbers|developers|account)(\/|$)/.test(url.pathname)) return "/collections";
  return url.pathname + url.search;
}
