import NextAuth from "next-auth";
import GitHub from "next-auth/providers/github";
import { cache } from "react";
import { authConfigured } from "@/lib/auth-settings";

export const { handlers, auth, signIn, signOut } = NextAuth({
  secret: process.env.AUTH_SECRET,
  trustHost: authConfigured(),
  pages: { signIn: "/login", error: "/login" },
  session: { strategy: "jwt", maxAge: 60 * 60 * 24 * 7 },
  providers: [GitHub({
    clientId: process.env.AUTH_GITHUB_ID,
    clientSecret: process.env.AUTH_GITHUB_SECRET,
    authorization: { params: { scope: "read:user" } },
    checks: ["pkce", "state"],
    // Read only the public profile; no email or repository access.
    userinfo: {
      url: "https://api.github.com/user",
      async request({ tokens }: { tokens: { access_token?: string } }) {
        const response = await fetch("https://api.github.com/user", {
          headers: { Authorization: `Bearer ${tokens.access_token}`, "User-Agent": "Falcn", Accept: "application/vnd.github+json" },
          cache: "no-store", signal: AbortSignal.timeout(10_000), redirect: "error",
        });
        if (!response.ok) throw new Error("GitHub profile could not be read");
        const profile = await response.json();
        if (!Number.isSafeInteger(profile.id) || typeof profile.login !== "string") throw new Error("Invalid GitHub profile");
        return { id: profile.id, login: profile.login };
      },
    },
    profile(profile) { return { id: String(profile.id), name: profile.login, email: null, image: null }; },
  })],
  callbacks: {
    signIn({ account }) { return authConfigured() && account?.provider === "github"; },
    jwt({ token, user }) {
      // OAuth credentials and full profiles never enter the session cookie.
      if (user) return { sub: user.id, name: user.name };
      return token;
    },
    session({ session, token }) {
      // id is the public GitHub account number; API keys belong to it.
      return { expires: session.expires, user: { name: token.name, id: token.sub } };
    },
  },
});

export const getSession = cache(async () => authConfigured() ? auth() : null);
