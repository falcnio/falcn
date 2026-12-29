import Link from "next/link";
import { getFx } from "@/lib/api";
import { formatUsdMicro } from "@/lib/format";

// Compact FX indicator streamed into the header. Rates come from the
// public /v1/fx API; missing/stale ticks are labelled, never invented.
// Renders nothing while the gateway fixture/downstream is unreachable
// in a way the openAPI contract would not describe (non-200) — the
// dedicated /status page always shows the explicit unavailable state.
export default async function FxChip() {
  const fx = await getFx();
  if (!fx.ok) return null;
  const ticks = fx.data.ticks;
  if (!ticks.length) {
    return (
      <Link href="/status" className="fx-chip fx-chip-empty" title="FX rates">
        <span className="fx-dot fx-dot-stale" aria-hidden />
        FX unavailable
      </Link>
    );
  }
  const anyStale = ticks.some((t) => t.usd_stale);
  return (
    <Link href="/status" className="fx-chip" title="USD per unit (latest ticks)">
      <span className={`fx-dot${anyStale ? " fx-dot-stale" : ""}`} aria-hidden />
      {ticks.map((t) => (
        <span key={t.currency}>
          {t.currency} {formatUsdMicro(t.usd_micro_per_major_unit)}
          {t.usd_stale ? " stale" : ""}
        </span>
      ))}
    </Link>
  );
}

export function FxChipFallback() {
  return (
    <span className="fx-chip fx-chip-empty" aria-hidden>
      <span className="skeleton skeleton-chip" />
    </span>
  );
}
