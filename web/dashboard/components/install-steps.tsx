"use client";

import * as React from "react";
import { Download } from "lucide-react";
import { buttonVariants } from "@/components/ui/button";
import { cn } from "@/lib/utils";

const SITE_URL = process.env.NEXT_PUBLIC_TRQSH_SITE_URL || "https://trqsh.uz";

function Step({
  n,
  title,
  last,
  children,
}: {
  n: number;
  title: string;
  last?: boolean;
  children: React.ReactNode;
}) {
  return (
    <li className="relative flex gap-4 pb-6 last:pb-0">
      {!last && <span className="absolute bottom-0 left-3 top-8 w-px bg-border" aria-hidden="true" />}
      <span className="relative z-[1] flex h-6 w-6 shrink-0 items-center justify-center rounded-full border border-border-strong bg-surface font-mono text-[11px] font-medium">
        {n}
      </span>
      <div className="min-w-0 flex flex-1 flex-col gap-2">
        <p className="text-sm font-medium leading-6">{title}</p>
        <div className="flex flex-col gap-2 text-sm text-secondary">{children}</div>
      </div>
    </li>
  );
}

/**
 * Desktop-only onboarding (plan/13): the supported client is the desktop app,
 * so the web dashboard no longer teaches shell installers / CLI commands.
 * Step 1 links to the OS-aware download page; steps 2–3 happen inside the app
 * (its sign-in reuses the same ~/.trqsh agent state as a legacy CLI install).
 */
export function InstallSteps() {
  return (
    <ol className="flex flex-col">
      <Step n={1} title="Install the desktop app">
        <p>One native installer for Windows, macOS and Linux — no terminal needed.</p>
        <a href={`${SITE_URL}/download`} className={cn(buttonVariants({}), "w-fit")} data-desktop-download>
          <Download className="h-4 w-4" aria-hidden="true" /> Download trqsh
        </a>
      </Step>
      <Step n={2} title="Sign in inside the app">
        <p>Open trqsh and sign in with GitHub or Google. Already used the old CLI? Your sign-in carries over.</p>
      </Step>
      <Step n={3} title="Start a tunnel from the app" last>
        <p>Pick your local service (or enter its port, e.g. 3000) and copy the public URL from the tunnel card.</p>
      </Step>
    </ol>
  );
}
