"use client";

import { useState } from "react";

export type TraitKind = "model" | "pattern" | "backdrop";
export type TraitOption = { name: string; count: number; colors?: Record<string, string> };

export const traitLabels: Record<TraitKind, string> = { model: "Model", pattern: "Pattern", backdrop: "Backdrop" };

// Shape API attributes for the pickers, most common first.
export function traitOptions(attributes: { kind: string; name: string; item_count: number; colors?: Record<string, string> }[]) {
  const found: Record<TraitKind, TraitOption[]> = { model: [], pattern: [], backdrop: [] };
  for (const a of attributes) found[a.kind as TraitKind]?.push({ name: a.name, count: a.item_count, colors: a.colors });
  for (const list of Object.values(found)) list.sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
  return found;
}

// Models and patterns use hotlinked artwork keyed by collection title; a
// backdrop is drawn from its own observed colors.
function Swatch({ kind, collection, option }: { kind: TraitKind; collection: string; option: TraitOption }) {
  const [failed, setFailed] = useState(false);
  if (kind === "backdrop") {
    const { center, edge } = option.colors ?? {};
    return <span className="trait-swatch trait-color" style={center ? { background: `radial-gradient(circle, ${center}, ${edge ?? center})` } : undefined} />;
  }
  if (!collection || failed) return <span className="trait-swatch" />;
  const path = [kind === "model" ? "model" : "symbol", collection, option.name].map(encodeURIComponent).join("/");
  return (
    <span className={"trait-swatch trait-" + kind}>
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img src={`https://api.changes.tg/${path}.png?size=64`} alt="" loading="lazy" decoding="async" width={28} height={28} onError={() => setFailed(true)} />
    </span>
  );
}

export default function TraitPicker({ kind, collection, options, selected, onChange }: {
  kind: TraitKind; collection: string; options: TraitOption[]; selected: string[]; onChange: (next: string[]) => void;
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
            <Swatch kind={kind} collection={collection} option={option} />
            <span className="trait-option-name">{option.name}</span>
            <small>{option.count.toLocaleString("en-US")}</small>
          </label>
        ))}
        {!shown.length && <p className="hint">No matches</p>}
      </div>
    </details>
  );
}
