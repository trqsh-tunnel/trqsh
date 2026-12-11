import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { loadOpenApi, type ApiSchema } from "@/lib/openapi";
import { GuideSearch } from "@/components/guide-search";
import { JsonLd } from "@/components/json-ld";
import { breadcrumbList, docsTrail } from "@/lib/seo";

export const metadata: Metadata = { title: "Control API", description: "Explore the trqsh Control API: authentication, tunnel sessions, domains, usage, request parameters and response schemas." };

function Schema({ schema }: { schema: ApiSchema }) {
  return <div>
    {schema.fields.length > 0 ? <table><thead><tr><th>Field</th><th>Type</th><th>Description</th></tr></thead><tbody>{schema.fields.map(field => <tr key={field.name}><td><code>{field.name}</code>{field.required && <span> · required</span>}</td><td><code>{field.type}</code></td><td>{field.description}{field.constraints && <p>{field.constraints}</p>}</td></tr>)}</tbody></table> : <p><code>{schema.type}</code></p>}
    <details><summary>Schema definition</summary><pre><code>{schema.definition}</code></pre></details>
  </div>;
}

export default function ApiPage() {
  const api = loadOpenApi();
  if (!api) notFound();
  return <div className="shell docs-page">
    <JsonLd data={breadcrumbList(docsTrail("Control API", "api"))} />
    <p className="docs-breadcrumb"><Link href="/docs">Docs</Link> / Reference / v{api.version}</p>
    <div className="docs-title-row"><h1 className="concept-heading">Control API</h1><GuideSearch /></div>
    <p className="docs-introduction">Build with trqsh. Manage your account, tunnels and domains through the Control API. <a href="/openapi.yaml">Download OpenAPI →</a></p>
    <div className="guide-layout">
      <div>{api.groups.map(group => <section key={group.anchor} id={group.anchor} className="api-group">
        <h2>{group.name}</h2>
        {group.operations.map(operation => <details key={operation.id} id={operation.id} className="api-operation">
          <summary><span className="api-method">{operation.method}</span><code>{operation.path}</code><span>{operation.summary}</span></summary>
          <div className="prose">
            {operation.description && <p>{operation.description}</p>}
            <p>{operation.auth ? "Authentication required. Send your bearer token in the Authorization header." : "This endpoint does not require authentication."}</p>
            {operation.params.length > 0 && <table><thead><tr><th>Parameter</th><th>Location</th><th>Type</th><th>Description</th></tr></thead><tbody>{operation.params.map(param => <tr key={`${param.in}-${param.name}`}><td><code>{param.name}</code>{param.required && " · required"}</td><td>{param.in}</td><td>{param.type}</td><td>{param.description}{param.constraints && <p>{param.constraints}</p>}</td></tr>)}</tbody></table>}
            {operation.requestBody && <><h3>Request body{operation.requestBody.required && " (required)"}</h3><p>{operation.requestBody.mediaType}</p>{operation.requestBody.schema && <Schema schema={operation.requestBody.schema} />}</>}
            <h3>Responses</h3>{operation.responses.map(response => <div key={response.status}><p><strong>{response.status}</strong> — {response.description}</p>{response.schema && <Schema schema={response.schema} />}</div>)}
          </div>
        </details>)}
      </section>)}</div>
      <aside className="guide-contents"><h2>API sections</h2>{api.groups.map(group => <a key={group.anchor} href={`#${group.anchor}`}>{group.name}</a>)}</aside>
    </div>
    <section id="schemas" className="api-group"><h2>Shared schemas</h2>{api.schemas.map(schema => <details key={schema.name} className="api-operation"><summary>{schema.name}</summary><div className="prose"><Schema schema={schema} /></div></details>)}</section>
  </div>;
}
