import type { CSSProperties } from "react";
import { usernamePalette } from "@/lib/username-card";

// The scattered signs on Telegram's collectible card, drawn on a 360 × 200 field.
const signs = {
  plane: "M2 11 22 3l-4 18-6-4-3 4-1-6 10-9-12 8z",
  crown: "M3 8l5 4 4-7 4 7 5-4-2 11H5z",
  star: "M12 3l2.7 5.7 6.3.8-4.6 4.4 1.2 6.2-5.6-3.1-5.6 3.1 1.2-6.2L3 9.5l6.3-.8z",
  gem: "M6 5h12l4 5-10 10L2 10z",
  spark: "M12 4l1.8 6.2L20 12l-6.2 1.8L12 20l-1.8-6.2L4 12l6.2-1.8z",
};
const field: [keyof typeof signs, number, number, number][] = [
  ["gem", 172, 26, 1], ["crown", 104, 40, .9], ["plane", 246, 38, .95], ["star", 58, 74, .85], ["spark", 300, 20, .6],
  ["star", 296, 78, .9], ["plane", 30, 36, .7], ["gem", 322, 46, .7], ["crown", 28, 118, .7], ["spark", 40, 162, .9],
  ["star", 94, 150, 1], ["plane", 176, 170, .95], ["gem", 262, 152, .9], ["crown", 322, 122, .8], ["spark", 138, 14, .5],
  ["spark", 222, 182, .5], ["gem", 70, 184, .6], ["star", 326, 176, .65],
];

export default function UsernameCard({ username, bare = false }: { username: string; bare?: boolean }) {
  const palette = usernamePalette(username);
  const label = `@${username}`;
  const style = {
    "--card-label": palette.label,
    "--card-chars": label.length,
    background: `radial-gradient(circle at 50% 42%, ${palette.center}, ${palette.edge} 62%)`,
  } as CSSProperties;
  return (
    <span className={bare ? "username-card username-card-bare" : "username-card"} style={style} role="img"
      aria-label={`${label}, collectible username card`}>
      {bare ? <span aria-hidden="true">@</span> : (
        <>
          <svg viewBox="0 0 360 200" preserveAspectRatio="xMidYMid slice" fill={palette.pattern} aria-hidden="true">
            {field.map(([sign, x, y, scale], i) => (
              <path key={i} d={signs[sign]} transform={`translate(${x} ${y}) scale(${scale}) translate(-12 -12)`} style={{ "--i": i } as CSSProperties} />
            ))}
          </svg>
          <span className="username-card-name" aria-hidden="true">{label}</span>
          <span className="username-card-label" aria-hidden="true">Telegram username</span>
        </>
      )}
    </span>
  );
}
