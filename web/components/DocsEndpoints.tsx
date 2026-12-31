"use client";

import { useState } from "react";
import CopyButton from "@/components/CopyButton";
import type { Access, Endpoint, Group, Row } from "@/lib/docs";

export const accessLabels: Record<Access, string> = { open: "No key needed", site: "Key or browser", key: "Needs a key", web: "Website only" };

export function Code({ text, label }: { text: string; label: string }) {
  return (
    <figure className="docs-code">
      <figcaption>{label}<CopyButton text={text} className="chip">Copy</CopyButton></figcaption>
      <pre><code>{text}</code></pre>
    </figure>
  );
}

function Fields({ title, rows }: { title: string; rows: Row[] }) {
  return (
    <div>
      <h4>{title}</h4>
      <dl className="docs-params">{rows.map(([name, meaning]) => <div key={name}><dt>{name}</dt><dd>{meaning}</dd></div>)}</dl>
    </div>
  );
}

function EndpointCard({ endpoint, open }: { endpoint: Endpoint; open: boolean }) {
  return (
    <details className="docs-endpoint" open={open || undefined}>
      <summary>
        <strong>{endpoint.title}</strong>
        <span className={`docs-access docs-access-${endpoint.access}`}>{accessLabels[endpoint.access]}</span>
        <span className="docs-route">
          <span className={`method-chip method-${endpoint.method.toLowerCase()}`}>{endpoint.method}</span>
          <code>{endpoint.path}</code>
        </span>
        <small>{endpoint.summary}</small>
      </summary>
      <div className="docs-endpoint-body">
        {endpoint.params && <Fields title="You send" rows={endpoint.params} />}
        {endpoint.returns && <Fields title="You get back" rows={endpoint.returns} />}
        {endpoint.notes?.map((note) => <p key={note} className="docs-note">{note}</p>)}
        {endpoint.tryPath && <p><a className="button button-sm button-primary" href={`/backend/${endpoint.tryPath}`} target="_blank" rel="noreferrer">Try it ↗</a> <span className="hint">Sign in first. Opens real data.</span></p>}
        {endpoint.body && <Code label="Example: what you send" text={endpoint.body} />}
        {endpoint.response && <Code label="Example: what you get back (shortened)" text={endpoint.response} />}
      </div>
    </details>
  );
}

// Type a word to narrow the list; matches open so the answer is visible.
export default function DocsEndpoints({ groups }: { groups: Group[] }) {
  const [term, setTerm] = useState("");
  const needle = term.trim().toLowerCase();
  const shown = groups
    .map((group) => ({ ...group, endpoints: group.endpoints.filter((e) => !needle || [group.title, e.title, e.path, e.summary, ...(e.returns ?? []).flat(), ...(e.params ?? []).flat()].join(" ").toLowerCase().includes(needle)) }))
    .filter((group) => group.endpoints.length);
  return (
    <>
      <input type="search" className="docs-filter" value={term} onChange={(event) => setTerm(event.target.value)}
        placeholder="Find an endpoint: price, username, history…" aria-label="Find an endpoint" />
      {shown.map((group) => (
        <section key={group.id} id={group.id}>
          <h2>{group.title}</h2>
          <p className="hint">{group.intro}</p>
          {group.endpoints.map((endpoint) => <EndpointCard key={endpoint.method + endpoint.path} endpoint={endpoint} open={needle.length > 2 && group.endpoints.length < 4} />)}
        </section>
      ))}
      {!shown.length && <p className="card">No endpoint matches “{term}”.</p>}
    </>
  );
}
