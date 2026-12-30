import Link from "next/link";
import DataState from "@/components/DataState";
import { getCoverage } from "@/lib/api";
import { getDictionary } from "@/lib/i18n";

export const dynamic = "force-dynamic";
export const metadata = { title: "Coverage" };

export default async function CoveragePage() {
  const t = getDictionary("en");
  const coverage = await getCoverage();

  return (
    <div>
      <h1 className="fade-up mt-4 text-3xl font-extrabold tracking-tight">{t.coverage}</h1>
      <p className="hint mt-1 fade-up" style={{ "--i": 1 } as React.CSSProperties}>
        Public proof of completeness: distinct known items within issued supply. Null denominators
        stay null — they are never estimated.
      </p>
      {!coverage.ok ? (
        <div className="mt-5"><DataState status={coverage.status} /></div>
      ) : (
        <>
          <div className="stat-row fade-up" style={{ "--i": 2 } as React.CSSProperties}>
            <div className="stat-tile">
              <div className="stat-value">{coverage.data.totals.collections.toLocaleString("en-US")}</div>
              <div className="stat-label">{t.collections}</div>
            </div>
            <div className="stat-tile">
              <div className="stat-value">{coverage.data.totals.issued ?? "—"}</div>
              <div className="stat-label">{t.issued}</div>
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
          <p className="mt-3 text-sm opacity-70">
            {t.asOf}: {coverage.data.as_of}
          </p>
          <div className="card mt-4 overflow-x-auto p-0">
            <table className="data-table">
              <thead>
                <tr>
                  <th>{t.collection}</th>
                  <th>{t.issued}</th>
                  <th>{t.known}</th>
                  <th>{t.ratio}</th>
                  <th style={{ minWidth: "8rem" }} aria-hidden />
                  <th>{t.totalGap}</th>
                </tr>
              </thead>
              <tbody>
                {coverage.data.collections.map((c) => (
                  <tr key={c.id}>
                    <td className="mono">
                      <Link href={`/collections/${encodeURIComponent(c.id)}`} className="row-link">
                        {c.id}
                      </Link>
                    </td>
                    <td>{c.issued ?? "—"}</td>
                    <td>{c.known ?? "—"}</td>
                    <td className="font-semibold">
                      {c.coverage_ratio === null ? "—" : `${(c.coverage_ratio * 100).toFixed(2)}%`}
                    </td>
                    <td>
                      {c.coverage_ratio !== null ? (
                        <div className="progress-track" aria-hidden>
                          <div
                            className="progress-fill"
                            style={{ width: `${Math.max(0, Math.min(100, c.coverage_ratio * 100))}%` }}
                          />
                        </div>
                      ) : null}
                    </td>
                    <td>{c.gap_count ?? "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </div>
  );
}
