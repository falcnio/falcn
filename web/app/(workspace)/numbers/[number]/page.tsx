import Link from "next/link";
import { notFound } from "next/navigation";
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
  const result = await getName("number", number);
  if (!result.ok && result.status === 404) notFound();
  if (!result.ok) {
    return (
      <div className="fade-up">
        <Link href="/numbers" className="breadcrumb">← {t.numbers}</Link>
        <h1 className="mt-3 text-2xl font-bold break-all">{nameDisplay("number", number)}</h1>
        <p className="card mt-4">{t.unavailable}</p>
      </div>
    );
  }
  return <NameDetailView item={result.data} />;
}
