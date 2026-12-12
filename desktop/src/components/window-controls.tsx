import { useEffect, useState } from "react";
import { Copy, Minus, Square, X } from "lucide-react";
import { hasTauri, host } from "@/lib/agent";

export function WindowControls({
  os,
  onClose,
}: {
  os: string;
  onClose: () => void;
}) {
  const [maximized, setMaximized] = useState(false);
  useEffect(() => {
    let alive = true;
    let unlisten: (() => void) | undefined;
    const sync = () =>
      host
        .isMaximized()
        .then((v) => {
          if (alive) setMaximized(v);
        })
        .catch(() => {});
    void sync();
    if (hasTauri())
      void import("@tauri-apps/api/window")
        .then(async ({ getCurrentWindow }) => {
          const off = await getCurrentWindow().onResized(() => {
            void sync();
          });
          if (alive) unlisten = off;
          else off();
        })
        .catch(() => {});
    return () => {
      alive = false;
      unlisten?.();
    };
  }, []);
  const mac = os === "darwin" || os === "macos";
  return (
    <div
      className={`window-controls${mac ? " mac-controls" : ""}`}
      aria-label="Window controls"
    >
      <button
        className="window-minimize"
        title="Minimize window"
        aria-label="Minimize window"
        onClick={() => {
          void host.minimize();
        }}
      >
        <Minus size={14} />
      </button>
      <button
        className="window-maximize"
        title={maximized ? "Restore window" : "Maximize window"}
        aria-label={maximized ? "Restore window" : "Maximize window"}
        onClick={async () => {
          await host.toggleMaximize();
          setMaximized(await host.isMaximized());
        }}
      >
        {maximized ? <Copy size={12} /> : <Square size={12} />}
      </button>
      <button
        className="window-close"
        title="Close window"
        aria-label="Close window"
        onClick={onClose}
      >
        <X size={16} />
      </button>
    </div>
  );
}
