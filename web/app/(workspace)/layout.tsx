import { redirect } from "next/navigation";
import { getSession, signOut } from "@/auth";
import { WorkspaceShell } from "@/components/WorkspaceShell";

export const metadata = { robots: { index: false, follow: false } };
export default async function WorkspaceLayout({ children }: { children: React.ReactNode }) {
  const session = await getSession();
  if (!session?.user) redirect("/login");
  return (
    <WorkspaceShell
      syntheticPreview={process.env.LOCHIN_SYNTHETIC_PREVIEW === "1"}
      username={session.user.name ?? "Collector"}
      image={session.user.image}
      signOutAction={async () => { "use server"; await signOut({ redirectTo: "/" }); }}
    >
      {children}
    </WorkspaceShell>
  );
}
