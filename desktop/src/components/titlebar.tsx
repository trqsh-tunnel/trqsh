import { useEffect, useState } from "react";
import { Moon, Sun } from "lucide-react";
import type { Theme } from "@/lib/theme";
import { Brand } from "./brand";
import { WindowControls } from "./window-controls";

export function Titlebar({
  os,
  theme,
  onToggleTheme,
  onClose,
}: {
  os: string;
  theme: Theme;
  onToggleTheme: () => void;
  onClose: () => void;
}) {
  const [systemDark, setSystemDark] = useState(
    () => matchMedia("(prefers-color-scheme: dark)").matches,
  );
  useEffect(() => {
    const query = matchMedia("(prefers-color-scheme: dark)");
    const sync = () => setSystemDark(query.matches);
    query.addEventListener("change", sync);
    return () => query.removeEventListener("change", sync);
  }, []);
  const dark = theme === "dark" || (theme === "system" && systemDark);
  return (
    <header
      className={
        os === "macos" || os === "darwin" ? "titlebar is-mac" : "titlebar"
      }
      data-tauri-drag-region
    >
      <div className="titlebar-brand" data-tauri-drag-region>
        <Brand />
      </div>
      <div className="titlebar-drag" data-tauri-drag-region />
      <div className="titlebar-actions">
        <button
          className="titlebar-theme"
          onClick={onToggleTheme}
          aria-label={dark ? "Switch to light theme" : "Switch to dark theme"}
          title={dark ? "Switch to light theme" : "Switch to dark theme"}
        >
          {dark ? <Sun size={17} /> : <Moon size={17} />}
        </button>
        <WindowControls os={os} onClose={onClose} />
      </div>
    </header>
  );
}
