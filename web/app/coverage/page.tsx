import { getCoverage } from "@/lib/api";
import { getDictionary } from "@/lib/i18n";

export const revalidate = 60;

export default async function CoveragePage() {
  const t = getDictionary("en");
  const coverage = await getCoverage();

  return (
    <div>
      <h1 className="text-2xl font-bold">{t.coverage}</h1>
      {!coverage.ok ? (
        <p className="mt-3 opacity-80">{t.unavailable}</p>
      ) : (
        <>
          <p className="mt-2 text-sm opacity-70">
            {t.asOf}: {coverage.data.as_of}
          </p>
          <div className="card mt-4 overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead>
                <tr>
                  <th className="py-2 pr-4">{t.collection}</th>
                  <th className="py-2 pr-4">{t.issued}</th>
                  <th className="py-2 pr-4">{t.known}</th>
                  <th className="py-2 pr-4">{t.ratio}</th>
                  <th className="py-2 pr-4">{t.totalGap}</th>
                </tr>
              </thead>
              <tbody>
                {coverage.data.collections.map((c) => (
                  <tr key={c.id} className="border-t border-current/10">
                    <td className="py-2 pr-4">{c.id}</td>
                    <td className="py-2 pr-4">{c.issued ?? "—"}</td>
                    <td className="py-2 pr-4">{c.known ?? "—"}</td>
                    <td className="py-2 pr-4">
                      {c.coverage_ratio === null
                        ? "—"
                        : `${(c.coverage_ratio * 100).toFixed(2)}%`}
                    </td>
                    <td className="py-2 pr-4">{c.gap_count ?? "—"}</td>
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
