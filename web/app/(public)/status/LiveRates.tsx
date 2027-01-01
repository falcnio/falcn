"use client";

import type { FxResponse } from "@/lib/api";
import { getDictionary } from "@/lib/i18n";
import { useLiveRates } from "@/lib/live-prices";
import styles from "./status.module.css";

const t = getDictionary("en");
const sources: Record<string, string> = {
  "kraken-usdtusd": "Kraken · USDT/USD",
  "median:binance-gramusdt-kraken-usdtusd+kraken-tonusd": "Binance and Kraken · USD reference",
};
const clock = new Intl.DateTimeFormat("en-GB", {
  day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit",
  second: "2-digit", timeZone: "UTC", timeZoneName: "short",
});

export function Timestamp({ value }: { value: string }) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? null : <time dateTime={value}>{clock.format(date)}</time>;
}

export function State({ label, tone = "neutral" }: { label: string; tone?: "good" | "warning" | "neutral" }) {
  return <span className={styles.state} data-tone={tone}>{label}</span>;
}

export function LiveRates({ initial }: { initial: FxResponse["ticks"] }) {
  const ticks = useLiveRates() ?? initial;
  return (
    ticks.length > 0 ? (
      <dl className={styles.rows}>
        {ticks.map((tick) => (
          <div key={tick.currency}>
            <dt>1 {tick.currency} <span className="hint">{sources[tick.source] ?? tick.source} · <Timestamp value={tick.observed_at} /></span></dt>
            <dd>
              {`$${tick.usd_per_major_unit} USD`}
              <State label={tick.usd_stale ? t.freshnessStale : t.freshnessFresh} tone={tick.usd_stale ? "warning" : "good"} />
            </dd>
          </div>
        ))}
      </dl>
    ) : <p className="hint">{t.fxUnavailable}</p>
  );
}
