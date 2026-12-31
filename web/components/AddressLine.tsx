"use client";

import { useState } from "react";

// A TON address with copy and explorer actions. `full` shows every character.
export default function AddressLine({ address, full = false }: { address: string; full?: boolean }) {
  const [copied, setCopied] = useState(false);
  const short = `${address.slice(0, 6)}…${address.slice(-6)}`;
  return (
    <div className={full ? "wallet-full" : "address-line"}>
      <code title={address}>
        <a href={"https://tonviewer.com/" + address} target="_blank" rel="noreferrer">{full ? address : short}</a>
      </code>
      <span className="address-line">
        <button type="button" className="chip" onClick={() => {
          void navigator.clipboard?.writeText(address).then(() => {
            setCopied(true);
            setTimeout(() => setCopied(false), 1500);
          });
        }}>{copied ? "Copied" : "Copy"}</button>
        {full && <a className="chip" href={"https://tonviewer.com/" + address} target="_blank" rel="noreferrer">Tonviewer ↗</a>}
      </span>
    </div>
  );
}
