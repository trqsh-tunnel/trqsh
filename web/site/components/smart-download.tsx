"use client";

import * as React from "react";
import Link from "next/link";
import { Apple, ArrowRight, ArrowUpRight, Download, Monitor, AppWindow } from "lucide-react";
import { OS_DOWNLOADS, OS_LABEL, OS_ORDER, desktopReleaseUrl, primaryAsset, type OSId } from "@/lib/downloads";
import { detectOS } from "@/lib/detect";
import { site } from "@/lib/site";
import { cn } from "@/lib/utils";
import { buttonVariants } from "./ui/button";

const icons = { macos: Apple, windows: Monitor, linux: AppWindow };

/**
 * Desktop download picker (plan/13): detects the visitor's OS, then offers the
 * matching desktop installer (direct release asset) plus every other asset for
 * that OS and the exact release page. No CLI, no package managers, no scripts.
 */
export function SmartDownload({ variant = "card", className }: { variant?: "hero" | "card"; className?: string }) {
  const [os, setOs] = React.useState<OSId>("macos");
  const [suggested, setSuggested] = React.useState(false);

  React.useEffect(() => {
    const mobile = /Android|iPhone|iPad/i.test(navigator.userAgent) ||
      (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
    if (mobile) return;
    setOs(detectOS());
    setSuggested(true);
  }, []);

  const platform = OS_DOWNLOADS[os];
  const primary = primaryAsset(os);

  if (variant === "hero") return (
    <div className={cn("flex flex-wrap gap-3", className)}>
      <Link href="/download" className={buttonVariants({ size: "xl" })}><Download size={16} aria-hidden="true" /> Download the app</Link>
      <a href={`${site.docsUrl}/getting-started/quickstart`} className={buttonVariants({ variant: "outline", size: "xl" })}>Quickstart <ArrowRight size={16} aria-hidden="true" /></a>
    </div>
  );

  return (
    <section id="download-app" aria-label="Desktop app download" className={cn("cli-installer", className)}>
      <div className="cli-platform-bar">
        <div role="group" aria-label="Operating system" className="flex flex-wrap gap-5 sm:gap-8">
          {OS_ORDER.map(id => {
            const Icon = icons[id];
            return <button type="button" key={id} aria-pressed={os === id} onClick={() => { setOs(id); setSuggested(false); }} className={cn("cli-platform-button", os === id && "is-selected")}>
              <Icon size={16} aria-hidden="true" />{OS_LABEL[id]}
            </button>;
          })}
        </div>
        <span className="text-xs text-muted">{suggested ? "Suggested for your device" : "Choose your platform"}</span>
      </div>
      <div className="cli-install-grid">
        <div className="cli-install-intro">
          <p className="eyebrow">The desktop app</p>
          <h2 className="mt-3 text-2xl font-semibold tracking-tight">One installer. No terminal required.</h2>
          <p className="mt-3 max-w-sm text-sm leading-relaxed text-secondary">Download trqsh for {platform.name}, open it, sign in, and start a tunnel from the app.</p>
          <p className="mt-5 text-xs leading-relaxed text-muted">Coming from the old CLI? Your ~/.trqsh sign-in and tunnels carry over unchanged.</p>
        </div>
        <div className="min-w-0">
          <a href={primary.href} className={cn(buttonVariants({ size: "lg" }), "w-full sm:w-auto")} data-desktop-download>
            <Download size={16} aria-hidden="true" /> Download for {platform.name}
          </a>
          <p className="mt-3 text-xs leading-relaxed text-secondary">
            <span className="font-mono">v{site.desktopVersion} · {primary.label} · {primary.kind}</span>
            {platform.note && <> — {platform.note}</>}
          </p>
          <ul className="mt-4 space-y-2">
            {platform.assets.map(asset => (
              <li key={asset.href} className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
                <a href={asset.href} className="inline-flex items-center gap-1 underline underline-offset-4" data-desktop-download>{asset.label}</a>
                <span className="text-xs text-muted">{asset.kind}</span>
              </li>
            ))}
          </ul>
          <a href={desktopReleaseUrl} className="mt-4 inline-flex items-center gap-1 text-xs text-secondary underline underline-offset-4">
            All downloads &amp; release notes for v{site.desktopVersion} <ArrowUpRight size={12} aria-hidden="true" />
          </a>
        </div>
      </div>
    </section>
  );
}
