"use client";

import { useActionState } from "react";
import { createKeyAction, revokeKeyAction, type CreateState } from "@/app/(workspace)/account/actions";
import CopyButton from "@/components/CopyButton";

export default function KeyManager({ keys }: { keys: { id: string; name: string; prefix: string; created: string }[] }) {
  const [state, create, pending] = useActionState<CreateState, FormData>(createKeyAction, {});
  return (
    <>
      {state.secret && (
        <div className="account-secret" role="status">
          <p><strong>Copy your key now.</strong> It is shown only once.</p>
          <code>{state.secret}</code>
          <CopyButton text={state.secret} className="button button-primary button-sm">Copy key</CopyButton>
        </div>
      )}
      {keys.length ? (
        <ul className="account-keys">
          {keys.map((key) => (
            <li key={key.id}>
              <div><strong>{key.name}</strong><code>{key.prefix}…</code><small>{`Made ${key.created}`}</small></div>
              <form action={revokeKeyAction} onSubmit={(event) => { if (!window.confirm(`Delete “${key.name}”? Programs using it will stop working.`)) event.preventDefault(); }}>
                <input type="hidden" name="id" value={key.id} />
                <button type="submit" className="button button-sm">Delete</button>
              </form>
            </li>
          ))}
        </ul>
      ) : <p className="hint">You have no keys yet.</p>}
      {keys.length < 3 && (
        <form action={create} className="account-create">
          <input name="name" className="text-input" required maxLength={64} placeholder="Name your key, such as My bot" aria-label="Key name" />
          <button type="submit" className="button button-primary" disabled={pending}>{pending ? "Creating…" : "Create key"}</button>
        </form>
      )}
      {state.error && <p className="account-error" role="alert">{state.error}</p>}
    </>
  );
}
