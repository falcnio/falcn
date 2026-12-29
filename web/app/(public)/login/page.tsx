import Link from "next/link";
import GiftBackdrop from "@/components/GiftBackdrop";
import { redirect } from "next/navigation";
import { AuthError } from "next-auth";
import { getSession, signIn } from "@/auth";
import { authConfigured, safeReturnTo } from "@/lib/auth-settings";
import { Icon } from "@/components/Icons";
import { GiftPoster, HoverGift } from "@/components/GiftAnimation";
import GitHubSubmit from "@/components/GitHubSubmit";

export const metadata = { title: "Sign in", robots: { index: false, follow: false } };

const destinations: Record<string, string> = {
  developers: "Open the API reference and explore endpoints for gifts, usernames and numbers.",
  items: "See this gift’s traits, saved listings and recorded history.",
  search: "Search gifts by model, backdrop and symbol.",
  lookup: "Look up a batch of gifts in one place.",
  compare: "Compare up to four collectible gifts side by side.",
  usernames: "Explore collectible Telegram usernames and their recorded prices.",
  numbers: "Explore collectible +888 numbers and their recorded prices.",
  collections: "Explore Telegram gifts, compare listings and see what makes each collectible unique.",
};

export default async function LoginPage({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  const params = await searchParams;
  const next = safeReturnTo(params.next ?? params.callbackUrl);
  if ((await getSession())?.user) redirect(next);
  const configured = authConfigured();
  const destination = next.split(/[/?]/)[1];

  async function continueWithGitHub() {
    "use server";
    if (!authConfigured()) redirect("/login?error=Configuration");
    try {
      await signIn("github", { redirectTo: safeReturnTo(next) });
    } catch (error) {
      if (error instanceof AuthError) redirect("/login?error=SignIn");
      throw error;
    }
  }

  return (
    <div className="login-layout">
      <GiftBackdrop scene="login" />
      <section className="login-copy fade-up" aria-labelledby="login-title">
        <h1 id="login-title">Sign <span>in.</span></h1>
        <p className="login-description">{destinations[destination] ?? destinations.collections}</p>
        {params.error ? (
          <div className="inline-error" role="alert">
            {params.error === "AccessDenied" ? "GitHub access was not granted. You can try again when you’re ready." : "We couldn’t finish signing you in. Please try again."}
          </div>
        ) : null}
        {configured ? (
          <form action={continueWithGitHub}><GitHubSubmit /></form>
        ) : (
          <div className="setup-notice" role="status">
            <Icon name="shield" />
            <div><strong>GitHub sign-in is being set up.</strong>
              <p>You can still visit the <Link href="/coverage" className="underline">coverage page</Link>.</p>
            </div>
          </div>
        )}
        <p className="login-privacy"><Icon name="shield" width="16" />Public profile only. No repository permissions.</p>
      </section>
      <figure className="login-art" aria-label="Plush Pepe, Cozy Galaxy">
        <div className="orbit orbit-back" />
        <div className="orbit orbit-front" />
        <div className="login-gift"><GiftPoster index={0} /></div>
        <div aria-hidden className="satellite spot-1"><HoverGift path="whipcupcake/Cloud%20Nine" /></div>
        <div aria-hidden className="satellite spot-2"><HoverGift path="jinglebells/Fire%20and%20Ice" /></div>
        <div aria-hidden className="satellite spot-4"><HoverGift path="surgeboard/Duke" /></div>
      </figure>
    </div>
  );
}
