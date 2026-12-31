import Link from "next/link";
import { notFound } from "next/navigation";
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
  const result = await getName("username", username);
  if (!result.ok && result.status === 404) notFound();
  if (!result.ok) {
    return (
      <div className="fade-up">
        <Link href="/usernames" className="breadcrumb">← {t.usernames}</Link>
        <h1 className="mt-3 text-2xl font-bold break-all">@{username}</h1>
        <p className="card mt-4">{t.unavailable}</p>
      </div>
    );
  }
  return <NameDetailView item={result.data} />;
}
