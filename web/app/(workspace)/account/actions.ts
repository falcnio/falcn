"use server";

import { revalidatePath } from "next/cache";
import { getSession } from "@/auth";
import { createKey, revokeKey } from "@/lib/account";

async function owner(): Promise<string> {
  const id = (await getSession())?.user?.id;
  if (!id || !/^[1-9][0-9]{0,18}$/.test(id)) throw new Error("Sign in again.");
  return `github:${id}`;
}

export type CreateState = { secret?: string; error?: string };

export async function createKeyAction(_previous: CreateState, form: FormData): Promise<CreateState> {
  const result = await createKey(await owner(), String(form.get("name") ?? "").trim());
  revalidatePath("/account");
  return result;
}

export async function revokeKeyAction(form: FormData): Promise<void> {
  await revokeKey(await owner(), String(form.get("id") ?? ""));
  revalidatePath("/account");
}
