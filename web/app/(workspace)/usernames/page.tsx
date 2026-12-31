import NameMarket from "@/components/NameMarket";

export const revalidate = 60;
export const metadata = { title: "Usernames" };

export default async function UsernamesPage({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  return <NameMarket kind="username" searchParams={await searchParams} />;
}
