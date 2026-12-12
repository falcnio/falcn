import Link from "next/link";
import { getCollections, getCoverage } from "@/lib/api";
import { formatMoney } from "@/lib/format";
import { getDictionary } from "@/lib/i18n";

export const revalidate = 60;

export default async function HomePage() {
  const t = getDictionary("en");
  const [collections, coverage] = await Promise.all([getCollections(50), getCoverage()]);

  return (
    <div>
      <h1 className="text-3xl font-bold">Lochin</h1>
      <p className="mt-2 max-w-2xl opacity-80">{t.tagline}</p>

      {coverage.ok ? (
        <section className="card mt-6" aria-label={t.coverage}>
          <h2 className="text-lg font-semibold">{t.coverage}</h2>
          <p className="mt-2 text-sm">
            {t.collections}: {coverage.data.totals.collections} · {t.issued}:{" "}
            {coverage.data.totals.issued ?? "—"} · {t.known}:{" "}
            {coverage.data.totals.known ?? "—"} · {t.ratio}:{" "}
            {coverage.data.totals.coverage_ratio === null
              ? "—"
              : `${(coverage.data.totals.coverage_ratio * 100).toFixed(2)}%`}{" "}
            · {t.totalGap}: {coverage.data.totals.gap_count ?? "—"}
          </p>
          <p className="mt-1 text-sm opacity-70">
            {t.asOf}: {coverage.data.as_of}
          </p>
          <Link href="/coverage" className="mt-2 inline-block text-sm underline">
            {t.coverage} →
          </Link>
        </section>
      ) : null}

      <h2 className="mt-10 text-xl font-semibold">{t.collections}</h2>
      {!collections.ok ? (
        <p className="mt-3 opacity-80">{t.unavailable}</p>
      ) : collections.data.collections.length === 0 ? (
        <p className="mt-3 opacity-80">No collections projected yet.</p>
      ) : (
        <div className="mt-4 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {collections.data.collections.map((c) => (
            <Link
              key={c.id}
              href={`/collections/${encodeURIComponent(c.id)}`}
              className="card block"
            >
              <span className="font-semibold">{c.title || c.id}</span>
              <span className="mt-1 block text-sm opacity-70">{c.slug_prefix || c.id}</span>
              <span className="mt-2 block text-sm">
                {t.issued}: {c.issued ?? "—"} · {t.listed}: {c.listed_count ?? "—"}
              </span>
              {c.floors && c.floors.length > 0 ? (
                <span className="mt-2 block text-sm">
                  {t.floors}:{" "}
                  {c.floors.map((f) => `${f.market} ${formatMoney(f.price)}`).join(" · ")}
                </span>
              ) : null}
            </Link>
          ))}
        </div>
      )}
    </div>
  );
}
