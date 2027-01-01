import { notFound } from "next/navigation";
import { Suspense } from "react";
import { FragmentDetail, FragmentRecords, FragmentState, readFragment } from "@/components/FragmentNames";
import { RememberedLink } from "@/components/ListMemory";
import NameDetailView from "@/components/NameDetailView";
import { getName } from "@/lib/api";
import { getDictionary } from "@/lib/i18n";

export const revalidate = 60;

export async function generateMetadata({ params }: { params: Promise<{ username: string }> }) {
  return { title: `@${(await params).username}` };
}

export default async function UsernameDetailPage({ params }: { params: Promise<{ username: string }> }) {
  const t = getDictionary("en");
  const { username } = await params;
  const wanted = username.replace(/^@/, "").toLowerCase();
  const searchable = /^[a-z0-9_]{4,32}$/.test(wanted);
  const result = await getName("username", username);
  if (result.ok) {
    return <NameDetailView item={result.data}
      fragment={searchable ? <Suspense fallback={null}><FragmentState kind="username" value={wanted} /></Suspense> : null}
      history={searchable ? <Suspense fallback={null}><FragmentRecords kind="username" value={wanted} /></Suspense> : null} />;
  }
  // No NFT record in this index: Fragment may still know the name.
  let status = result.status;
  if (status === 404 && searchable) {
    const found = await readFragment("username", wanted);
    if (found.ok) return <FragmentDetail page={found.page} partial={found.partial} />;
    status = found.status;
  }
  if (status === 404) notFound();
  return (
    <div className="fade-up">
      <RememberedLink href="/usernames" className="breadcrumb">← {t.usernames}</RememberedLink>
      <h1 className="mt-3 text-2xl font-bold break-all">@{username}</h1>
      <p className="card mt-4">{t.unavailable}</p>
    </div>
  );
}
