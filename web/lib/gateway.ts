// Server-only transport shared by SSR and the bounded browser proxy.
export function gatewayBase(): string {
  return (process.env.LOCHIN_API_URL ?? "http://127.0.0.1:8080").replace(/\/$/, "");
}

export function gatewayHeaders(input?: HeadersInit): Headers {
  const headers = new Headers(input);
  headers.set("Accept", "application/json");
  const key = process.env.LOCHIN_API_KEY;
  if (key) headers.set("X-API-Key", key);
  return headers;
}
