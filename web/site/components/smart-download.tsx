"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { Apple, AppWindow, Download, Monitor } from "lucide-react";
import { OS_DOWNLOADS, OS_LABEL, OS_ORDER, desktopReleaseUrl, primaryAsset, type OSId } from "@/lib/downloads";
import { detectOS } from "@/lib/detect";
import { site } from "@/lib/site";

const icons = { macos: Apple, windows: Monitor, linux: AppWindow };

export function SmartDownload({ variant = "card", className = "" }: { variant?: "hero" | "card"; className?: string }) {
  const [os, setOs] = useState<OSId>("macos");
  useEffect(() => {
    const mobile = /Android|iPhone|iPad/i.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
    if (!mobile) setOs(detectOS());
  }, []);
  const platform = OS_DOWNLOADS[os];
  const primary = primaryAsset(os);
  if (variant === "hero") return <div className={`hero-actions ${className}`}><Link href="/download" className="sketch-button yellow">Get trqsh</Link><Link href="/docs/quickstart">Read the quickstart</Link></div>;
  return <section id="download-app" aria-label="Desktop app download" className={`download-panel sketch-card ${className}`}>
    <div role="group" aria-label="Operating system" className="platform-selector">
      {OS_ORDER.map(id => { const Icon = icons[id]; return <button type="button" key={id} aria-pressed={os === id} onClick={() => setOs(id)}><Icon size={18} aria-hidden="true" />{OS_LABEL[id]}</button>; })}
    </div>
    <div className="download-content">
      <div><h2>A little app.<br />A world of possibilities.</h2><p>Install trqsh for {platform.name}, sign in, and give your local app a public address. Everything you need is bundled.</p><p className="download-version">Desktop v{site.desktopVersion} · {primary.kind}</p></div>
      <div>
        <a href={primary.href} className="sketch-button yellow" data-desktop-download><span className="inline-flex items-center gap-3"><Download size={18} aria-hidden="true" />Download for {platform.name}</span></a>
        <ul className="download-assets">{platform.assets.map(asset => <li key={asset.href}><a href={asset.href} data-desktop-download>{asset.label}</a><small>{asset.kind}</small></li>)}</ul>
        {platform.note && <p className="text-base">{platform.note}</p>}
        <p className="text-base"><a href={desktopReleaseUrl}>All downloads &amp; release notes ↗</a></p>
      </div>
    </div>
  </section>;
}
