// Telegram's card colours for a collectible username, as described by the
// project owner (2026-12-31): Java String.hashCode of the lower-cased name
// (without "@"), modulo 19, picks one of these palettes. The four values per
// palette are those observed on the gift backdrops of the same names.
export const USERNAME_PALETTES = [
  { name: "Light Olive", center: "#c2af64", edge: "#887e45", pattern: "#594c04", label: "#f5ebbc" },
  { name: "Amber", center: "#dab345", edge: "#b1802a", pattern: "#7a3100", label: "#ffedc7" },
  { name: "Malachite", center: "#95b457", edge: "#3d9755", pattern: "#046b06", label: "#c2efbe" },
  { name: "Emerald", center: "#78c585", edge: "#42a171", pattern: "#006532", label: "#b9f9d9" },
  { name: "Pacific Cyan", center: "#5abea6", edge: "#3d95ba", pattern: "#02648d", label: "#b6efff" },
  { name: "Navy Blue", center: "#6c9edd", edge: "#5c6ec9", pattern: "#1239a2", label: "#d3e1ff" },
  { name: "Electric Indigo", center: "#a980f3", edge: "#5b62d8", pattern: "#3722ab", label: "#d8d8ff" },
  { name: "Electric Purple", center: "#ca70c6", edge: "#9662d4", pattern: "#620fb4", label: "#ebceff" },
  { name: "Mexican Pink", center: "#e36692", edge: "#c9497c", pattern: "#750230", label: "#ffd6e6" },
  { name: "Fire Engine", center: "#f05f4f", edge: "#c43949", pattern: "#690009", label: "#ffb7a6" },
  { name: "Burgundy", center: "#a35e66", edge: "#6d414a", pattern: "#340307", label: "#e7bcc0" },
  { name: "Coral Red", center: "#da896b", edge: "#c4654f", pattern: "#891200", label: "#ffd9d2" },
  { name: "Steel Grey", center: "#97a2ac", edge: "#63727c", pattern: "#334552", label: "#dfe4e8" },
  { name: "Pine Green", center: "#6ba97c", edge: "#3e7970", pattern: "#0b4833", label: "#d8f5e5" },
  { name: "Chocolate", center: "#a46e58", edge: "#74443b", pattern: "#3e0a02", label: "#e4b6ac" },
  { name: "Black", center: "#363738", edge: "#0e0f0f", pattern: "#6c6868", label: "#8c8f91" },
  { name: "Indigo Dye", center: "#537991", edge: "#416479", pattern: "#031b29", label: "#c2dcee" },
  { name: "Neon Blue", center: "#7596f9", edge: "#6862e4", pattern: "#2828bc", label: "#cfddff" },
  { name: "Grape", center: "#9d74c1", edge: "#794da0", pattern: "#3e0a6b", label: "#e0bdfe" },
] as const;

export function usernamePalette(username: string) {
  const name = username.replace(/^@/, "").toLowerCase();
  let hash = 0;
  for (let i = 0; i < name.length; i++) hash = (Math.imul(hash, 31) + name.charCodeAt(i)) | 0;
  return USERNAME_PALETTES[((hash % 19) + 19) % 19];
}
