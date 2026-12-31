import Link from "next/link";
import { policyLinks, policyUpdatedOn, type PolicyDocument } from "@/lib/policies";
import { site } from "@/lib/site";
import { Reveal } from "./reveal";

const updatedOn = new Date(policyUpdatedOn).toLocaleDateString("en-US", { dateStyle: "long", timeZone: "UTC" });

export function PolicyPage({ document }: { document: PolicyDocument }) {
  return <div className="shell simple-page">
    <nav className="policy-tabs" aria-label="Policy navigation">{policyLinks.map(link => <Link key={link.href} href={link.href} aria-current={link.href === document.href ? "page" : undefined}>{link.label}</Link>)}</nav>
    <header className="page-introduction"><h1 className="concept-heading">{document.title}</h1><p>{document.introduction}</p><div className="policy-date">Updated <time dateTime={policyUpdatedOn}>{updatedOn}</time> · {document.readingTime}</div></header>
    <div className="policy-highlights" aria-label="At a glance">{document.summary.map((item, index) => <Reveal key={item.label} delay={index * 60}><h2>{item.label}</h2><p>{item.text}</p></Reveal>)}</div>
    <div className="guide-layout">
      <article className="prose policy-document" aria-label={document.title}>{document.sections.map(section => <section key={section.id} id={section.id}><h2>{section.title}</h2>{section.content}</section>)}</article>
      <nav className="guide-contents" aria-label="On this page"><h2>On this page</h2>{document.sections.map(section => <a key={section.id} href={`#${section.id}`}>{section.title}</a>)}</nav>
    </div>
    <aside className="sketch-card policy-contact"><h2>Questions? We’re here.</h2><p>For policy questions or account requests, write to <a href={`mailto:${site.supportEmail}`}>{site.supportEmail}</a>.</p></aside>
  </div>;
}
