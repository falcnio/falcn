import type { components } from "@/lib/api-types";
import { gatewayBase, gatewayHeaders } from "@/lib/gateway";

// Server only: the gateway trusts Falcn-Owner because this call carries the
// server's key. The owner must come from the verified session, never a form.
export type AccountKeys = components["schemas"]["AccountKeys"];

async function call(owner: string, path: string, method = "GET", body?: unknown): Promise<Response | null> {
  const headers = gatewayHeaders();
  headers.set("Falcn-Owner", owner);
  if (body !== undefined) headers.set("Content-Type", "application/json");
  try {
    return await fetch(`${gatewayBase()}${path}`, {
      method, headers, body: body === undefined ? undefined : JSON.stringify(body),
      cache: "no-store", redirect: "error", signal: AbortSignal.timeout(7_000),
    });
  } catch {
    return null;
  }
}

export async function listKeys(owner: string): Promise<AccountKeys | null> {
  const response = await call(owner, "/v1/account/keys");
  return response?.ok ? ((await response.json()) as AccountKeys) : null;
}

export async function createKey(owner: string, name: string): Promise<{ secret: string } | { error: string }> {
  const response = await call(owner, "/v1/account/keys", "POST", { name });
  if (response?.status === 201) return { secret: ((await response.json()) as { secret: string }).secret };
  if (response?.status === 409) return { error: "You already have 3 keys. Delete one first." };
  if (response?.status === 400) return { error: "Give the key a name of 1 to 64 characters." };
  return { error: "The key could not be made. Try again." };
}

export async function revokeKey(owner: string, id: string): Promise<void> {
  await call(owner, `/v1/account/keys/${encodeURIComponent(id)}`, "DELETE");
}
