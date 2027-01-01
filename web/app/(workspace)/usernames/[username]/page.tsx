import { notFound } from "next/navigation";
import { RememberedLink } from "@/components/ListMemory";
import NameDetailView from "@/components/NameDetailView";
import { UnownedDetail } from "@/components/UnownedNames";
import { getName, getUnownedUsernames } from "@/lib/api";
import { getDictionary } from "@/lib/i18n";

export const revalidate = 60;

export async function generateMetadata({ params }: { params: Promise<{ username: string }> }) {
  return { title: `@${(await params).username}` };
}

export default async function UsernameDetailPage({ params }: { params: Promise<{ username: string }> }) {
  const t = getDictionary("en");
  const { username } = await params;
  const result = await getName("username", username);
  if (!result.ok && result.status === 404) {
    // Not an NFT in this index: Fragment may still know the name.
    const wanted = username.replace(/^@/, "").toLowerCase();
    const search = /^[a-z0-9_]{4,32}$/.test(wanted) ? await getUnownedUsernames(wanted) : null;
    const item = search?.ok ? search.data.results.find((entry) => entry.username === wanted) : undefined;
    if (!search?.ok || !item) notFound();
    return <UnownedDetail item={item} observedAt={search.data.observed_at} />;
  }
  if (!result.ok) {
    return (
      <div className="fade-up">
        <RememberedLink href="/usernames" className="breadcrumb">← {t.usernames}</RememberedLink>
        <h1 className="mt-3 text-2xl font-bold break-all">@{username}</h1>
        <p className="card mt-4">{t.unavailable}</p>
      </div>
    );
  }
  return <NameDetailView item={result.data} />;
}
