import Link from "next/link";
import { Icon } from "@/components/Icons";
import { getCoverage, getFx, getLiveness, getReadiness, getStatus, type Coverage } from "@/lib/api";
import { formatUsdMicro } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";
import styles from "./status.module.css";

export const dynamic = "force-dynamic";
export const metadata = { title: "System status" };

const t = getDictionary("en");
const sources: Record<string, string> = {
  "kraken-usdtusd": "Kraken · USDT/USD",
  "median:binance-gramusdt-kraken-usdtusd+kraken-tonusd": "Binance and Kraken · USD reference",
};
const clock = new Intl.DateTimeFormat("en-GB", {
  day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit",
  second: "2-digit", timeZone: "UTC", timeZoneName: "short",
});

function Timestamp({ value }: { value: string }) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? null : <time dateTime={value}>{clock.format(date)}</time>;
}

function State({ label, tone = "neutral" }: { label: string; tone?: "good" | "warning" | "neutral" }) {
  return <span className={styles.state} data-tone={tone}>{label}</span>;
}

function Feature({ label, enabled }: { label: string; enabled?: boolean }) {
  return (
    <div>
      <dt>{label}</dt>
      <dd>
        {enabled === undefined ? <State label="Unavailable" /> :
          enabled ? <State label={t.enabled} tone="good" /> : <State label={t.disabled} />}
      </dd>
    </div>
  );
}

function CoverageSummary({ report }: { report: Coverage }) {
  const { collections, known, issued, gap_count, coverage_ratio } = report.totals;
  const missingSupply = report.collections.filter((collection) => collection.issued === null).length;
  return (
    <>
      <p className={styles.total}>
        <strong>{collections.toLocaleString("en-US")}</strong> {collections === 1 ? "collection" : "collections"}
      </p>
      {missingSupply > 0 ? (
        <p className="hint">
          {missingSupply === 1 ? "One collection has" : `${missingSupply.toLocaleString("en-US")} collections have`} unknown issued supply.
          Overall item totals and coverage are unavailable.
        </p>
      ) : (
        <dl className={styles.rows}>
          <div><dt>Known gifts</dt><dd>{known?.toLocaleString("en-US") ?? "Unavailable"}</dd></div>
          <div><dt>Issued gifts</dt><dd>{issued?.toLocaleString("en-US") ?? "Unavailable"}</dd></div>
          <div><dt>Missing gifts</dt><dd>{gap_count?.toLocaleString("en-US") ?? "Unavailable"}</dd></div>
          <div><dt>Coverage</dt><dd>{coverage_ratio === null ? "Unavailable" : `${(coverage_ratio * 100).toFixed(2)}%`}</dd></div>
        </dl>
      )}
      <p className="hint">As of <Timestamp value={report.as_of} /></p>
    </>
  );
}

export default async function StatusPage() {
  const [status, liveness, readiness, coverage, fx] = await Promise.all([
    getStatus(), getLiveness(), getReadiness(), getCoverage(), getFx(),
  ]);
  const gateway = status.ok ? status.data : null;
  const ready = readiness.ok && readiness.data.status === "ready";
  const running = liveness.ok && liveness.data.status === "ok";
  const healthy = gateway?.status === "ok" && ready && running;
  const degraded = gateway?.status === "degraded" || (!readiness.ok && readiness.status === 503);

  return (
    <div className={styles.page}>
      <header className={styles.header}>
        <h1>{t.systemStatus}</h1>
        <form method="get"><button className="button button-sm" type="submit">Refresh</button></form>
      </header>

      <section className={styles.summary} aria-label="API health">
        <div className={styles.overview} data-tone={healthy ? "good" : degraded ? "warning" : "neutral"}>
          <span className={styles.symbol}><Icon name="activity" width="26" height="26" /></span>
          <div>
            <h2>{healthy ? "API operational" : degraded ? "API degraded" : "API status unavailable"}</h2>
            {gateway && <p className="hint">Checked <Timestamp value={gateway.as_of} /></p>}
          </div>
        </div>
        <dl className={styles.checks}>
          <div>
            <dt>{t.liveness}</dt>
            <dd>{running ? <State label="Running" tone="good" /> : <State label="Unavailable" />}</dd>
          </div>
          <div>
            <dt>{t.readiness}</dt>
            <dd>{ready ? <State label="Ready" tone="good" /> :
              !readiness.ok && readiness.status === 503 ? <State label="Not ready" tone="warning" /> : <State label="Unavailable" />}</dd>
          </div>
          {gateway && <div><dt>API version</dt><dd>v{gateway.version} · {gateway.mode}</dd></div>}
        </dl>
      </section>

      <div className={styles.grid}>
        <section>
          <h2>Features</h2>
          <dl className={styles.rows}>
            <Feature label={t.featureSearch} enabled={gateway?.features.search} />
            <Feature label={t.featureCoverage} enabled={gateway?.features.coverage} />
            <Feature label={t.featureLiveIngestion} enabled={gateway?.features.live_ingestion} />
            <Feature label={t.featureMediaMirroring} enabled={gateway?.features.media_mirroring} />
          </dl>
        </section>
        <section>
          <h2>{t.coverage}</h2>
          {coverage.ok ? <CoverageSummary report={coverage.data} /> : <p className="hint">{t.unavailable}</p>}
          <Link className="text-link" href="/coverage">Coverage by collection <Icon name="arrow" width="16" /></Link>
        </section>
      </div>

      <section className={styles.rates}>
        <h2>{t.fxTitle}</h2>
        {fx.ok && fx.data.ticks.length > 0 ? (
          <dl className={styles.rows}>
            {fx.data.ticks.map((tick) => (
              <div key={tick.currency}>
                <dt>1 {tick.currency} <span className="hint">{sources[tick.source] ?? tick.source} · <Timestamp value={tick.observed_at} /></span></dt>
                <dd>
                  {formatUsdMicro(tick.usd_micro_per_major_unit)} USD
                  <State label={tick.usd_stale ? t.freshnessStale : t.freshnessFresh} tone={tick.usd_stale ? "warning" : "good"} />
                </dd>
              </div>
            ))}
          </dl>
        ) : <p className="hint">{t.fxUnavailable}</p>}
      </section>
      <p className={styles.credit}>
        Gift details come from Telegram’s catalog. Falcn hosts plain gift, model and pattern stickers.
        Artwork © Telegram and gift issuers.
      </p>
    </div>
  );
}
