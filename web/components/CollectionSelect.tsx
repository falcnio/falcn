"use client";

import { useEffect, useState } from "react";
import type { CollectionPage } from "@/lib/api";

// Collection dropdown for /search. Options load in the browser via
// the bounded proxy AFTER hydration, so the heavy collections query
// (floors attach for every row) never competes with the SSR search
// for DB/CPU on the tiny server. Until (or unless) they load, a plain
// text input accepts the collection id directly — same form field.
export default function CollectionSelect({ value, label }: { value: string; label: string }) {
  const [options, setOptions] = useState<CollectionPage["collections"] | null>(null);
  const [requested, setRequested] = useState(false);

  useEffect(() => {
    if (!requested) return;
    const controller = new AbortController();
    fetch("/backend/v1/collections?limit=200", { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(17_000)]) })
      .then((r) => (r.ok ? (r.json() as Promise<CollectionPage>) : null))
      .then((data) => {
        if (data && Array.isArray(data.collections)) setOptions(data.collections);
      })
      .catch(() => {
        /* text-input fallback stays usable */
      });
    return () => controller.abort();
  }, [requested]);

  if (!options) {
    return (
      <input
        id="search-collection"
        name="collection"
        className="select-input mono"
        defaultValue={value}
        onFocus={() => setRequested(true)}
        placeholder="gift-…"
        aria-label={label}
      />
    );
  }
  return (
    <select id="search-collection" name="collection" className="select-input" defaultValue={value}>
      <option value="">All</option>
      {options.map((c) => (
        <option key={c.id} value={c.id}>
          {c.title || c.id}
        </option>
      ))}
    </select>
  );
}
