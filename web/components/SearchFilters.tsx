"use client";

import Link from "next/link";
import { useEffect, useState, useTransition, type FormEvent } from "react";
import { useRouter } from "next/navigation";
import type { CollectionGrid } from "@/lib/api";
import Dropdown from "./Dropdown";

export type TraitKind = "model" | "pattern" | "backdrop";
export type TraitOption = { name: string; count: number };
export type FilterValues = {
  collection: string;
  listed: string;
  currency: string;
  sort: string;
  num_min: string;
  num_max: string;
  counts: string;
  model: string[];
  pattern: string[];
  backdrop: string[];
  market: string[];
};

const traitLabels: Record<TraitKind, string> = { model: "Model", pattern: "Pattern", backdrop: "Backdrop" };
const markets = [["telegram", "Telegram"], ["getgems", "Getgems"], ["fragment", "Fragment"]] as const;
const sorts = [
  [":", "Default order"], ["num:asc", "Number: low to high"], ["num:desc", "Number: high to low"],
  ["listing.price.stars:asc", "Cheapest in Stars"], ["listing.price.stars:desc", "Most expensive in Stars"],
  ["listing.price.gram:asc", "Cheapest in GRAM"], ["listing.price.gram:desc", "Most expensive in GRAM"],
  ["listing.price.usd:asc", "Cheapest in USD"], ["listing.price.usd:desc", "Most expensive in USD"],
] as const;

function toQuery(values: FilterValues): string {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(values)) {
    const text = Array.isArray(value) ? value.join(",") : value;
    if (text && text !== ":") params.set(key, text);
  }
  return params.toString();
}

function Segmented({ name, label, value, options, onSelect }: {
  name: string; label: string; value: string;
  options: readonly (readonly [string, string])[]; onSelect: (value: string) => void;
}) {
  return (
    <fieldset className="filter-group">
      <legend className="field-label">{label}</legend>
      <div className="segmented">
        {options.map(([option, text]) => (
          <label key={option}>
            <input type="radio" name={name} value={option} checked={value === option} onChange={() => onSelect(option)} />
            <span>{text}</span>
          </label>
        ))}
      </div>
    </fieldset>
  );
}

function TraitPicker({ kind, options, selected, onChange }: {
  kind: TraitKind; options: TraitOption[]; selected: string[]; onChange: (next: string[]) => void;
}) {
  const [term, setTerm] = useState("");
  const shown = options.filter(option => option.name.toLowerCase().includes(term.toLowerCase()));
  return (
    <details className="trait-picker">
      <summary>{traitLabels[kind]}<span>{selected.length ? selected.length + " selected" : "Any"}</span></summary>
      {options.length > 8 && <input type="search" className="text-input" value={term} onChange={e => setTerm(e.target.value)}
        onKeyDown={e => { if (e.key === "Enter") e.preventDefault(); }}
        placeholder={"Find a " + traitLabels[kind].toLowerCase()} aria-label={"Find a " + traitLabels[kind].toLowerCase()} />}
      <div className="trait-options">
        {shown.map(option => (
          <label key={option.name}>
            <input type="checkbox" name={kind} value={option.name} checked={selected.includes(option.name)}
              onChange={e => onChange(e.target.checked ? [...selected, option.name] : selected.filter(n => n !== option.name))} />
            <span>{option.name}</span>
            <small>{option.count.toLocaleString("en-US")}</small>
          </label>
        ))}
        {!shown.length && <p className="hint">No matches</p>}
      </div>
    </details>
  );
}

// Every choice applies at once and lives in the URL. Without JavaScript the
// same form submits normally.
export default function SearchFilters({ initial, traits }: {
  initial: FilterValues;
  traits: Record<TraitKind, TraitOption[]> | null;
}) {
  const router = useRouter();
  const [pending, start] = useTransition();
  const [values, setValues] = useState(initial);
  const [collections, setCollections] = useState<CollectionGrid["collections"]>([]);
  const [open, setOpen] = useState(false);
  const serialized = JSON.stringify(initial);
  useEffect(() => { setValues(JSON.parse(serialized) as FilterValues); }, [serialized]);

  useEffect(() => {
    const controller = new AbortController();
    fetch("/backend/v1/collections:grid", { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(17_000)]) })
      .then(r => (r.ok ? (r.json() as Promise<CollectionGrid>) : null))
      .then(data => { if (data) setCollections([...data.collections].sort((a, b) => (a.title || a.id).localeCompare(b.title || b.id))); })
      .catch(() => { /* The current choice stays selectable. */ });
    return () => controller.abort();
  }, []);

  function apply(next: FilterValues) {
    setValues(next);
    const query = toQuery(next);
    start(() => router.push(query ? "/search?" + query : "/search", { scroll: false }));
  }
  const set = (patch: Partial<FilterValues>) => apply({ ...values, ...patch });
  function submit(event: FormEvent) {
    event.preventDefault();
    apply(values);
  }
  // Trait names belong to one collection; changing it clears them.
  const sameCollection = values.collection === initial.collection;
  const active = [values.collection, values.listed, values.currency, values.num_min, values.num_max].filter(Boolean).length
    + values.model.length + values.pattern.length + values.backdrop.length + values.market.length;

  return (
    <form action="/search" className="search-filters" aria-label="Filters" aria-busy={pending} onSubmit={submit}>
      <button type="button" className="button filters-toggle" aria-expanded={open} onClick={() => setOpen(!open)}>
        Filters{active ? " (" + active + ")" : ""}
      </button>
      <div className="filters-body" data-open={open}>
        {values.counts && <input type="hidden" name="counts" value={values.counts} />}
        <div className="filter-group">
          <label htmlFor="search-collection" className="field-label">Collection</label>
          <Dropdown id="search-collection" name="collection" value={values.collection}
            onChange={collection => set({ collection, model: [], pattern: [], backdrop: [] })}
            options={[
              { value: "", label: "All collections" },
              ...(values.collection && !collections.some(c => c.id === values.collection) ? [{ value: values.collection, label: values.collection }] : []),
              ...collections.map(c => ({ value: c.id, label: c.title || c.id })),
            ]} />
        </div>
        <Segmented name="listed" label="Sale status" value={values.listed} onSelect={listed => set({ listed })}
          options={[["", "All"], ["true", "For sale"], ["false", "Not listed"]]} />
        <Segmented name="currency" label="Price currency" value={values.currency} onSelect={currency => set({ currency })}
          options={[["", "All"], ["STARS", "Stars"], ["GRAM", "GRAM"]]} />

        {(["model", "pattern", "backdrop"] as const).map(kind => traits && sameCollection
          ? <TraitPicker key={kind} kind={kind} options={traits[kind]} selected={values[kind]} onChange={next => set({ [kind]: next })} />
          : values[kind].map(name => <input key={kind + name} type="hidden" name={kind} value={name} />))}
        {!traits && <p className="hint">{values.collection ? "Trait choices are unavailable right now." : "Choose a collection to filter by model, pattern and backdrop."}</p>}

        <fieldset className="filter-group">
          <legend className="field-label">Market</legend>
          <div className="check-row">
            {markets.map(([market, text]) => (
              <label key={market}>
                <input type="checkbox" name="market" value={market} checked={values.market.includes(market)}
                  onChange={e => set({ market: e.target.checked ? [...values.market, market] : values.market.filter(m => m !== market) })} />
                <span>{text}</span>
              </label>
            ))}
          </div>
        </fieldset>

        <fieldset className="filter-group">
          <legend className="field-label">Gift number</legend>
          <div className="number-range">
            <input name="num_min" type="number" min={0} inputMode="numeric" className="text-input" placeholder="From" aria-label="Number from"
              value={values.num_min} onChange={e => setValues({ ...values, num_min: e.target.value })} />
            <input name="num_max" type="number" min={0} inputMode="numeric" className="text-input" placeholder="To" aria-label="Number to"
              value={values.num_max} onChange={e => setValues({ ...values, num_max: e.target.value })} />
            <button type="submit" className="button button-sm">Go</button>
          </div>
        </fieldset>

        <div className="filter-group">
          <label htmlFor="search-sort" className="field-label">Sort by</label>
          <Dropdown id="search-sort" name="sort" value={values.sort} searchHotkey
            onChange={sort => set({ sort })} options={sorts.map(([value, label]) => ({ value, label }))} />
        </div>

        <noscript><button type="submit" className="button button-primary">Search</button></noscript>
        {active > 0 && <Link href="/search" className="button button-ghost">Clear all filters</Link>}
      </div>
    </form>
  );
}
