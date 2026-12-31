"use client";

import { useState } from "react";

export default function AddressLine({ address }: { address: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <div className="address-line">
      <code title={address}>{address.slice(0, 8)}…{address.slice(-8)}</code>
      <button type="button" className="chip" onClick={() => {
        void navigator.clipboard?.writeText(address).then(() => {
          setCopied(true);
          setTimeout(() => setCopied(false), 1500);
        });
      }}>{copied ? "Copied" : "Copy"}</button>
      <a className="chip" href={"https://tonviewer.com/" + address} target="_blank" rel="noreferrer">Tonviewer ↗</a>
    </div>
  );
}
