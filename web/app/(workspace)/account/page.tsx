import Link from "next/link";
import { getSession } from "@/auth";
import GitHubAvatar from "@/components/GitHubAvatar";
import KeyManager from "@/components/KeyManager";
import { listKeys } from "@/lib/account";
import { API_BASE } from "@/lib/docs";
import { formatDay } from "@/lib/name-display";

export const dynamic = "force-dynamic";
export const metadata = { title: "Account" };

export default async function AccountPage() {
  const user = (await getSession())?.user;
  const name = user?.name ?? "Collector";
  const account = user?.id ? await listKeys(`github:${user.id}`) : null;
  const used = account?.used_today ?? 0;
  const perDay = account?.limits.per_day ?? 0;

  return (
    <div className="account">
      <header className="account-head">
        <span className="account-avatar" aria-hidden="true"><GitHubAvatar name={name} image={user?.image} /></span>
        <div><h1>{name}</h1><p className="hint">Signed in with GitHub</p></div>
      </header>

      {!account ? (
        <section className="card account-card">
          <p>API keys are not available right now.</p>
          <a className="button button-sm" href="/account">Try again</a>
        </section>
      ) : (
        <>
          <section className="card account-card">
            <h2>Your API keys</h2>
            <p className="hint">Use a key to read the data from your own app. Keep it secret.</p>
            <KeyManager keys={account.keys.map((key) => ({ id: key.id, name: key.name, prefix: key.prefix, created: formatDay(key.created_at) }))} />
          </section>

          <section className="card account-card">
            <h2>Today</h2>
            <p><strong>{used.toLocaleString("en-US")}</strong> of {perDay.toLocaleString("en-US")} used. Resets at 00:00 UTC.</p>
            <div className="account-meter" role="meter" aria-label="Daily quota used" aria-valuemin={0} aria-valuemax={perDay} aria-valuenow={used}>
              <span style={{ width: `${perDay ? Math.min(100, (used / perDay) * 100) : 0}%` }} />
            </div>
            <ul className="account-limits">
              <li>{account.limits.per_second} requests a second, up to {account.limits.burst} at once</li>
              <li>Search and bulk calls count as 5, live lookups as 10</li>
              <li>{account.limits.lookups_per_hour} live lookups an hour</li>
              <li>All your keys share these limits</li>
            </ul>
          </section>

          <section className="card account-card">
            <h2>Try it</h2>
            <pre><code>{`curl -H "X-API-Key: falcn_YOUR_KEY" "${API_BASE}/v1/items?collection=SakuraFlower&listed=true&offers=true&limit=3"`}</code></pre>
            <Link className="button button-sm" href="/docs">Read the docs</Link>
          </section>
        </>
      )}
    </div>
  );
}
