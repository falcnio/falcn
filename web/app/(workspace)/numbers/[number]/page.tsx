import Link from "next/link";
import { notFound } from "next/navigation";
import NameDetailView, { nameDisplay } from "@/components/NameDetailView";
import { getName } from "@/lib/api";
import { getDictionary } from "@/lib/i18n";

export const revalidate = 60;

export async function generateMetadata({ params }: { params: Promise<{ number: string }> }) {
  return { title: nameDisplay("number", (await params).number) };
}

export default async function NumberDetailPage({
  params,
}: {
  params: Promise<{ number: string }>;
}) {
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
  return (
    <div>
      <Link href="/numbers" className="breadcrumb fade-up">← {t.numbers}</Link>
      <h1 className="fade-up mt-2 text-3xl font-extrabold tracking-tight break-all" style={{ "--i": 1 } as React.CSSProperties}>
        {nameDisplay("number", result.data.value)}
      </h1>
      <div className="mt-5 max-w-2xl">
        <NameDetailView item={result.data} />
      </div>
    </div>
  );
}
