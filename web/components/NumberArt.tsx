"use client";

import { useState } from "react";

// The official artwork from a number's on-chain metadata, hotlinked.
export default function NumberArt({ value, label }: { value: string; label: string }) {
  const [failed, setFailed] = useState(false);
  return (
    <span className="name-art">
      {failed ? <span className="name-art-fallback">{label}</span> : (
        // eslint-disable-next-line @next/next/no-img-element
        <img src={`https://nft.fragment.com/number/${encodeURIComponent(value)}.webp`} alt={label} loading="lazy"
          decoding="async" referrerPolicy="no-referrer" onError={() => setFailed(true)} />
      )}
    </span>
  );
}
