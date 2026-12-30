import Link from "next/link";
import { getOpenAPISchema, type OpenAPIDocument } from "@/lib/api";
import { getDictionary } from "@/lib/i18n";

export const dynamic = "force-dynamic";
export const metadata = { title: "API reference" };

const TRY_LINKS: Record<string, { href: string; label: string }> = {
  "/v1/items:search": { href: "/search", label: "Try search" },
  "/v1/items:batchGet": { href: "/lookup", label: "Try batch lookup" },
  "/v1/collections": { href: "/collections", label: "Browse collections" },
  "/v1/collections/{id}": { href: "/collections", label: "Browse collections" },
  "/v1/usernames": { href: "/usernames", label: "Browse usernames" },
  "/v1/numbers": { href: "/numbers", label: "Browse numbers" },
  "/v1/coverage": { href: "/coverage", label: "Coverage page" },
  "/v1/status": { href: "/status", label: "Status page" },
  "/v1/fx": { href: "/status", label: "FX on status page" },
};

function methodClass(method: string): string {
  if (method === "get") return "method-chip method-get";
  if (method === "post") return "method-chip method-post";
  return "method-chip method-head";
}

function groupOf(path: string): string {
  const seg = path.split("/").filter(Boolean)[0] ?? "root";
  return seg === "v1" ? (path.split("/").filter(Boolean)[1] ?? "v1") : seg;
}

export default async function DevelopersPage() {
  const t = getDictionary("en");
  const doc: OpenAPIDocument | null = await getOpenAPISchema();
  const paths = doc?.paths ?? {};
  const groups = new Map<string, string[]>();
  for (const p of Object.keys(paths).sort()) {
    const g = groupOf(p);
    groups.set(g, [...(groups.get(g) ?? []), p]);
  }

  return (
    <div>
      <h1 className="fade-up mt-4 text-3xl font-extrabold tracking-tight">{t.developers}</h1>
      <p className="hint mt-1 fade-up" style={{ "--i": 1 } as React.CSSProperties}>
        {t.developersSubtitle}
      </p>
      <div className="mt-4 flex flex-wrap gap-2 fade-up" style={{ "--i": 2 } as React.CSSProperties}>
        <Link href="/backend/v1/schema" className="button button-primary">{t.openSchema}</Link>
        <Link href="/status" className="button">{t.systemStatus}</Link>
        <Link href="/search" className="button button-ghost">{t.searchPage} →</Link>
      </div>
      {doc?.info ? (
        <p className="hint mt-3">
          {doc.info.title ?? "Falcn API"}
          {doc.info.version ? ` · v${doc.info.version}` : ""}
          {doc.openapi ? ` · OpenAPI ${doc.openapi}` : ""}
        </p>
      ) : null}

      {!doc ? (
        <p className="card mt-5">{t.schemaUnavailable}</p>
      ) : (
        [...groups.entries()].map(([group, groupPaths], gi) => (
          <section
            key={group}
            aria-label={group}
            className="fade-up mt-8"
            style={{ "--i": Math.min(gi + 2, 6) } as React.CSSProperties}
          >
            <h2 className="text-xl font-bold capitalize">{group}</h2>
            <div className="card mt-3 overflow-x-auto p-0">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>Method</th>
                    <th>Endpoint</th>
                    <th>Summary</th>
                    <th aria-label="Try" />
                  </tr>
                </thead>
                <tbody>
                  {groupPaths.flatMap((path) =>
                    Object.entries(paths[path] ?? {})
                      .filter(([, op]) => op && typeof op === "object")
                      .map(([method, op]) => {
                        const info = op as { summary?: string; description?: string };
                        const tryLink = TRY_LINKS[path];
                        return (
                          <tr key={`${method}-${path}`}>
                            <td>
                              <span className={methodClass(method)}>{method.toUpperCase()}</span>
                            </td>
                            <td className="mono whitespace-nowrap">{path}</td>
                            <td className="opacity-85">
                              {info.summary ??
                                (info.description ? info.description.split("\n")[0].slice(0, 140) : "—")}
                            </td>
                            <td className="whitespace-nowrap">
                              {tryLink ? (
                                <Link href={tryLink.href} className="row-link text-sm">
                                  {tryLink.label} →
                                </Link>
                              ) : null}
                            </td>
                          </tr>
                        );
                      }),
                  )}
                </tbody>
              </table>
            </div>
          </section>
        ))
      )}
    </div>
  );
}
