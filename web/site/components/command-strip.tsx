"use client";

import { useEffect, useRef, useState } from "react";

export function CommandStrip({ command, secondary, prompt = false }: { command: string; secondary?: string; prompt?: boolean }) {
  const [status, setStatus] = useState<"idle" | "copied" | "error">("idle");
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  const copy = async () => {
    clearTimeout(timer.current);
    try {
      await navigator.clipboard.writeText([command, secondary].filter(Boolean).join("\n"));
      setStatus("copied");
    } catch { setStatus("error"); }
    timer.current = setTimeout(() => setStatus("idle"), 2400);
  };
  return <div className="command-strip">
    <code>{prompt && <span aria-hidden="true">$ </span>}{command}</code>
    {secondary && <code className="command-secondary">{secondary}</code>}
    <button type="button" onClick={copy} aria-label={`Copy ${[command, secondary].filter(Boolean).join(" and ")}`}><span role="status">{status === "copied" ? "Copied!" : status === "error" ? "Try again" : "Copy"}</span></button>
  </div>;
}
