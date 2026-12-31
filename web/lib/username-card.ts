import { createHash } from "node:crypto"; // server only

// A collectible username's colour is the colour of its picture on Fragment,
// which Telegram's apps show as the gift backdrop of the same look (see
// USERNAME_COLORS in Telegram-Android's FragmentUsernameBottomSheet).
//
// Fragment picks that colour as SHA-256(name) → first four bytes, little
// endian, modulo 20. Derived from the published pictures: 40 samples fitted
// it and 36 names not used for fitting all matched (2026-12-31). The palette
// values are those observed on the gift backdrops.
const palettes = {
  lightOlive: { name: "Light Olive", center: "#c2af64", edge: "#887e45", pattern: "#594c04", label: "#f5ebbc" },
  amber: { name: "Amber", center: "#dab345", edge: "#b1802a", pattern: "#7a3100", label: "#ffedc7" },
  malachite: { name: "Malachite", center: "#95b457", edge: "#3d9755", pattern: "#046b06", label: "#c2efbe" },
  emerald: { name: "Emerald", center: "#78c585", edge: "#42a171", pattern: "#006532", label: "#b9f9d9" },
  pacificCyan: { name: "Pacific Cyan", center: "#5abea6", edge: "#3d95ba", pattern: "#02648d", label: "#b6efff" },
  navyBlue: { name: "Navy Blue", center: "#6c9edd", edge: "#5c6ec9", pattern: "#1239a2", label: "#d3e1ff" },
  electricIndigo: { name: "Electric Indigo", center: "#a980f3", edge: "#5b62d8", pattern: "#3722ab", label: "#d8d8ff" },
  electricPurple: { name: "Electric Purple", center: "#ca70c6", edge: "#9662d4", pattern: "#620fb4", label: "#ebceff" },
  mexicanPink: { name: "Mexican Pink", center: "#e36692", edge: "#c9497c", pattern: "#750230", label: "#ffd6e6" },
  fireEngine: { name: "Fire Engine", center: "#f05f4f", edge: "#c43949", pattern: "#690009", label: "#ffb7a6" },
  burgundy: { name: "Burgundy", center: "#a35e66", edge: "#6d414a", pattern: "#340307", label: "#e7bcc0" },
  coralRed: { name: "Coral Red", center: "#da896b", edge: "#c4654f", pattern: "#891200", label: "#ffd9d2" },
  steelGrey: { name: "Steel Grey", center: "#97a2ac", edge: "#63727c", pattern: "#334552", label: "#dfe4e8" },
  pineGreen: { name: "Pine Green", center: "#6ba97c", edge: "#3e7970", pattern: "#0b4833", label: "#d8f5e5" },
  chocolate: { name: "Chocolate", center: "#a46e58", edge: "#74443b", pattern: "#3e0a02", label: "#e4b6ac" },
  black: { name: "Black", center: "#363738", edge: "#0e0f0f", pattern: "#6c6868", label: "#8c8f91" },
  indigoDye: { name: "Indigo Dye", center: "#537991", edge: "#416479", pattern: "#031b29", label: "#c2dcee" },
  neonBlue: { name: "Neon Blue", center: "#7596f9", edge: "#6862e4", pattern: "#2828bc", label: "#cfddff" },
  grape: { name: "Grape", center: "#9d74c1", edge: "#794da0", pattern: "#3e0a6b", label: "#e0bdfe" },
} as const;

// Indexed by Fragment's number; the comment is the label colour in its picture.
// Telegram's table has 19 names for these 20 colours, so 12 and 14 share one.
const byIndex = [
  palettes.malachite, // 0 #66a14d
  palettes.pineGreen, // 1 #288576
  palettes.neonBlue, // 2 #5863d1
  palettes.indigoDye, // 3 #377e8a
  palettes.lightOlive, // 4 #998655
  palettes.electricIndigo, // 5 #8d66e3
  palettes.black, // 6 #111518
  palettes.steelGrey, // 7 #6f7d8a
  palettes.burgundy, // 8 #984d4b
  palettes.coralRed, // 9 #d47650
  palettes.fireEngine, // 10 #e06054
  palettes.electricPurple, // 11 #bd66da
  palettes.emerald, // 12 #3ba76e
  palettes.pacificCyan, // 13 #14acb9
  palettes.emerald, // 14 #43a34e
  palettes.amber, // 15 #c49a3f
  palettes.chocolate, // 16 #7a6147
  palettes.grape, // 17 #73589a
  palettes.navyBlue, // 18 #368deb
  palettes.mexicanPink, // 19 #d35e9e
];

export function usernamePalette(username: string) {
  const name = username.replace(/^@/, "").toLowerCase();
  return byIndex[createHash("sha256").update(name).digest().readUInt32LE(0) % 20];
}
