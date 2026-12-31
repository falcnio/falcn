import NameMarket from "@/components/NameMarket";

export const revalidate = 60;
export const metadata = { title: "+888 numbers" };

export default async function NumbersPage({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  return <NameMarket kind="number" searchParams={await searchParams} />;
}
