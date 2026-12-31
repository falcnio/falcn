"use client";

import { useState } from "react";

export type TraitKind = "model" | "pattern" | "backdrop";
export type TraitOption = { name: string; count: number; colors?: Record<string, string>; image?: string | null };

export const traitLabels: Record<TraitKind, string> = { model: "Model", pattern: "Pattern", backdrop: "Backdrop" };

// Shape API attributes for the pickers, most common first.
export function traitOptions(attributes: { kind: string; name: string; item_count: number; colors?: Record<string, string>; media?: { image_url: string | null } }[]) {
  const found: Record<TraitKind, TraitOption[]> = { model: [], pattern: [], backdrop: [] };
  for (const a of attributes) found[a.kind as TraitKind]?.push({ name: a.name, count: a.item_count, colors: a.colors, image: a.media?.image_url });
  for (const list of Object.values(found)) list.sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
  return found;
}

// Models and patterns show our copy of their art; a backdrop is drawn from
// its own observed colors.
function Swatch({ kind, option }: { kind: TraitKind; option: TraitOption }) {
  const [failed, setFailed] = useState(false);
  if (kind === "backdrop") {
    const { center, edge } = option.colors ?? {};
    return <span className="trait-swatch trait-color" style={center ? { background: `radial-gradient(circle, ${center}, ${edge ?? center})` } : undefined} />;
  }
  if (!option.image || failed) return <span className="trait-swatch" />;
  return (
    <span className={"trait-swatch trait-" + kind}>
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img src={`/api${option.image}`} alt="" loading="lazy" decoding="async" width={28} height={28} onError={() => setFailed(true)} />
    </span>
  );
}

export default function TraitPicker({ kind, options, selected, onChange }: {
  kind: TraitKind; options: TraitOption[]; selected: string[]; onChange: (next: string[]) => void;
}) {
  const [term, setTerm] = useState("");
  const label = traitLabels[kind];
  const find = `Search ${label.toLowerCase()}s`;
  const shown = options.filter(option => option.name.toLowerCase().includes(term.toLowerCase()));
  return (
    <details className="trait-picker" open>
      <summary>{label}<span>{selected.length ? `${selected.length} of ${options.length}` : options.length}</span></summary>
      <input type="search" className="trait-search" value={term} onChange={e => setTerm(e.target.value)}
        onKeyDown={e => { if (e.key === "Enter") e.preventDefault(); }} placeholder={find + "…"} aria-label={find} />
      {selected.length > 0 && <button type="button" className="trait-clear" onClick={() => onChange([])}>Clear {selected.length} selected</button>}
      <div className="trait-options">
        {shown.map(option => (
          <label key={option.name}>
            <input type="checkbox" name={kind} value={option.name} checked={selected.includes(option.name)}
              onChange={e => onChange(e.target.checked ? [...selected, option.name] : selected.filter(n => n !== option.name))} />
            <Swatch kind={kind} option={option} />
            <span className="trait-option-name">{option.name}</span>
            <small>{option.count.toLocaleString("en-US")}</small>
          </label>
        ))}
        {!shown.length && <p className="hint">No matches</p>}
      </div>
    </details>
  );
}
