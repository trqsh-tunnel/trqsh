"use client";

import { useEffect, useId, useRef, useState } from "react";
import Link from "next/link";
import { docsNav } from "@/lib/docs-nav";

const guides = docsNav.flatMap(category => category.items.map(item => ({ ...item, category: category.title })));

export function GuideSearch() {
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const id = useId();
  const needle = query.trim().toLowerCase();
  const results = guides.filter(guide => `${guide.title} ${guide.category} ${guide.description ?? ""}`.toLowerCase().includes(needle));
  useEffect(() => {
    if (!open) return;
    const close = (event: PointerEvent) => { if (!ref.current?.contains(event.target as Node)) setOpen(false); };
    document.addEventListener("pointerdown", close);
    return () => document.removeEventListener("pointerdown", close);
  }, [open]);

  return <div ref={ref} className="guide-search" onBlur={event => { if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false); }} onKeyDown={event => {
    if (event.key === "Escape") { input.current?.focus(); setOpen(false); }
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      setOpen(true);
      const links = Array.from(ref.current?.querySelectorAll<HTMLAnchorElement>(".guide-results a") ?? []);
      const index = links.indexOf(document.activeElement as HTMLAnchorElement);
      const next = event.key === "ArrowDown" ? index + 1 : index - 1;
      if (next < 0) input.current?.focus(); else links[Math.min(next, links.length - 1)]?.focus();
    }
  }}>
    <label htmlFor={id} className="sr-only">Find a guide</label>
    <input ref={input} id={id} type="search" placeholder="Find a guide" value={query} autoComplete="off" aria-expanded={open} aria-controls={`${id}-results`} onFocus={() => setOpen(true)} onChange={event => { setQuery(event.target.value); setOpen(true); }} />
    {open && <div id={`${id}-results`} className="guide-results" aria-label="Matching guides">
      <span className="sr-only" role="status">{results.length} matching guides</span>
      {results.length ? results.map(guide => <Link key={guide.slug} href={`/docs/${guide.slug}`} onClick={() => { setOpen(false); setQuery(""); }}><strong>{guide.title}</strong><small>{guide.description ?? guide.category}</small></Link>) : <p>No guides found. Try “tunnel”, “installation” or “API”.</p>}
    </div>}
  </div>;
}
