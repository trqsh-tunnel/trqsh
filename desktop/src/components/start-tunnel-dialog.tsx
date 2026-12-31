import { useState } from "react";
import { ArrowRight, ArrowUpRight, ChevronDown, Rocket } from "lucide-react";
import { agent } from "@/lib/agent";
import { errorCode, friendlyError } from "@/lib/errors";
import { UPGRADE_URL } from "@/lib/links";
import type { TunnelProto, TunnelSpec } from "@/lib/types";
import { useToast } from "./ui/toast";
import { Dialog } from "./ui/dialog";
import { Button } from "./ui/button";
import { Input } from "./ui/input";
import { Label } from "./ui/label";
import { Select } from "./ui/select";
import { Spinner } from "./ui/spinner";
import { InlineAlert } from "./ui/inline-alert";

const PROTOS: { value: TunnelProto; label: string }[] = [
  { value: "http", label: "HTTP" },
  { value: "https", label: "HTTPS (local TLS)" },
  { value: "tls", label: "TLS (SNI passthrough)" },
  { value: "tcp", label: "TCP" },
  { value: "udp", label: "UDP" },
];

/** Start-tunnel form. Fields adapt to the selected protocol. */
export function StartTunnelDialog({
  open,
  onClose,
  onStarted,
}: {
  open: boolean;
  onClose: () => void;
  onStarted: () => void;
}) {
  const toast = useToast();
  const [proto, setProto] = useState<TunnelProto>("http");
  const [addr, setAddr] = useState("3000");
  const [name, setName] = useState("");
  const [subdomain, setSubdomain] = useState("");
  const [customDomain, setCustomDomain] = useState("");
  const [hostHeader, setHostHeader] = useState("");
  const [remotePort, setRemotePort] = useState("");
  const [basicAuth, setBasicAuth] = useState("");
  const [allowCidrs, setAllowCidrs] = useState("");
  const [proxyProtocol, setProxyProtocol] = useState("");
  const [upstreamProto, setUpstreamProto] = useState("");
  const [advanced, setAdvanced] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [needsPlan, setNeedsPlan] = useState(false);

  const isHostRouted = proto === "http" || proto === "https" || proto === "tls";
  const isHTTP = proto === "http" || proto === "https";
  const supportsProxyProto = proto === "tcp" || proto === "tls";

  const reset = () => {
    setProto("http");
    setAddr("3000");
    setName("");
    setSubdomain("");
    setCustomDomain("");
    setHostHeader("");
    setRemotePort("");
    setBasicAuth("");
    setAllowCidrs("");
    setProxyProtocol("");
    setUpstreamProto("");
    setAdvanced(false);
    setError(null);
  };

  const close = () => {
    if (busy) return;
    reset();
    onClose();
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!addr.trim() || busy) return;
    setBusy(true);
    setError(null);
    const spec: TunnelSpec = {
      name: name.trim(),
      proto,
      addr: addr.trim(),
      subdomain: isHostRouted ? subdomain.trim() || undefined : undefined,
      custom_domain: isHostRouted
        ? customDomain.trim() || undefined
        : undefined,
      host_header: isHTTP ? hostHeader.trim() || undefined : undefined,
      basic_auth: isHTTP ? basicAuth.trim() || undefined : undefined,
      upstream_proto: isHTTP ? upstreamProto || undefined : undefined,
      proxy_protocol: supportsProxyProto
        ? proxyProtocol || undefined
        : undefined,
      allow_cidrs: allowCidrs.trim() || undefined,
      remote_port: !isHostRouted && remotePort ? Number(remotePort) : undefined,
    };
    try {
      const t = await agent.startTunnel(spec);
      toast.success("Tunnel started", { description: t.public_url });
      reset();
      onStarted();
    } catch (err) {
      setError(friendlyError(err));
      setNeedsPlan(errorCode(err) === "ERR_PLAN_FORBIDS");
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open={open}
      onClose={close}
      title="New tunnel"
      description="Your app stays on your computer. We give it a public address."
    >
      <form onSubmit={submit} className="flex flex-col gap-3">
        <div className="target-preview">
          <div>
            <span>YOUR COMPUTER</span>
            <strong className="font-mono">{addr || "localhost:3000"}</strong>
          </div>
          <ArrowRight size={17} />
          <div>
            <span>THE INTERNET</span>
            <strong>
              Public{" "}
              {isHTTP
                ? "HTTPS address"
                : proto === "tls"
                  ? "TLS SNI passthrough"
                  : `${proto.toUpperCase()} endpoint`}
            </strong>
          </div>
        </div>
        <div className="grid grid-cols-[1fr_1.2fr] gap-3">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="protocol">Protocol</Label>
            <Select
              id="protocol"
              value={proto}
              onChange={(e) => setProto(e.target.value as TunnelProto)}
            >
              {PROTOS.map((p) => (
                <option key={p.value} value={p.value}>
                  {p.label}
                </option>
              ))}
            </Select>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="addr">Local address</Label>
            <Input
              id="addr"
              required
              autoFocus
              placeholder={
                isHTTP
                  ? proto === "https"
                    ? "8443 or localhost:8443"
                    : "3000 or localhost:3000"
                  : proto === "tls"
                    ? "443 or localhost:8443"
                    : "22 or 5432"
              }
              value={addr}
              onChange={(e) => setAddr(e.target.value)}
              className="font-mono"
            />
          </div>
        </div>

        <button
          type="button"
          onClick={() => setAdvanced((v) => !v)}
          className="advanced-toggle"
          aria-expanded={advanced}
          aria-controls="tunnel-advanced"
        >
          <span>
            Advanced options <span className="text-muted">· optional</span>
          </span>
          <ChevronDown size={15} className={advanced ? "rotate-180" : ""} />
        </button>

        {advanced && (
          <div
            id="tunnel-advanced"
            className="flex flex-col gap-3 rounded-md border border-border bg-page/50 p-3"
          >
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="name">Name (optional)</Label>
              <Input
                id="name"
                placeholder="my-api"
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            </div>
            {isHostRouted ? (
              <>
                <div className="flex flex-col gap-1.5">
                  <Label htmlFor="sub">Reserved subdomain (optional)</Label>
                  <Input
                    id="sub"
                    placeholder="my-app"
                    value={subdomain}
                    onChange={(e) => setSubdomain(e.target.value)}
                    className="font-mono"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <Label htmlFor="domain">Custom domain (optional)</Label>
                  <Input
                    id="domain"
                    placeholder="preview.example.com"
                    value={customDomain}
                    onChange={(e) => setCustomDomain(e.target.value)}
                    className="font-mono"
                  />
                </div>
                {isHTTP && (
                  <>
                    <div className="flex flex-col gap-1.5">
                      <Label htmlFor="hostheader">
                        Host header rewrite (optional)
                      </Label>
                      <Input
                        id="hostheader"
                        placeholder="localhost:3000"
                        value={hostHeader}
                        onChange={(e) => setHostHeader(e.target.value)}
                        className="font-mono"
                      />
                    </div>
                    <div className="flex flex-col gap-1.5">
                      <Label htmlFor="auth">
                        Basic auth (user:pass, optional)
                      </Label>
                      <Input
                        id="auth"
                        type="password"
                        autoComplete="new-password"
                        placeholder="user:secret"
                        value={basicAuth}
                        onChange={(e) => setBasicAuth(e.target.value)}
                        className="font-mono"
                      />
                    </div>
                    <div className="flex flex-col gap-1.5">
                      <Label htmlFor="upstream-proto">
                        Local upstream protocol
                      </Label>
                      <Select
                        id="upstream-proto"
                        value={upstreamProto}
                        onChange={(e) => setUpstreamProto(e.target.value)}
                      >
                        <option value="">HTTP/1.1 (default)</option>
                        <option value="h2c">
                          gRPC / HTTP/2 cleartext (h2c)
                        </option>
                        <option value="h2">HTTP/2 over TLS (h2)</option>
                      </Select>
                    </div>
                  </>
                )}
              </>
            ) : (
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="rport">Remote port (optional)</Label>
                <Input
                  id="rport"
                  type="number"
                  min={10000}
                  max={49999}
                  placeholder="auto-assigned (10000–49999)"
                  value={remotePort}
                  onChange={(e) => setRemotePort(e.target.value)}
                  className="font-mono"
                />
              </div>
            )}
            {supportsProxyProto && (
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="proxy-proto">
                  PROXY protocol (preserve real visitor IP)
                </Label>
                <Select
                  id="proxy-proto"
                  value={proxyProtocol}
                  onChange={(e) => setProxyProtocol(e.target.value)}
                >
                  <option value="">Off (raw bytes)</option>
                  <option value="v2">PROXY protocol v2 (binary)</option>
                  <option value="v1">PROXY protocol v1 (text)</option>
                </Select>
              </div>
            )}
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="allow-cidrs">
                IP allowlist (CIDRs or IPs, optional)
              </Label>
              <Input
                id="allow-cidrs"
                placeholder="203.0.113.0/24, 198.51.100.7"
                value={allowCidrs}
                onChange={(e) => setAllowCidrs(e.target.value)}
                className="font-mono"
              />
            </div>
          </div>
        )}

        {error && (
          <InlineAlert>
            {error}
            {needsPlan && (
              <Button
                type="button"
                variant="secondary"
                size="sm"
                className="mt-2 flex"
                onClick={() => agent.openURL(UPGRADE_URL)}
              >
                Choose a plan
                <ArrowUpRight />
              </Button>
            )}
          </InlineAlert>
        )}

        <div className="tunnel-form-actions mt-1 flex justify-end gap-2">
          <Button
            type="button"
            variant="secondary"
            onClick={close}
            disabled={busy}
          >
            Cancel
          </Button>
          <Button type="submit" disabled={busy || !addr.trim()}>
            {busy ? <Spinner /> : <Rocket />}
            {busy ? "Starting…" : "Start tunnel"}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
