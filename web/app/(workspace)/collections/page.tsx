import { Suspense } from "react";
import CollectionGallery from "@/components/CollectionGallery";
import DataState from "@/components/DataState";
import { PageSkeleton } from "@/components/Skeleton";
import { getCollectionGrid } from "@/lib/api";

export const metadata = { title: "Collections" };

async function Gallery({ listed, query }: { listed: boolean; query: string }) {
  const result = await getCollectionGrid(listed);
  if (!result.ok) return <DataState status={result.status} />;
  return <CollectionGallery grid={result.data} listed={listed} initialQuery={query} />;
}

export default async function CollectionsPage({ searchParams }: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const params = await searchParams;
  const query = typeof params.q === "string" ? params.q.slice(0, 256) : "";
  return (
    <Suspense fallback={<PageSkeleton />}>
      <Gallery listed={params.listed === "true"} query={query} />
    </Suspense>
  );
}
