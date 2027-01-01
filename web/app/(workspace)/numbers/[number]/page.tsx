import { notFound } from "next/navigation";
import { Suspense } from "react";
import { FragmentDetail, FragmentRecords, FragmentState, readFragment } from "@/components/FragmentNames";
import { RememberedLink } from "@/components/ListMemory";
import NameDetailView from "@/components/NameDetailView";
import { getName } from "@/lib/api";
import { getDictionary } from "@/lib/i18n";
import { nameDisplay } from "@/lib/name-display";

export const revalidate = 60;

export async function generateMetadata({ params }: { params: Promise<{ number: string }> }) {
  return { title: nameDisplay("number", (await params).number) };
}

export default async function NumberDetailPage({ params }: { params: Promise<{ number: string }> }) {
  const t = getDictionary("en");
  const { number } = await params;
  const searchable = /^888\d{4,12}$/.test(number);
  const result = await getName("number", number);
  if (result.ok) {
    return <NameDetailView item={result.data}
      fragment={searchable ? <Suspense fallback={null}><FragmentState kind="number" value={number} /></Suspense> : null}
      history={searchable ? <Suspense fallback={null}><FragmentRecords kind="number" value={number} /></Suspense> : null} />;
  }
  // No NFT record in this index: Fragment may still know the number.
  let status = result.status;
  if (status === 404 && searchable) {
    const found = await readFragment("number", number);
    if (found.ok) return <FragmentDetail page={found.page} partial={found.partial} />;
    status = found.status;
  }
  if (status === 404) notFound();
  return (
    <div className="fade-up">
      <RememberedLink href="/numbers" className="breadcrumb">← {t.numbers}</RememberedLink>
      <h1 className="mt-3 text-2xl font-bold break-all">{nameDisplay("number", number)}</h1>
      <p className="card mt-4">{t.unavailable}</p>
    </div>
  );
}
