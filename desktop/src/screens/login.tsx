import { useEffect, useRef, useState } from "react";
import {
  ArrowRight,
  ExternalLink,
  Eye,
  EyeOff,
  Globe,
  KeyRound,
  ShieldCheck,
} from "lucide-react";
import { agent, host, type HostInfo } from "@/lib/agent";
import type { DeviceStart } from "@/lib/types";
import { friendlyError } from "@/lib/errors";
import { useToast } from "@/components/ui/toast";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Spinner } from "@/components/ui/spinner";
import { InlineAlert } from "@/components/ui/inline-alert";
import { TunnelDrawing } from "@/components/brand";
import { CopyButton } from "@/components/copy-button";

/** Turn a device-flow error code into a human sentence. */
function humanDeviceError(code: string): string {
  switch (code) {
    case "expired_token":
      return "The sign-in request timed out. Please try again.";
    case "invalid_device_code":
      return "This sign-in link is no longer valid. Please try again.";
    default:
      return code || "Sign-in failed.";
  }
}

/** Auth screen. Primary path is browser sign-in (OAuth via the device flow);
 *  pasting an API key stays available as an advanced fallback. */
export function Login({ onConnected }: { onConnected: () => void }) {
  const toast = useToast();
  const [env, setEnv] = useState<HostInfo | null>(null);

  // Browser (device-flow) sign-in.
  const [device, setDevice] = useState<DeviceStart | null>(null);
  const [starting, setStarting] = useState(false);
  const [browserErr, setBrowserErr] = useState<string | null>(null);
  const pollRef = useRef<number | null>(null);
  const attemptRef = useRef(0);

  // API-key fallback.
  const [showKey, setShowKey] = useState(false);
  const [token, setToken] = useState("");
  const [reveal, setReveal] = useState(false);
  const [busy, setBusy] = useState(false);
  const [keyErr, setKeyErr] = useState<string | null>(null);

  useEffect(() => {
    host
      .env()
      .then(setEnv)
      .catch(() => {});
  }, []);
  const keysURL = env?.keys_url ?? "https://app.trqsh.uz/keys";

  // Stop polling if the component unmounts (e.g. sign-in succeeds elsewhere).
  useEffect(
    () => () => {
      attemptRef.current++;
      if (pollRef.current) window.clearTimeout(pollRef.current);
    },
    [],
  );

  const poll = (d: DeviceStart, attempt: number) => {
    const interval = Math.max(2, d.interval || 2) * 1000;
    const tick = async () => {
      try {
        const r = await agent.oauthPoll(d.device_code);
        if (attempt !== attemptRef.current) return;
        if (r.authed) {
          onConnected();
          return;
        }
        if (r.error) {
          setBrowserErr(humanDeviceError(r.error));
          setDevice(null);
          return;
        }
      } catch {
        /* transient — keep waiting */
      }
      if (attempt === attemptRef.current)
        pollRef.current = window.setTimeout(tick, interval);
    };
    pollRef.current = window.setTimeout(tick, interval);
  };

  const startBrowser = async () => {
    if (starting) return;
    const attempt = ++attemptRef.current;
    setStarting(true);
    setBrowserErr(null);
    try {
      const d = await agent.oauthStart();
      if (attempt !== attemptRef.current) return;
      setDevice(d);
      agent.openURL(d.verification_uri_complete);
      poll(d, attempt);
    } catch (err) {
      const msg = friendlyError(err);
      setBrowserErr(msg);
      toast.error("Couldn't start sign-in", { description: msg });
    } finally {
      setStarting(false);
    }
  };

  const cancelBrowser = () => {
    attemptRef.current++;
    if (pollRef.current) window.clearTimeout(pollRef.current);
    pollRef.current = null;
    setDevice(null);
    setBrowserErr(null);
  };

  const submitKey = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!token.trim() || busy) return;
    setBusy(true);
    setKeyErr(null);
    try {
      await agent.login(token.trim());
      onConnected();
    } catch (err) {
      const msg = friendlyError(err);
      setKeyErr(msg);
      toast.error("Couldn't connect", { description: msg });
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="desktop-login">
      <section className="login-story">
        <div className="eyebrow">LOCAL WORK. OPEN POSSIBILITIES.</div>
        <h1>
          Run it here.
          <br />
          Share it anywhere.
        </h1>
        <p>
          The idea is yours. The link is on us. Your next great thing starts
          right here.
        </p>
        <TunnelDrawing />
      </section>
      <section className="login-card" aria-labelledby="login-heading">
        <span className="login-sticker">make yourself at home</span>
        {device ? (
          <>
            <div className="eyebrow">ONE LAST STEP</div>
            <h1 id="login-heading">See you in your browser.</h1>
            <p className="login-note">
              Approve this device in your browser. Make sure the code matches,
              then we’ll take you to your workspace.
            </p>
            <div className="rounded-xl border border-border bg-page p-4 text-center">
              <p className="eyebrow">YOUR SIGN-IN CODE</p>
              <p className="font-mono text-2xl font-semibold tracking-widest">
                {device.user_code}
              </p>
              <CopyButton value={device.user_code} label="Copy code" />
            </div>
            <p
              className="my-5 flex items-center justify-center gap-2 text-xs text-secondary"
              role="status"
            >
              <Spinner />
              Waiting for your approval…
            </p>
            <Button
              className="w-full"
              onClick={() => agent.openURL(device.verification_uri_complete)}
            >
              <ExternalLink />
              Reopen browser
            </Button>
            <Button
              className="mt-3 w-full"
              variant="ghost"
              onClick={cancelBrowser}
            >
              Cancel sign-in
            </Button>
          </>
        ) : (
          <>
            <div className="eyebrow">YOUR TRQSH WORKSPACE</div>
            <h1 id="login-heading">Let’s make a connection.</h1>
            <p className="login-note">
              Sign in with GitHub or Google in your browser. We’ll bring you
              straight back here.
            </p>
            <Button
              className="h-11 w-full"
              onClick={startBrowser}
              disabled={starting}
            >
              {starting ? <Spinner /> : <Globe />}
              <span className="flex-1">
                {starting ? "Opening your browser…" : "Continue in browser"}
              </span>
              <ArrowRight />
            </Button>
            {browserErr && (
              <InlineAlert className="mt-3">{browserErr}</InlineAlert>
            )}
            <p className="login-benefits">
              <ShieldCheck size={14} />
              Secure sign-in. Your credentials stay private.
            </p>
            <div className="login-secondary">
              <button
                type="button"
                onClick={() => setShowKey((v) => !v)}
                className="flex w-full items-center justify-between gap-2 text-left"
                aria-expanded={showKey}
                aria-controls="key-sign-in"
              >
                <span>Have an API key?</span>
                <span className="font-semibold">
                  {showKey ? "Close" : "Use a key →"}
                </span>
              </button>
              {showKey && (
                <form
                  id="key-sign-in"
                  onSubmit={submitKey}
                  className="mt-4 flex flex-col gap-3"
                >
                  <Label htmlFor="token">API key</Label>
                  <div className="relative">
                    <Input
                      id="token"
                      type={reveal ? "text" : "password"}
                      autoFocus
                      required
                      placeholder="tq_live_…"
                      value={token}
                      onChange={(e) => setToken(e.target.value)}
                      className="pr-10 font-mono"
                      autoComplete="off"
                      spellCheck={false}
                    />
                    <button
                      type="button"
                      onClick={() => setReveal((v) => !v)}
                      aria-label={reveal ? "Hide key" : "Show key"}
                      className="absolute inset-y-0 right-0 flex w-10 items-center justify-center text-secondary"
                    >
                      {reveal ? <EyeOff size={16} /> : <Eye size={16} />}
                    </button>
                  </div>
                  {keyErr && <InlineAlert>{keyErr}</InlineAlert>}
                  <Button
                    type="submit"
                    variant="secondary"
                    disabled={busy || !token.trim()}
                  >
                    {busy ? <Spinner /> : <KeyRound />}
                    {busy ? "Connecting…" : "Connect with key"}
                  </Button>
                  <button
                    type="button"
                    className="text-xs text-wire hover:underline"
                    onClick={() => agent.openURL(keysURL)}
                  >
                    Get a key from the dashboard ↗
                  </button>
                </form>
              )}
            </div>
            <p className="mt-5 text-[10px] leading-relaxed text-muted">
              Your first sign-in creates a free workspace. An existing trqsh
              session connects automatically.
            </p>
          </>
        )}
      </section>
    </div>
  );
}
