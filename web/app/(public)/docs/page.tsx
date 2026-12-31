import Link from "next/link";
import CopyButton from "@/components/CopyButton";
import { data, groups, limits, never, type Access, type Endpoint } from "@/lib/docs";

export const metadata = { title: "API documentation" };

const access: Record<Access, string> = { open: "No key", site: "Signed-in website", key: "API key only" };
const sections: [string, string][] = [
  ["access", "Access"], ["data", "What you get"], ["limits", "Before you rely on it"], ["start", "Making requests"],
  ["search-language", "Search language"], ...groups.map((g) => [g.id, g.title] as [string, string]),
];

function Code({ text, label }: { text: string; label: string }) {
  return (
    <figure className="docs-code">
      <figcaption>{label}<CopyButton text={text} className="chip">Copy</CopyButton></figcaption>
      <pre><code>{text}</code></pre>
    </figure>
  );
}

function EndpointCard({ endpoint }: { endpoint: Endpoint }) {
  return (
    <details className="docs-endpoint">
      <summary>
        <span className={`method-chip method-${endpoint.method.toLowerCase()}`}>{endpoint.method}</span>
        <code>{endpoint.path}</code>
        <span className={`docs-access docs-access-${endpoint.access}`}>{access[endpoint.access]}</span>
        <small>{endpoint.summary}</small>
      </summary>
      <div className="docs-endpoint-body">
        {endpoint.params && (
          <dl className="docs-params">
            {endpoint.params.map(([name, detail]) => <div key={name}><dt>{name}</dt><dd>{detail}</dd></div>)}
          </dl>
        )}
        {endpoint.notes?.map((note) => <p key={note} className="hint">{note}</p>)}
        {endpoint.body && <Code label="Request body" text={endpoint.body} />}
        {endpoint.response && <Code label="Response (trimmed)" text={endpoint.response} />}
      </div>
    </details>
  );
}

export default function DocsPage() {
  return (
    <div className="docs">
      <header className="docs-hero fade-up">
        <h1>Falcn API</h1>
        <p>Telegram gift collectibles, collectible usernames and +888 numbers as JSON: traits, prices, owner wallets and recorded activity.</p>
      </header>

      <nav className="docs-toc" aria-label="Contents">
        {sections.map(([id, title]) => <a key={id} href={`#${id}`}>{title}</a>)}
      </nav>

      <div className="docs-body">
        <section id="access" className="docs-callout">
          <h2>Access today</h2>
          <p><strong>There is no public API key yet.</strong> The API is not reachable from outside the server, so you cannot call it from your own program.</p>
          <p>What you can do now: <Link href="/login">sign in with GitHub</Link> and use the website, which reads this API. From your signed-in browser you can also call the endpoints marked <span className="docs-access docs-access-site">Signed-in website</span> under <code>/backend</code>. The ones marked <span className="docs-access docs-access-key">API key only</span> are shown here for completeness.</p>
        </section>

        <section id="data">
          <h2>What you get</h2>
          <p className="hint">Figures measured on 30–31 December 2026.</p>
          <ul className="docs-cards">
            {data.map(([title, detail, source]) => <li key={title}><h3>{title}</h3><p>{detail}</p><span>{source}</span></li>)}
          </ul>
          <h3 className="docs-sub">Never included</h3>
          <ul className="docs-never">{never.map((item) => <li key={item}>{item}</li>)}</ul>
        </section>

        <section id="limits">
          <h2>Before you rely on it</h2>
          <dl className="docs-limits">{limits.map(([title, detail]) => <div key={title}><dt>{title}</dt><dd>{detail}</dd></div>)}</dl>
        </section>

        <section id="start">
          <h2>Making requests</h2>
          <p>From a signed-in browser tab on this site, the session cookie is all you need:</p>
          <Code label="Browser console" text={`const response = await fetch("/backend/v1/items?collection=SakuraFlower&listed=true&offers=true&limit=5");
const { items, next_cursor } = await response.json();`} />
          <p>On the server itself, the API takes a key in the <code>X-API-Key</code> header:</p>
          <Code label="Server" text={`curl -H "X-API-Key: $FALCN_API_KEY" http://127.0.0.1:8080/v1/usernames/news`} />

          <h3 className="docs-sub">Conventions</h3>
          <dl className="docs-limits">
            <div><dt>Money</dt><dd>{`{ "currency": "STARS" | "GRAM" | "USD", "amount": "17.289000000" }`}. Amounts are exact decimal strings, never numbers. GRAM is TON.</dd></div>
            <div><dt>Time</dt><dd>RFC 3339, such as 2026-12-31T06:31:28Z.</dd></div>
            <div><dt>Pages</dt><dd>Send back <code>next_cursor</code> as <code>cursor</code> with the same filters. It is null on the last page.</dd></div>
            <div><dt>Rate limit</dt><dd>20 requests at once, then 10 a second, per key. Website users share one key. Over it: 429 with Retry-After.</dd></div>
            <div><dt>Errors</dt><dd><code>application/problem+json</code> with code, detail and request_id: VALIDATION_FAILED, UNAUTHORIZED, …_NOT_FOUND, RATE_LIMITED, SOURCE_UNAVAILABLE.</dd></div>
          </dl>
          <Code label="An error" text={`{
  "type": "urn:lochin:problem:validation-failed",
  "title": "Bad Request",
  "status": 400,
  "code": "VALIDATION_FAILED",
  "detail": "Invalid where clause.",
  "request_id": "8c5ac616ae490d20965e000bab706690"
}`} />
        </section>

        <section id="search-language">
          <h2>Search language</h2>
          <p><code>where</code> is one condition, or <code>and</code>, <code>or</code>, <code>not</code> around others (up to 4 levels and 64 conditions).</p>
          <dl className="docs-limits">
            <div><dt>collection, market, listing.currency</dt><dd>eq, ne, in, not_in</dd></div>
            <div><dt>model, pattern, backdrop</dt><dd>eq, ne, in, not_in, exists</dd></div>
            <div><dt>listed</dt><dd>eq, ne with true or false</dd></div>
            <div><dt>num</dt><dd>eq, ne, in, not_in, gte, lte, between. Send numbers as strings: {`{"num":{"eq":"5"}}`}</dd></div>
            <div><dt>listing.price_native</dt><dd>eq, ne, gte, lte, between, in whole minor units (Stars, or nano-GRAM)</dd></div>
          </dl>
          <p><code>sort</code>: one of num, listing.price.stars, listing.price.gram, with dir asc or desc. Gifts with no price in that currency are left out of a price sort and its total. <code>facets</code>: up to 8 of model, pattern, backdrop, market, collection.</p>
        </section>

        {groups.map((group) => (
          <section key={group.id} id={group.id}>
            <h2>{group.title}</h2>
            <p className="hint">{group.intro}</p>
            {group.endpoints.map((endpoint) => <EndpointCard key={endpoint.method + endpoint.path} endpoint={endpoint} />)}
          </section>
        ))}
        <p className="hint">Falcn is independent and not affiliated with or endorsed by Telegram. Information only; check the marketplace before trading.</p>
      </div>
    </div>
  );
}
