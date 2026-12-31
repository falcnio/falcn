import Link from "next/link";
import DocsEndpoints, { Code } from "@/components/DocsEndpoints";
import { data, errors, groups, limits, never, tasks, words } from "@/lib/docs";

export const metadata = { title: "API documentation" };

const contents: [string, string][] = [
  ["start", "Start here"], ["tasks", "Common tasks"], ["words", "Words to know"], ["data", "What you can get"],
  ["rules", "Simple rules"], ["search-guide", "How to search"], ["reference", "All endpoints"], ["limits", "Good to know"],
];

export default function DocsPage() {
  return (
    <div className="docs">
      <header className="docs-hero fade-up">
        <h1>Falcn API</h1>
        <p>Facts about Telegram gifts, usernames and +888 numbers. Traits, prices, owner wallets and history.</p>
      </header>

      <nav className="docs-toc" aria-label="Contents">
        {contents.map(([id, title]) => <a key={id} href={`#${id}`}>{title}</a>)}
      </nav>

      <div className="docs-body">
        <section id="start">
          <h2>Start here</h2>
          <ol className="docs-steps">
            <li><h3>Sign in</h3><p><Link href="/login">Sign in with GitHub</Link>. It is free.</p></li>
            <li><h3>Open a link</h3><p>Press <b>Try it</b> below. You will see the data as text.</p></li>
            <li><h3>Change it</h3><p>Edit the words in the link to ask for something else.</p></li>
          </ol>
          <div className="docs-callout">
            <p><strong>There is no public API key yet.</strong> You cannot call this from your own app or server.</p>
            <p>Endpoints marked <span className="docs-access docs-access-site">Signed-in website</span> work in your signed-in browser. Put <code>/backend</code> in front of the path. Ones marked <span className="docs-access docs-access-key">Needs a key</span> are shown so you know what exists.</p>
          </div>
        </section>

        <section id="tasks">
          <h2>Common tasks</h2>
          <div className="docs-tasks">
            {tasks.map((task) => (
              <article key={task.title} className={task.code ? "docs-task docs-task-wide" : "docs-task"}>
                <h3>{task.title}</h3>
                <p>{task.text}</p>
                {task.tryPath && <><code className="docs-link">/backend/{task.tryPath}</code><a className="button button-sm button-primary" href={`/backend/${task.tryPath}`} target="_blank" rel="noreferrer">Try it ↗</a></>}
                {task.code && <Code label="Copy and paste" text={task.code} />}
                {task.link && <Link className="button button-sm" href={task.link[0]} prefetch={false}>{task.link[1]}</Link>}
              </article>
            ))}
          </div>
        </section>

        <section id="words">
          <h2>Words to know</h2>
          <dl className="docs-limits">{words.map(([word, meaning]) => <div key={word}><dt>{word}</dt><dd>{meaning}</dd></div>)}</dl>
        </section>

        <section id="data">
          <h2>What you can get</h2>
          <p className="hint">Counted on 30–31 December 2026.</p>
          <ul className="docs-cards">
            {data.map(([title, detail, source]) => <li key={title}><h3>{title}</h3><p>{detail}</p><span>{source}</span></li>)}
          </ul>
          <h3 className="docs-sub">You will never get</h3>
          <ul className="docs-never">{never.map((item) => <li key={item}>{item}</li>)}</ul>
        </section>

        <section id="rules">
          <h2>Simple rules</h2>
          <dl className="docs-limits">
            <div><dt>Money</dt><dd>Text, never a number, so nothing is rounded: <code>{`{"currency":"GRAM","amount":"17.289000000"}`}</code></dd></div>
            <div><dt>Time</dt><dd>UTC, like <code>2026-12-31T06:31:28Z</code>.</dd></div>
            <div><dt>Pages</dt><dd>Lists come in pages. Send <code>next_cursor</code> back as <code>cursor</code>. Keep the same filters.</dd></div>
            <div><dt>Speed limit</dt><dd>20 requests at once, then 10 a second. Website users share this limit.</dd></div>
            <div><dt>Unknown values</dt><dd><code>null</code> means we do not know. It does not mean zero.</dd></div>
          </dl>
          <h3 className="docs-sub">When something goes wrong</h3>
          <dl className="docs-limits">{errors.map(([code, means, todo]) => <div key={code}><dt>{code}</dt><dd><b>{means}</b> {todo}</dd></div>)}</dl>
          <Code label="An error looks like this" text={`{
  "status": 400,
  "code": "VALIDATION_FAILED",
  "detail": "Invalid where clause.",
  "request_id": "8c5ac616ae490d20965e000bab706690"
}`} />
          <h3 className="docs-sub">With a key, on the server</h3>
          <Code label="Server" text={`curl -H "X-API-Key: $FALCN_API_KEY" http://127.0.0.1:8080/v1/usernames/news`} />
        </section>

        <section id="search-guide">
          <h2>How to search</h2>
          <p>A condition is: a field, a test, and a value.</p>
          <Code label="One condition" text={`{ "where": { "listed": { "eq": true } } }`} />
          <p>Join conditions with <code>and</code>, <code>or</code> or <code>not</code>.</p>
          <Code label="Two conditions" text={`{ "where": { "and": [
  { "model": { "in": ["Allamanda", "Aetheris"] } },
  { "listed": { "eq": true } }
] } }`} />
          <dl className="docs-limits">
            <div><dt>collection, market, listing.currency</dt><dd><code>eq</code> is, <code>ne</code> is not, <code>in</code> any of, <code>not_in</code> none of</dd></div>
            <div><dt>model, pattern, backdrop</dt><dd>The same four, and <code>exists</code></dd></div>
            <div><dt>listed</dt><dd><code>eq</code> or <code>ne</code> with true or false</dd></div>
            <div><dt>num</dt><dd>Also <code>gte</code> at least, <code>lte</code> at most, <code>between</code>. Write numbers as text: <code>{`{"num":{"eq":"5"}}`}</code></dd></div>
            <div><dt>listing.price_native</dt><dd>Price tests, in the smallest unit: Stars, or billionths of a GRAM</dd></div>
          </dl>
          <p className="hint">At most 64 conditions, 4 levels deep. A price sort leaves out gifts with no price in that currency.</p>
        </section>

        <div id="reference" className="docs-reference">
          <h2>All endpoints</h2>
          <p className="hint">Press a row to open it.</p>
          <DocsEndpoints groups={groups} />
        </div>

        <section id="limits">
          <h2>Good to know</h2>
          <dl className="docs-limits">{limits.map(([title, detail]) => <div key={title}><dt>{title}</dt><dd>{detail}</dd></div>)}</dl>
          <p className="hint">Falcn is independent. It is not made or endorsed by Telegram. Check the marketplace before you buy.</p>
        </section>
      </div>
    </div>
  );
}
