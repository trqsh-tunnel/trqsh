import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { docDescription, docEntry, docsNav, loadDoc, mdSlugs } from "@/lib/docs";
import { DocsContent } from "@/components/docs-content";
import { GuideSearch } from "@/components/guide-search";
import { QuickstartPage } from "@/components/quickstart-page";
import { JsonLd } from "@/components/json-ld";
import { breadcrumbList, docsTrail } from "@/lib/seo";

export const dynamicParams = false;
export function generateStaticParams() { return mdSlugs.map(slug => ({ slug })); }

export async function generateMetadata({ params }: { params: Promise<{ slug: string }> }): Promise<Metadata> {
  const { slug } = await params;
  const entry = docEntry(slug);
  const doc = loadDoc(slug);
  return { title: entry?.title ?? "Guide", description: doc ? docDescription(doc.html, entry?.description) : entry?.description };
}

export default async function GuidePage({ params }: { params: Promise<{ slug: string }> }) {
  const { slug } = await params;
  const entry = docEntry(slug);
  const doc = loadDoc(slug);
  if (!entry || !doc) notFound();
  const data = <JsonLd data={breadcrumbList(docsTrail(entry.title, slug))} />;
  if (slug === "quickstart") return <>{data}<QuickstartPage /></>;
  const entries = docsNav.flatMap(category => category.items);
  const next = entries[entries.findIndex(item => item.slug === slug) + 1];
  const category = docsNav.find(group => group.items.some(item => item.slug === slug));
  const html = doc.html.replace(/^<h1[^>]*>[\s\S]*?<\/h1>\s*/, "");

  return <div className="shell docs-page">
    {data}
    <p className="docs-breadcrumb"><Link href="/docs">Docs</Link> / {category?.title}</p>
    <div className="docs-title-row"><h1 className="concept-heading">{entry.title}</h1><GuideSearch /></div>
    <div className="guide-layout">
      <DocsContent html={html} />
      <aside className="guide-contents"><h2>In this guide</h2>{doc.toc.filter(item => item.level === 2).map(item => <a key={item.id} href={`#${item.id}`}>{item.text}</a>)}<Link href="/docs">← Quickstart</Link></aside>
    </div>
    {next && <p className="docs-next">Next: <Link href={`/docs/${next.slug}`}>{next.title}</Link></p>}
  </div>;
}
