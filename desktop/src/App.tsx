import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Activity,
  BookOpen,
  CreditCard,
  DownloadCloud,
  ExternalLink,
  Globe,
  KeyRound,
  LayoutDashboard,
  LogOut,
  Moon,
  Network,
  Plus,
  Power,
  Settings as SettingsIcon,
  SquareTerminal,
  Sun,
  User,
  X,
} from "lucide-react";
import {
  agent,
  host,
  waitForSession,
  type AppSettings,
  type HostInfo,
  type RemoteStart,
  type UpdateInfo,
} from "@/lib/agent";
import { friendlyError } from "@/lib/errors";
import type { AgentEvent, CapturedRequest, Status, Tunnel } from "@/lib/types";
import { applyTheme, storedTheme, type Theme } from "@/lib/theme";
import { useHotkeys, type Hotkey } from "@/lib/hooks";
import { ToastProvider, useToast } from "@/components/ui/toast";
import { Button } from "@/components/ui/button";
import { Titlebar } from "@/components/titlebar";
import { ActivityRail, type Screen } from "@/components/activity-rail";
import { CommandPalette, type Command } from "@/components/command-palette";
import { StartTunnelDialog } from "@/components/start-tunnel-dialog";
import { TerminalPanel } from "@/components/terminal-panel";
import { Splash } from "@/components/splash";
import { Login } from "@/screens/login";
import { Tunnels } from "@/screens/tunnels";
import { Inspector } from "@/screens/inspector";
import { Settings } from "@/screens/settings";
import { Account } from "@/screens/account";
import { Keys } from "@/screens/keys";
import { Domains } from "@/screens/domains";
import { Billing } from "@/screens/billing";

const MAX_CAPTURES = 200;

const emptyStatus: Status = {
  connected: false,
  account_id: "",
  plan: "free",
  edge: "",
  kind: "quic",
};

const isWebProto = (p: string) => p === "http" || p === "https" || p === "tls";

export default function App() {
  return (
    <ToastProvider>
      <Shell />
    </ToastProvider>
  );
}

function Shell() {
  const toast = useToast();
  const [booted, setBooted] = useState(false);
  const [bootAttempt, setBootAttempt] = useState(0);
  const [engineError, setEngineError] = useState<string | null>(null);
  const [authed, setAuthed] = useState(false);
  const [status, setStatus] = useState<Status>(emptyStatus);
  const [tunnels, setTunnels] = useState<Tunnel[]>([]);
  const [captures, setCaptures] = useState<CapturedRequest[]>([]);
  const [screen, setScreen] = useState<Screen>("tunnels");
  const [theme, setThemeState] = useState<Theme>(() => storedTheme());
  const [os, setOS] = useState("");
  const [env, setEnv] = useState<HostInfo | null>(null);
  const [minTray, setMinTray] = useState(true);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [newOpen, setNewOpen] = useState(false);
  const [update, setUpdate] = useState<UpdateInfo | null>(null);
  const [pairing, setPairing] = useState<RemoteStart | null>(null);
  const [terminalOpen, setTerminalOpen] = useState(false);
  const [terminalSessions, setTerminalSessions] = useState(0);

  const refreshTunnels = useCallback(() => {
    agent
      .list()
      .then(setTunnels)
      .catch(() => {});
    // Keep the transport pill fresh: it flips to "connected" once a tunnel
    // brings the edge session up (connection is lazy).
    agent
      .status()
      .then(setStatus)
      .catch(() => {});
  }, []);

  const hydrate = useCallback(() => {
    refreshTunnels();
    agent
      .recent()
      .then(setCaptures)
      .catch(() => {});
  }, [refreshTunnels]);

  // Latest-value refs so the long-lived SSE handler (registered once) can
  // execute paired-phone commands against current state, not boot-time state.
  const tunnelsRef = useRef(tunnels);
  const statusRef = useRef(status);
  const envRef = useRef(env);
  useEffect(() => {
    tunnelsRef.current = tunnels;
  }, [tunnels]);
  useEffect(() => {
    statusRef.current = status;
  }, [status]);
  useEffect(() => {
    envRef.current = env;
  }, [env]);

  const publishLines = useCallback((lines: string[]) => {
    if (!lines.length) return;
    agent.remotePublishLines(lines).catch(() => {});
  }, []);

  // Execute one allowlisted command typed on a paired phone (mirrors the
  // legacy console's remote allowlist: status, ls, http, stop, requests,
  // whoami, version, help — everything else is refused with a line back).
  const executeRemoteCommand = useCallback(
    async (raw: string) => {
      const cmd = raw.trim().replace(/^\/+/, "");
      if (!cmd) return;
      const parts = cmd.split(/\s+/);
      const name = (parts[0] ?? "").toLowerCase();
      const args = parts.slice(1);
      const lines: string[] = [`> /${cmd}`];
      const st = statusRef.current;
      const tls = tunnelsRef.current;
      try {
        switch (name) {
          case "status":
            lines.push(
              `connected=${st.connected} edge=${st.edge || "-"} transport=${st.kind} tunnels=${tls.length}`,
            );
            break;
          case "ls":
          case "list":
          case "ps":
            lines.push(
              ...(tls.length
                ? tls.map(
                    (t) =>
                      `${t.id} ${t.proto} ${t.public_url} -> ${t.local_addr} (${t.status})`,
                  )
                : ["no tunnels running"]),
            );
            break;
          case "http": {
            const addr = args.find((a) => !a.startsWith("-"));
            if (!addr) {
              lines.push("usage: http <port> [--subdomain name]");
              break;
            }
            let subdomain: string | undefined;
            for (let i = 0; i < args.length; i++) {
              if (
                (args[i] === "--subdomain" || args[i] === "-s") &&
                args[i + 1]
              ) {
                subdomain = args[i + 1];
              }
            }
            const t = await agent.startTunnel({
              name: "",
              proto: "http",
              addr,
              subdomain,
            });
            lines.push(`tunnel online: ${t.public_url}`);
            break;
          }
          case "stop": {
            const target = args[0];
            if (!target) {
              lines.push("usage: stop <id|all>");
              break;
            }
            if (target === "all") {
              for (const t of tls) await agent.stopTunnel(t.id).catch(() => {});
              lines.push("all tunnels stopped");
            } else {
              const t = tls.find(
                (x) =>
                  x.id === target ||
                  x.id.startsWith(target) ||
                  x.name === target,
              );
              if (!t) lines.push(`no tunnel matches ${target}`);
              else {
                await agent.stopTunnel(t.id);
                lines.push(`stopped ${t.public_url}`);
              }
            }
            break;
          }
          case "requests": {
            const caps = await agent.recent().catch(() => []);
            lines.push(
              ...(caps.length
                ? caps
                    .slice(-10)
                    .map((c) => `${c.method} ${c.path} -> ${c.status}`)
                : ["no captured requests"]),
            );
            break;
          }
          case "whoami":
          case "account":
          case "me":
            lines.push(
              `account=${st.account_id || "-"} plan=${st.plan} edge=${st.edge || "-"}`,
            );
            break;
          case "version":
            lines.push(`trqsh desktop ${envRef.current?.version ?? "dev"}`);
            break;
          case "help":
          case "?":
            lines.push(
              "commands: status, ls, http <port> [--subdomain name], stop <id|all>, requests, whoami, version",
            );
            break;
          case "start":
            lines.push(
              "saved-definition start isn't available from a paired phone — create the tunnel in the app",
            );
            break;
          default:
            lines.push(`command not allowed from a paired device: ${name}`);
        }
      } catch (e) {
        lines.push(`error: ${friendlyError(e)}`);
      }
      publishLines(lines);
    },
    [publishLines],
  );

  // While paired, keep the phone's header card fresh: publish a state
  // snapshot whenever tunnels/status change (deduped by JSON content, since
  // the 2s poll replaces the tunnels array every tick).
  const lastPublishedRef = useRef("");
  useEffect(() => {
    if (!pairing) {
      lastPublishedRef.current = "";
      return;
    }
    const state = {
      online: status.connected,
      edge: status.edge,
      tunnels: tunnels.map((t) => ({
        id: t.id,
        public_url: t.public_url,
        local_addr: t.local_addr,
        status: t.status,
        requests: t.metrics?.requests ?? 0,
      })),
    };
    const json = JSON.stringify(state);
    if (lastPublishedRef.current === json) return;
    lastPublishedRef.current = json;
    agent.remotePublishState(state).catch(() => {});
  }, [pairing, tunnels, status]);

  // Boot: environment (OS + deep links), the tray preference, and the session
  // (are we signed in? + current transport status).
  useEffect(() => {
    let alive = true;
    host
      .env()
      .then((e) => {
        if (!alive) return;
        setEnv(e);
        setOS(e.os);
      })
      .catch(() => {});
    agent
      .settings()
      .then((s) => alive && setMinTray(s.minimize_to_tray))
      .catch(() => {});
    setEngineError(null);
    waitForSession()
      .then((s) => {
        if (!alive) return;
        setStatus(s.status);
        setAuthed(s.authed);
        if (s.authed) {
          hydrate();
          // Migration welcome (plan/13 Phase 2): a session that already exists
          // at first desktop launch came from the retired CLI's ~/.trqsh — say
          // so once. Fresh in-app sign-ins set the flag silently (onConnected),
          // so brand-new users never see this.
          try {
            if (!localStorage.getItem("trqsh.desktop.welcome.v1")) {
              localStorage.setItem("trqsh.desktop.welcome.v1", "1");
              toast.info("Welcome to the desktop app", {
                description:
                  "Your existing sign-in, config and tunnels carried over from ~/.trqsh — nothing to re-enter.",
              });
            }
          } catch {
            /* storage unavailable (browser dev) — welcome is best-effort */
          }
        }
      })
      .catch((e) => {
        if (alive) setEngineError(friendlyError(e));
      })
      .finally(() => alive && setBooted(true));
    return () => {
      alive = false;
    };
  }, [hydrate, bootAttempt]);

  // Single event stream from the Go agent core.
  useEffect(() => {
    const off = agent.onEvent((e: AgentEvent) => {
      switch (e.type) {
        case "status":
          // Transport up/down only moves the connection pill; it does not sign
          // the user out (auth is separate) or drop the tunnel/inspector state.
          if (e.status) setStatus(e.status);
          break;
        case "tunnel":
          if (e.tunnel) {
            const t = e.tunnel;
            setTunnels((prev) => {
              const i = prev.findIndex((x) => x.id === t.id);
              if (i === -1) return [...prev, t];
              const next = prev.slice();
              next[i] = t;
              return next;
            });
          }
          break;
        case "request":
          if (e.request) {
            const r = e.request;
            setCaptures((prev) => [r, ...prev].slice(0, MAX_CAPTURES));
          }
          break;
        case "remote": {
          const r = e.remote;
          if (!r) break;
          if (r.kind === "command" && r.command) {
            void executeRemoteCommand(r.command);
          } else if (r.kind === "presence") {
            publishLines([
              r.connected ? "phone connected" : "phone disconnected",
            ]);
          } else if (r.kind === "ended") {
            setPairing(null);
            toast.info("Pairing ended", {
              description: "The paired-device session has ended.",
            });
          }
          break;
        }
      }
    });
    return off;
  }, [hydrate, executeRemoteCommand, publishLines, toast]);

  // Tray "New tunnel…" opens the start dialog.
  useEffect(() => host.onUI("ui:new-tunnel", () => setNewOpen(true)), []);

  // On launch, check for a newer desktop release and surface a dismissible
  // banner + a one-time toast so users know to update. Silent on any failure.
  useEffect(() => {
    agent
      .checkUpdate()
      .then((u) => {
        if (u.available) {
          setUpdate(u);
          toast.info("Update available", {
            description: `Version ${u.version} is ready to download.`,
          });
        }
      })
      .catch(() => {});
  }, [toast]);

  // Live refresh while signed in. The agent emits per-request events (which feed
  // the inspector) but not tunnel metric snapshots, so we poll the list to keep
  // traffic counters current, and prune inspector captures for any tunnel that
  // has stopped — so stopping a tunnel also stops its traffic in the inspector.
  useEffect(() => {
    if (!authed) return;
    const known = new Set<string>();
    let alive = true;
    const tick = () => {
      agent
        .list()
        .then((next) => {
          if (!alive) return;
          const nextIds = new Set(next.map((t) => t.id));
          setCaptures((caps) =>
            caps.filter(
              (c) => !(known.has(c.tunnel_id) && !nextIds.has(c.tunnel_id)),
            ),
          );
          known.clear();
          nextIds.forEach((id) => known.add(id));
          setTunnels(next);
        })
        .catch(() => {});
      agent
        .status()
        .then((s) => alive && setStatus(s))
        .catch(() => {});
    };
    tick();
    const iv = setInterval(tick, 2000);
    return () => {
      alive = false;
      clearInterval(iv);
    };
  }, [authed]);

  const setTheme = useCallback((t: Theme) => {
    setThemeState(t);
    applyTheme(t);
  }, []);
  useEffect(() => {
    if (theme !== "system") return;
    const query = matchMedia("(prefers-color-scheme: dark)");
    const sync = () => applyTheme("system");
    query.addEventListener("change", sync);
    return () => query.removeEventListener("change", sync);
  }, [theme]);

  const toggleTheme = useCallback(
    () =>
      setTheme(
        document.documentElement.classList.contains("dark") ? "light" : "dark",
      ),
    [theme, setTheme],
  );

  const disconnect = useCallback(async () => {
    await agent.logout().catch(() => {});
    setPairing(null);
    setAuthed(false);
    setStatus(emptyStatus);
    setTunnels([]);
    setCaptures([]);
    setScreen("tunnels");
  }, []);

  const closeWindow = useCallback(() => {
    if (minTray) host.hide();
    else host.quit();
  }, [minTray]);

  const checkUpdate = useCallback(async () => {
    try {
      const u = await agent.checkUpdate();
      if (u.available) {
        setUpdate(u);
        toast.info("Update available", {
          description: `Version ${u.version} is ready to download.`,
        });
      } else {
        toast.success("You're on the latest version");
      }
    } catch {
      toast.error("Update check failed");
    }
  }, [toast]);

  // Global keyboard shortcuts.
  const hotkeys = useMemo<Hotkey[]>(() => {
    const list: Hotkey[] = [
      {
        combo: "mod+k",
        allowInInput: true,
        handler: () => setPaletteOpen((v) => !v),
      },
    ];
    if (authed) {
      list.push(
        { combo: "mod+n", handler: () => setNewOpen(true) },
        { combo: "mod+1", handler: () => setScreen("tunnels") },
        { combo: "mod+2", handler: () => setScreen("inspector") },
        { combo: "mod+3", handler: () => setScreen("domains") },
        { combo: "mod+4", handler: () => setScreen("keys") },
        { combo: "mod+5", handler: () => setScreen("billing") },
        { combo: "mod+6", handler: () => setScreen("account") },
        { combo: "mod+7", handler: () => setScreen("settings") },
        // Literal Ctrl on every platform (VS Code's own binding) — Cmd+`
        // is already macOS's window-cycling shortcut, so mod+` would collide.
        {
          combo: "ctrl+`",
          allowInInput: true,
          handler: () => setTerminalOpen((v) => !v),
        },
      );
    }
    return list;
  }, [authed]);
  useHotkeys(hotkeys);

  // Command palette actions.
  const commands = useMemo<Command[]>(() => {
    const cmds: Command[] = [];
    if (authed) {
      cmds.push(
        {
          id: "new",
          label: "New tunnel",
          group: "Tunnel",
          icon: Plus,
          keywords: "start expose port",
          run: () => setNewOpen(true),
        },
        {
          id: "go-tunnels",
          label: "Go to Tunnels",
          group: "Navigate",
          icon: Globe,
          run: () => setScreen("tunnels"),
        },
        {
          id: "go-inspector",
          label: "Go to Inspector",
          group: "Navigate",
          icon: Activity,
          run: () => setScreen("inspector"),
        },
        {
          id: "go-domains",
          label: "Go to Domains",
          group: "Navigate",
          icon: Network,
          run: () => setScreen("domains"),
        },
        {
          id: "go-keys",
          label: "Go to API keys",
          group: "Navigate",
          icon: KeyRound,
          run: () => setScreen("keys"),
        },
        {
          id: "go-billing",
          label: "Go to Billing",
          group: "Navigate",
          icon: CreditCard,
          run: () => setScreen("billing"),
        },
        {
          id: "go-account",
          label: "Go to Account",
          group: "Navigate",
          icon: User,
          run: () => setScreen("account"),
        },
        {
          id: "go-settings",
          label: "Go to Settings",
          group: "Navigate",
          icon: SettingsIcon,
          run: () => setScreen("settings"),
        },
        {
          id: "toggle-terminal",
          label: "Toggle terminal",
          group: "Navigate",
          icon: SquareTerminal,
          run: () => setTerminalOpen((v) => !v),
        },
      );
      const web = tunnels.find((t) => isWebProto(t.proto));
      if (web) {
        cmds.push({
          id: "open-tunnel",
          label: "Open latest tunnel in browser",
          group: "Tunnel",
          icon: ExternalLink,
          run: () => agent.openURL(web.public_url),
        });
      }
      cmds.push({
        id: "disconnect",
        label: "Disconnect",
        group: "Account",
        icon: LogOut,
        run: disconnect,
      });
    }
    cmds.push(
      {
        id: "theme",
        label: "Toggle light / dark theme",
        group: "App",
        icon: theme === "dark" ? Sun : Moon,
        run: toggleTheme,
      },
      {
        id: "update",
        label: "Check for updates",
        group: "App",
        icon: DownloadCloud,
        run: checkUpdate,
      },
    );
    if (env) {
      cmds.push(
        {
          id: "dashboard",
          label: "Open dashboard",
          group: "App",
          icon: LayoutDashboard,
          run: () => agent.openURL(env.dashboard_url),
        },
        {
          id: "docs",
          label: "Open documentation",
          group: "App",
          icon: BookOpen,
          run: () => agent.openURL(env.docs_url),
        },
      );
    }
    cmds.push({
      id: "quit",
      label: "Quit trqsh",
      group: "App",
      icon: Power,
      run: () => host.quit(),
    });
    return cmds;
  }, [authed, tunnels, env, theme, disconnect, toggleTheme, checkUpdate]);

  const bar = (
    <Titlebar
      os={os}
      theme={theme}
      onToggleTheme={toggleTheme}
      onClose={closeWindow}
    />
  );
  const palette = (
    <CommandPalette
      open={paletteOpen}
      onClose={() => setPaletteOpen(false)}
      commands={commands}
    />
  );
  const updateBanner = update?.available ? (
    <div className="flex items-center gap-3 border-b border-primary/30 bg-primary/10 px-4 py-2 text-sm">
      <DownloadCloud className="size-4 shrink-0 text-primary" />
      <span className="flex-1">
        A new version is available —{" "}
        <span className="font-semibold">v{update.version}</span>
      </span>
      <Button size="sm" onClick={() => agent.openURL(update.url)}>
        <DownloadCloud className="size-3.5" />
        Download
      </Button>
      <button
        onClick={() => setUpdate(null)}
        aria-label="Dismiss"
        className="text-muted transition-colors hover:text-foreground"
      >
        <X className="size-4" />
      </button>
    </div>
  ) : null;

  if (!booted)
    return (
      <div className="flex h-full flex-col">
        {bar}
        <Splash />
      </div>
    );
  if (engineError)
    return (
      <div className="flex h-full flex-col">
        {bar}
        <main className="engine-error">
          <img src="/brand/trqsh.png" alt="trqsh" />
          <h1>Let’s reconnect.</h1>
          <p>
            We couldn’t reach the local tunnel engine. Try again in a moment, or
            restart the desktop app.
          </p>
          <Button
            onClick={() => {
              setBooted(false);
              setBootAttempt((n) => n + 1);
            }}
          >
            Retry connection
          </Button>
          <details>
            <summary>Connection details</summary>
            <p className="selectable">{engineError}</p>
          </details>
        </main>
      </div>
    );

  if (!authed) {
    return (
      <div className="flex h-full flex-col">
        {bar}
        {updateBanner}
        <Login
          onConnected={() => {
            try {
              localStorage.setItem("trqsh.desktop.welcome.v1", "1");
            } catch {
              /* ignore */
            }
            setAuthed(true);
            hydrate();
            agent
              .status()
              .then(setStatus)
              .catch(() => {});
          }}
        />

        {palette}
      </div>
    );
  }

  return (
    <div className="flex h-full flex-col">
      {bar}
      {updateBanner}
      <div className="flex flex-1 overflow-hidden">
        <ActivityRail
          active={screen}
          onSelect={setScreen}
          requestCount={captures.length}
          terminalOpen={terminalOpen}
          terminalLive={terminalSessions > 0}
          onToggleTerminal={() => setTerminalOpen((v) => !v)}
        />
        <main
          className="workspace-main flex min-w-0 flex-1 flex-col overflow-hidden"
          aria-label="Workspace"
        >
          <div
            key={screen}
            className="animate-screen flex flex-1 flex-col overflow-hidden"
          >
            {screen === "tunnels" && (
              <Tunnels
                tunnels={tunnels}
                onNew={() => setNewOpen(true)}
                onChanged={refreshTunnels}
              />
            )}
            {screen === "inspector" && (
              <Inspector
                captures={captures}
                onClear={() => {
                  setCaptures([]);
                  // Also wipe the agent's history so cleared requests don't
                  // reappear on the next reload/poll.
                  agent.clearRequests().catch(() => {});
                }}
              />
            )}
            {screen === "domains" && <Domains />}
            {screen === "keys" && <Keys />}
            {screen === "billing" && <Billing />}
            {screen === "account" && (
              <Account status={status} tunnels={tunnels} />
            )}
            {screen === "settings" && (
              <Settings
                onDisconnect={disconnect}
                status={status}
                theme={theme}
                onThemeChange={setTheme}
                onSettingsSaved={(s: AppSettings) =>
                  setMinTray(s.minimize_to_tray)
                }
                pairing={pairing}
                onPairingChange={setPairing}
              />
            )}
          </div>
          <TerminalPanel
            open={terminalOpen}
            onSessionsChange={setTerminalSessions}
          />
        </main>
      </div>

      <StartTunnelDialog
        open={newOpen}
        onClose={() => setNewOpen(false)}
        onStarted={() => {
          setNewOpen(false);
          refreshTunnels();
        }}
      />
      {palette}
    </div>
  );
}
