"use client";

import { useEffect, useState, useSyncExternalStore } from "react";
import type { CollectionDetail, FxResponse } from "./api";
import type { components, paths } from "./api-types";

type Offer = components["schemas"]["ItemOffer"];
type Prices = paths["/v1/items:prices"]["post"]["responses"][200]["content"]["application/json"];

// One poll per visible tab, with no overlapping reads. Stop when navigating
// away or hiding the page, and refresh immediately on return.
function poll(interval: number, read: (signal: AbortSignal) => Promise<void>, initialDelay = 0) {
  let timer: ReturnType<typeof setTimeout>;
  let active: AbortController | undefined;
  function stop() {
    clearTimeout(timer);
    active?.abort();
    active = undefined;
  }
  async function refresh() {
    stop();
    if (document.hidden) return;
    const request = new AbortController();
    active = request;
    try {
      await read(AbortSignal.any([request.signal, AbortSignal.timeout(7000)]));
    } finally {
      if (!request.signal.aborted) timer = setTimeout(refresh, interval);
    }
  }
  document.addEventListener("visibilitychange", refresh);
  timer = setTimeout(refresh, initialDelay);
  return () => {
    document.removeEventListener("visibilitychange", refresh);
    stop();
  };
}

const listeners = new Set<() => void>();
let ticks: FxResponse["ticks"] | undefined;
let stopRates: (() => void) | undefined;

function subscribe(listener: () => void) {
  listeners.add(listener);
  stopRates ??= poll(1000, async signal => {
    try {
      const response = await fetch("/api/rates", { signal, cache: "no-store" });
      const data: FxResponse | null = response.ok ? await response.json() : null;
      if (signal.aborted) return;
      ticks = data?.ticks ?? [];
    } catch {
      if (signal.reason?.name === "AbortError") return;
      ticks = [];
    }
    listeners.forEach(update => update());
  });
  return () => {
    listeners.delete(listener);
    if (!listeners.size) {
      stopRates?.();
      stopRates = undefined;
      ticks = undefined;
    }
  };
}

export function useLiveRates() {
  return useSyncExternalStore(subscribe, () => ticks, () => undefined);
}

const visible = new Map<string, Set<(offers?: Offer[]) => void>>();
let stopOffers: (() => void) | undefined;

async function refreshOffers(signal: AbortSignal) {
  const slugs = [...visible.keys()];
  for (let i = 0; i < slugs.length; i += 200) {
    const batch = slugs.slice(i, i + 200);
    try {
      const response = await fetch("/backend/v1/items:prices", {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ slugs: batch }), signal,
      });
      if (!response.ok) throw new Error("Listing lookup unavailable");
      const data: Prices = await response.json();
      if (signal.aborted) return;
      const found = new Map(data.items.map(item => [item.slug, item.offers]));
      for (const slug of batch) visible.get(slug)?.forEach(update => update(found.get(slug)));
    } catch {
      // Retain the last confirmed native amounts and show their stale flag.
      if (signal.reason?.name !== "AbortError") {
        for (const slug of batch) visible.get(slug)?.forEach(update => update());
      }
    }
  }
}

export function useOffers(slug: string) {
  const [latest, setLatest] = useState<{ slug: string; offers?: Offer[]; failed: boolean }>();
  useEffect(() => {
    const updates = visible.get(slug) ?? new Set();
    const update = (offers?: Offer[]) => setLatest(previous => ({
      slug, failed: !offers,
      offers: offers ?? (previous?.slug === slug ? previous.offers : undefined),
    }));
    updates.add(update);
    visible.set(slug, updates);
    stopOffers ??= poll(10_000, refreshOffers, 10_000);
    return () => {
      updates.delete(update);
      if (!updates.size) visible.delete(slug);
      if (!visible.size) {
        stopOffers?.();
        stopOffers = undefined;
      }
    };
  }, [slug]);
  return latest?.slug === slug ? latest : undefined;
}

export function useCollectionStats(initial: CollectionDetail) {
  const [latest, setLatest] = useState<CollectionDetail>();
  useEffect(() => poll(10_000, async signal => {
    try {
      const response = await fetch(`/backend/v1/collections/${encodeURIComponent(initial.gift_id)}`, { signal });
      if (!response.ok) return;
      const data: CollectionDetail = await response.json();
      if (!signal.aborted) setLatest(data);
    } catch {
      // Keep the last observed collection figures until the next successful read.
    }
  }, 10_000), [initial.gift_id]);
  return latest?.gift_id === initial.gift_id ? latest : initial;
}
