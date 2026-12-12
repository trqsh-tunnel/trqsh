import { useEffect, useState } from "react";
import {
  Activity,
  ArrowUpRight,
  BookOpen,
  CreditCard,
  Globe2,
  KeyRound,
  Network,
  Settings,
  SquareTerminal,
  UserRound,
} from "lucide-react";
import { agent, cloud } from "@/lib/agent";
import type { Me } from "@/lib/types";
import { cn } from "@/lib/utils";

export type Screen =
  | "tunnels"
  | "inspector"
  | "domains"
  | "keys"
  | "billing"
  | "settings"
  | "account";
const items = [
  { id: "tunnels", label: "Tunnels", icon: Globe2, shortcut: "1" },
  { id: "inspector", label: "Inspector", icon: Activity, shortcut: "2" },
  { id: "domains", label: "Domains", icon: Network, shortcut: "3" },
  { id: "keys", label: "API keys", icon: KeyRound, shortcut: "4" },
  { id: "billing", label: "Plan & usage", icon: CreditCard, shortcut: "5" },
] as const;

export function ActivityRail({
  active,
  onSelect,
  requestCount,
  terminalOpen,
  terminalLive,
  onToggleTerminal,
}: {
  active: Screen;
  onSelect: (s: Screen) => void;
  requestCount: number;
  terminalOpen: boolean;
  terminalLive: boolean;
  onToggleTerminal: () => void;
}) {
  const [me, setMe] = useState<Me | null>(null);
  useEffect(() => {
    let alive = true;
    cloud
      .me()
      .then((m) => {
        if (alive) setMe(m);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, []);
  const name = me?.user.name || me?.user.email || "Your account";
  return (
    <aside className="workspace-sidebar">
      <div className="sidebar-heading">
        <span className="workspace-symbol">
          <img src="/brand/trqsh.png" alt="" />
        </span>
        <div>
          <strong>My workspace</strong>
          <span>LOCAL → EVERYWHERE</span>
        </div>
      </div>
      <nav aria-label="Workspace navigation" className="sidebar-nav">
        <span className="sidebar-label">WORKSPACE</span>
        {items.map(({ id, label, icon: Icon, shortcut }) => (
          <button
            key={id}
            className={cn("sidebar-item", active === id && "is-active")}
            onClick={() => onSelect(id)}
            aria-current={active === id ? "page" : undefined}
            title={`${label} (Ctrl/Cmd + ${shortcut})`}
          >
            <Icon size={18} />
            <span>{label}</span>
            {id === "inspector" && requestCount > 0 && (
              <small>{requestCount > 99 ? "99+" : requestCount}</small>
            )}
          </button>
        ))}
      </nav>
      <div className="sidebar-tools">
        <button
          className={cn("sidebar-item", terminalOpen && "is-active")}
          onClick={onToggleTerminal}
          aria-pressed={terminalOpen}
          title="Terminal (Ctrl + `)"
        >
          <SquareTerminal size={18} />
          <span>Terminal</span>
          {terminalLive && (
            <i className="sidebar-live" aria-label="Session running" />
          )}
        </button>
        <button
          className="sidebar-item"
          onClick={() => agent.openURL("https://trqsh.uz/docs")}
        >
          <BookOpen size={18} />
          <span>Documentation</span>
          <ArrowUpRight size={13} />
        </button>
        <button
          className={cn("sidebar-item", active === "settings" && "is-active")}
          onClick={() => onSelect("settings")}
          aria-current={active === "settings" ? "page" : undefined}
        >
          <Settings size={18} />
          <span>Settings</span>
        </button>
      </div>
      <button
        className={cn("sidebar-profile", active === "account" && "is-active")}
        onClick={() => onSelect("account")}
        aria-label="Your account"
        aria-current={active === "account" ? "page" : undefined}
      >
        <span className="profile-avatar">
          {me ? name.charAt(0).toUpperCase() : <UserRound size={18} />}
        </span>
        <span className="profile-details">
          <strong>{name}</strong>
          <span>{me?.plan || "Personal"} workspace</span>
        </span>
        <ArrowUpRight size={14} />
      </button>
    </aside>
  );
}
