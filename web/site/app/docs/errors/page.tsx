import type { Metadata } from "next";
import Link from "next/link";
import { ERRORS, errorAnchor } from "@/lib/errors";
import { GuideSearch } from "@/components/guide-search";
import { JsonLd } from "@/components/json-ld";
import { breadcrumbList, docsTrail } from "@/lib/seo";

export const metadata: Metadata = {
  title: "Error reference",
  description:
    "Understand trqsh error codes and find clear fixes for authentication, tunnel quotas, domains and connection issues.",
};

export default function ErrorsPage() {
  return (
    <div className="shell docs-page">
      <JsonLd data={breadcrumbList(docsTrail("Error reference", "errors"))} />
      <p className="docs-breadcrumb">
        <Link href="/docs">Docs</Link> / Reference
      </p>
      <div className="docs-title-row">
        <h1 className="concept-heading">Error reference</h1>
        <GuideSearch />
      </div>
      <p className="docs-introduction">
        A clear explanation and a next step for each tunnel error.
      </p>
      <div className="error-list">
        {ERRORS.map((error) => (
          <section
            id={errorAnchor(error.code)}
            key={error.code}
            className="sketch-card"
          >
            <code>{error.code}</code>
            <h2>{error.title}</h2>
            <p>{error.detail}</p>
            <p>{error.fix}</p>
            {error.upgrade && (
              <p>
                <Link href="/pricing">Compare plans →</Link>
              </p>
            )}
          </section>
        ))}
      </div>
      <aside className="guide-note quiet-note">
        <p>
          Still stuck? Check the{" "}
          <Link href="/docs/troubleshooting">troubleshooting guide</Link>.
        </p>
      </aside>
    </div>
  );
}
