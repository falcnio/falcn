"use client";

import { useState, type ReactNode } from "react";

export default function CopyButton({ text, className, label, children }: { text: string; className: string; label?: string; children: ReactNode }) {
  const [copied, setCopied] = useState(false);
  return (
    <button type="button" className={className} aria-label={label} onClick={() => {
      void navigator.clipboard?.writeText(text).then(() => {
        setCopied(true);
        setTimeout(() => setCopied(false), 1500);
      });
    }}>{copied ? "Copied" : children}</button>
  );
}
