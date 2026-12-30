import { useEffect, useState } from "react";
import { Check, DownloadCloud, LogOut, QrCode } from "lucide-react";
import {
  agent,
  cloud,
  host,
  type AppSettings,
  type HostInfo,
  type RemoteStart,
  type UpdateInfo,
} from "@/lib/agent";
import { type Theme } from "@/lib/theme";
import { friendlyError } from "@/lib/errors";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import type { AgentRuntimeConfig, EdgeRegion, Status } from "@/lib/types";

import { Select } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Spinner } from "@/components/ui/spinner";
import { Dialog } from "@/components/ui/dialog";
import { useToast } from "@/components/ui/toast";
import { InlineAlert } from "@/components/ui/inline-alert";
import { RemotePairingDialog } from "@/components/remote-pairing-dialog";

function Row({
  title,
  hint,
  children,
}: {
  title: string;
  hint?: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex items-center justify-between gap-4 py-2.5">
      <div className="flex flex-col gap-0.5">
        <span className="text-sm font-medium">{title}</span>
        {hint && <span className="text-xs text-muted">{hint}</span>}
      </div>
      {children}
    </div>
  );
}

export function Settings({
  onDisconnect,
  status,
  theme,
  onThemeChange,
  onSettingsSaved,
  pairing,
  onPairingChange,
}: {
  onDisconnect: () => void;
  status: Status;
  theme: Theme;
  onThemeChange: (theme: Theme) => void;
  onSettingsSaved: (settings: AppSettings) => void;
  pairing: RemoteStart | null;
  onPairingChange: (p: RemoteStart | null) => void;
}) {
  const toast = useToast();
  const [settings, setSettings] = useState<AppSettings | null>(null);
  const [runtimeCfg, setRuntimeCfg] = useState<AgentRuntimeConfig>({
    region: "auto",
    local_tls_insecure: false,
  });
  const [regions, setRegions] = useState<EdgeRegion[]>([
    {
      code: "eu",
      name: "Europe (Stockholm)",
      continent: "EU",
      endpoint: "eu.edge.trqsh.uz:4443",
      default: true,
    },
    {
      code: "us",
      name: "US East (Virginia)",
      continent: "NA",
      endpoint: "us.edge.trqsh.uz:4443",
    },
    {
      code: "ap",
      name: "Asia Pacific (Singapore)",
      continent: "AS",
      endpoint: "ap.edge.trqsh.uz:4443",
    },
  ]);
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [update, setUpdate] = useState<UpdateInfo | null>(null);
  const [checking, setChecking] = useState(false);
  const [pairingOpen, setPairingOpen] = useState(false);
  const [confirmOff, setConfirmOff] = useState(false);
  const [env, setEnv] = useState<HostInfo | null>(null);

  useEffect(() => {
    agent
      .settings()
      .then((s) => setSettings({ ...s, theme }))
      .catch((e) => setLoadError(friendlyError(e)));
    agent
      .config()
      .then(setRuntimeCfg)
      .catch(() => {});
    cloud
      .regions()
      .then((list) => {
        if (Array.isArray(list) && list.length > 0) setRegions(list);
      })
      .catch(() => {});
    host
      .env()
      .then(setEnv)
      .catch(() => {});
  }, []);

  const version = env?.version ?? "0.1.0";
  const docs = env?.docs_url;

  const patch = (p: Partial<AppSettings>) =>
    setSettings((s) => (s ? { ...s, ...p } : s));

  const save = async () => {
    if (!settings) return;
    setSaving(true);
    try {
      await agent.saveSettings({ ...settings, theme });
      await agent.saveConfig(runtimeCfg);
      onThemeChange(theme);
      onSettingsSaved({ ...settings, theme });
      setSaved(true);
      setTimeout(() => setSaved(false), 1500);
      toast.success("Settings saved");
    } catch (e) {
      toast.error("Couldn't save settings", { description: friendlyError(e) });
    } finally {
      setSaving(false);
    }
  };

  const checkUpdate = async () => {
    setChecking(true);
    try {
      const info = await agent.checkUpdate();
      setUpdate(info);
      if (info.available) {
        toast.info("Update available", {
          description: `Version ${info.version} is ready to download.`,
        });
      } else {
        toast.success("You're on the latest version");
      }
    } catch (e) {
      toast.error("Update check failed", { description: friendlyError(e) });
    } finally {
      setChecking(false);
    }
  };

  if (!settings) {
    return (
      <div className="flex flex-1 items-center justify-center p-6">
        {loadError ? (
          <InlineAlert className="max-w-sm text-center">
            {loadError}
          </InlineAlert>
        ) : (
          <Spinner className="size-5 text-muted" />
        )}
      </div>
    );
  }

  return (
    <div className="flex flex-1 flex-col gap-4 overflow-y-auto p-5">
      <div>
        <h1 className="text-base font-semibold">Settings</h1>
        <p className="text-xs text-secondary">
          Your connection, appearance, and desktop preferences.
        </p>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>Connection</CardTitle>
        </CardHeader>
        <CardContent className="divide-y divide-border">
          <Row
            title="Edge region"
            hint="Auto selects the closest regional edge for lowest latency."
          >
            <div className="w-52">
              <Select
                aria-label="Edge region"
                value={runtimeCfg.region}
                onChange={(e) =>
                  setRuntimeCfg((c) => ({ ...c, region: e.target.value }))
                }
              >
                <option value="auto">Auto (Nearest)</option>
                {regions.map((r) => (
                  <option key={r.code} value={r.code}>
                    {r.name}
                  </option>
                ))}
              </Select>
            </div>
          </Row>
          <Row
            title="Edge server"
            hint="Your current connection to the trqsh network."
          >
            <span className="selectable max-w-[50%] break-all text-right font-mono text-xs">
              {status.edge || "Assigned when a tunnel starts"}
            </span>
          </Row>
          <Row title="Transport" hint="QUIC with automatic TCP fallback.">
            <span className="text-xs font-semibold">
              {status.connected ? status.kind.toUpperCase() : "Automatic"}
            </span>
          </Row>
          <Row
            title="Allow self-signed local HTTPS"
            hint="Skip certificate verification for local https:// or h2 dev servers."
          >
            <Switch
              label="Allow self-signed local HTTPS"
              checked={runtimeCfg.local_tls_insecure}
              onChange={(v) =>
                setRuntimeCfg((c) => ({ ...c, local_tls_insecure: v }))
              }
            />
          </Row>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Application</CardTitle>
        </CardHeader>
        <CardContent className="divide-y divide-border">
          <Row title="Theme">
            <div className="w-32">
              <Select
                aria-label="Theme"
                value={theme}
                onChange={(e) => {
                  const t = e.target.value as Theme;
                  patch({ theme: t });
                  onThemeChange(t);
                }}
              >
                <option value="system">System</option>
                <option value="light">Light</option>
                <option value="dark">Dark</option>
              </Select>
            </div>
          </Row>
          <Row
            title="Minimize to tray"
            hint="Keep tunnels running in the background."
          >
            <Switch
              label="Minimize to tray"
              checked={settings.minimize_to_tray}
              onChange={(v) => patch({ minimize_to_tray: v })}
            />
          </Row>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Remote pairing</CardTitle>
        </CardHeader>
        <CardContent>
          <Row
            title="Pair a phone"
            hint={
              pairing
                ? `Paired — code ${pairing.code}. Your phone can view tunnels and run basic commands.`
                : "Scan a QR code with your phone to monitor and control tunnels remotely."
            }
          >
            <Button
              variant="secondary"
              size="sm"
              onClick={() => setPairingOpen(true)}
            >
              <QrCode className="size-3.5" />
              {pairing ? "Show pairing code" : "Pair phone"}
            </Button>
          </Row>
        </CardContent>
      </Card>

      <RemotePairingDialog
        open={pairingOpen}
        onClose={() => setPairingOpen(false)}
        pairing={pairing}
        onPairingChange={onPairingChange}
      />

      <Card>
        <CardHeader className="flex-row items-center justify-between">
          <CardTitle>Updates</CardTitle>
          {docs && (
            <Button
              variant="link"
              size="sm"
              className="h-auto px-0"
              onClick={() => agent.openURL(docs)}
            >
              Open docs
            </Button>
          )}
        </CardHeader>
        <CardContent>
          <Row
            title="Version"
            hint={`trqsh ${version}${env?.os ? ` · ${env.os}/${env.arch}` : ""}`}
          >
            <Button
              variant="secondary"
              size="sm"
              onClick={checkUpdate}
              disabled={checking}
            >
              {checking ? <Spinner /> : <DownloadCloud className="size-3.5" />}
              Check for updates
            </Button>
          </Row>
          {update && (
            <p className="pt-1 text-xs text-muted">
              {update.available ? (
                <button
                  onClick={() => agent.openURL(update.url)}
                  className="text-primary hover:underline"
                >
                  Version {update.version} is available — download →
                </button>
              ) : (
                "You're on the latest version."
              )}
            </p>
          )}
        </CardContent>
      </Card>

      <div className="settings-footer flex items-center justify-between">
        <Button
          variant="ghost"
          className="text-critical hover:bg-critical/10"
          onClick={() => setConfirmOff(true)}
        >
          <LogOut />
          Disconnect
        </Button>
        <Button onClick={save} disabled={saving}>
          {saving ? <Spinner /> : saved ? <Check /> : null}
          {saved ? "Saved" : "Save changes"}
        </Button>
      </div>

      <Dialog
        open={confirmOff}
        onClose={() => setConfirmOff(false)}
        title="Disconnect?"
        description="Active tunnels will stop and you'll return to sign-in."
      >
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={() => setConfirmOff(false)}>
            Cancel
          </Button>
          <Button
            variant="danger"
            onClick={() => {
              setConfirmOff(false);
              onDisconnect();
            }}
          >
            <LogOut />
            Disconnect
          </Button>
        </div>
      </Dialog>
    </div>
  );
}
