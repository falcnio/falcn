import Link from "next/link";
import { getCoverage, getFx, getLiveness, getReadiness, getStatus } from "@/lib/api";
import { formatDateTime, formatUsdMicro } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";

export const dynamic = "force-dynamic";
export const metadata = { title: "System status" };

function Capability({ label, value }: { label: string; value: boolean | null }) {
  const t = getDictionary("en");
  return (
    <div className="stat-tile flex items-center justify-between gap-3">
      <span className="font-semibold text-sm">{label}</span>
      {value === null ? (
        <span className="fresh-badge fresh-unavailable">{t.freshnessUnavailable}</span>
      ) : value ? (
        <span className="fresh-badge fresh-fresh">{t.enabled}</span>
      ) : (
        <span className="fresh-badge fresh-delayed">{t.disabled}</span>
      )}
    </div>
  );
}

export default async function StatusPage() {
  const t = getDictionary("en");
  const [status, liveness, readiness, coverage, fx] = await Promise.all([
    getStatus(),
    getLiveness(),
    getReadiness(),
    getCoverage(),
    getFx(),
  ]);

  return (
    <div>
      <h1 className="fade-up mt-4 text-3xl font-extrabold tracking-tight">{t.systemStatus}</h1>
      <p className="hint mt-1 fade-up" style={{ "--i": 1 } as React.CSSProperties}>
        {t.statusSubtitle}
      </p>

      <section aria-label={t.systemStatus} className="fade-up mt-6" style={{ "--i": 2 } as React.CSSProperties}>
        <div className="flex flex-wrap items-center gap-3">
          {status.ok ? (
            <span className={`fresh-badge ${status.data.status === "ok" ? "fresh-fresh" : "fresh-delayed"}`}>
              <span className="live-dot" aria-hidden />
              {status.data.status} · {status.data.mode} · v{status.data.version}
            </span>
          ) : (
            <span className="fresh-badge fresh-stale">{t.unavailable}</span>
          )}
          {liveness.ok ? (
            <span className="fresh-badge fresh-fresh">{t.liveness}: ok</span>
          ) : (
            <span className="fresh-badge fresh-unavailable">{t.liveness}: {t.freshnessUnavailable}</span>
          )}
          {readiness.ok ? (
            <span className="fresh-badge fresh-fresh">{t.readiness}: ready</span>
          ) : (
            <span className="fresh-badge fresh-delayed">{t.readiness}: {t.disabled}</span>
          )}
          {status.ok ? <span className="hint">{t.asOf}: {formatDateTime(status.data.as_of)}</span> : null}
        </div>

        <div className="stat-row" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(14rem, 1fr))" }}>
          <Capability label={t.featureCoverage} value={status.ok ? status.data.features.coverage : null} />
          <Capability label={t.featureSearch} value={status.ok ? status.data.features.search : null} />
          <Capability label={t.featureLiveIngestion} value={status.ok ? status.data.features.live_ingestion : null} />
          <Capability label={t.featureMediaMirroring} value={status.ok ? status.data.features.media_mirroring : null} />
        </div>
      </section>

      <section aria-label={t.coverage} className="fade-up mt-8" style={{ "--i": 3 } as React.CSSProperties}>
        <h2 className="text-xl font-bold">{t.coverage}</h2>
        {coverage.ok ? (
          <>
            <div className="stat-row">
              <div className="stat-tile">
                <div className="stat-value">{coverage.data.totals.collections.toLocaleString("en-US")}</div>
                <div className="stat-label">{t.collections}</div>
              </div>
              <div className="stat-tile">
                <div className="stat-value">{coverage.data.totals.known ?? "—"}</div>
                <div className="stat-label">{t.known}</div>
              </div>
              <div className="stat-tile">
                <div className="stat-value">
                  {coverage.data.totals.coverage_ratio === null
                    ? "—"
                    : `${(coverage.data.totals.coverage_ratio * 100).toFixed(2)}%`}
                </div>
                <div className="stat-label">{t.ratio}</div>
              </div>
              <div className="stat-tile">
                <div className="stat-value">{coverage.data.totals.gap_count ?? "—"}</div>
                <div className="stat-label">{t.totalGap}</div>
              </div>
            </div>
            <Link href="/coverage" className="button button-sm mt-4">{t.coverage} →</Link>
          </>
        ) : (
          <p className="card mt-3">{t.unavailable}</p>
        )}
      </section>

      <section aria-label={t.fxTitle} className="fade-up mt-8" style={{ "--i": 4 } as React.CSSProperties}>
        <h2 className="text-xl font-bold">{t.fxTitle}</h2>
        {!fx.ok ? (
          <p className="card mt-3">{t.fxUnavailable}</p>
        ) : fx.data.ticks.length === 0 ? (
          <p className="card mt-3">{t.fxUnavailable}</p>
        ) : (
          <div className="card mt-3 overflow-x-auto p-0">
            <table className="data-table">
              <thead>
                <tr>
                  <th>{t.currency}</th>
                  <th>USD / unit</th>
                  <th>{t.fxObserved}</th>
                  <th>{t.fxSource}</th>
                  <th>{t.state}</th>
                </tr>
              </thead>
              <tbody>
                {fx.data.ticks.map((tick) => (
                  <tr key={tick.currency}>
                    <td className="font-bold">{tick.currency}</td>
                    <td className="mono">{formatUsdMicro(tick.usd_micro_per_major_unit)}</td>
                    <td>{formatDateTime(tick.observed_at) ?? "—"}</td>
                    <td className="mono">{tick.source}</td>
                    <td>
                      {tick.usd_stale ? (
                        <span className="fresh-badge fresh-stale">{t.fxStale}</span>
                      ) : (
                        <span className="fresh-badge fresh-fresh">{t.freshnessFresh}</span>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {fx.ok ? <p className="hint mt-2">{t.asOf}: {formatDateTime(fx.data.generated_at)}</p> : null}
      </section>
      <section className="mt-8">
        <h2 className="text-xl font-bold">Media sources</h2>
        <p className="hint mt-2">Featured gift animations and previews from <a className="underline" href="https://t.me/GiftChanges">@GiftChanges</a>.
          Collection artwork loads directly from the sources listed on each gift.</p>
      </section>
    </div>
  );
}
