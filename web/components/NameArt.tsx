"use client";

import { useState, type CSSProperties } from "react";
import { usernamePalette } from "@/lib/username-card";

// Usernames get Telegram's collectible card, coloured from the name itself.
// Numbers show the official artwork from their on-chain metadata, hotlinked.
export default function NameArt({ kind, value, label }: { kind: "username" | "number"; value: string; label: string }) {
  const [failed, setFailed] = useState(false);
  if (kind === "username") {
    const palette = usernamePalette(value);
    const ornament = encodeURIComponent(
      `<svg xmlns="http://www.w3.org/2000/svg" width="44" height="44"><text x="11" y="17" font-family="sans-serif" font-size="14" fill="${palette.pattern}" text-anchor="middle">@</text><text x="33" y="39" font-family="sans-serif" font-size="14" fill="${palette.pattern}" text-anchor="middle">@</text></svg>`,
    );
    const style = {
      "--card-label": palette.label,
      "--card-chars": label.length,
      "--card-ornament": `url("data:image/svg+xml,${ornament}")`,
      background: `radial-gradient(circle at 50% 45%, ${palette.center}, ${palette.edge} 78%)`,
    } as CSSProperties;
    return (
      <span className="name-art username-card" style={style} role="img" aria-label={`${label}, ${palette.name} collectible username card`}>
        <span className="username-card-name" aria-hidden="true">{label}</span>
        <span className="username-card-label" aria-hidden="true">Collectible username</span>
      </span>
    );
  }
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
