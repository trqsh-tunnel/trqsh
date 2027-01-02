import { useEffect, useState } from "react";
import { ArrowRight, ArrowUpRight, ChevronDown, Rocket } from "lucide-react";
import { agent, cloud } from "@/lib/agent";
import { errorCode, friendlyError } from "@/lib/errors";
import { UPGRADE_URL } from "@/lib/links";
import type {
  LocalService,
  ReservedSubdomain,
  TunnelProto,
  TunnelSpec,
} from "@/lib/types";
import { useToast } from "./ui/toast";
import { Dialog } from "./ui/dialog";
import { Button } from "./ui/button";
import { Input } from "./ui/input";
import { Label } from "./ui/label";
import { Select } from "./ui/select";
import { Spinner } from "./ui/spinner";
import { InlineAlert } from "./ui/inline-alert";

const BASE = "trqsh.uz";

const PROTOS: {
  value: TunnelProto;
  label: string;
  hint: string;
  placeholder: string;
}[] = [
  { value: "http", label: "HTTP", hint: "Web apps and APIs, on a public HTTPS address.", placeholder: "3000 or localhost:3000" },
  { value: "https", label: "HTTPS", hint: "Your local app already serves HTTPS.", placeholder: "8443 or localhost:8443" },
  { value: "tls", label: "TLS", hint: "Encrypted traffic passes straight through to your app (SNI).", placeholder: "443 or localhost:8443" },
  { value: "tcp", label: "TCP", hint: "SSH, databases and other raw services.", placeholder: "22 or 5432" },
  { value: "udp", label: "UDP", hint: "Game servers, DNS and other datagrams.", placeholder: "51820" },
];

/** Which detected services make sense as a target for a protocol. */
function suits(s: LocalService, proto: TunnelProto): boolean {
  const web = s.kind === "web" || s.kind === "api" || s.kind === "http";
  if (proto === "http") return web && s.scheme !== "https";
  if (proto === "https" || proto === "tls") return s.scheme === "https";
  if (proto === "tcp") return s.kind === "database" || s.kind === "tcp";
  return false;
}

function Field({
  id,
  label,
  wide,
  children,
}: {
  id: string;
  label: string;
  wide?: boolean;
  children: React.ReactNode;
}) {
  return (
    <div className={`flex flex-col gap-1.5 ${wide ? "col-span-full" : ""}`}>
      <Label htmlFor={id}>{label}</Label>
      {children}
    </div>
  );
}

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
  const [services, setServices] = useState<LocalService[]>([]);
  const [reserved, setReserved] = useState<ReservedSubdomain[]>([]);

  // Each time the form opens, look at what is running now. Both lists are only
  // suggestions, so a failure just leaves the fields to be typed.
  useEffect(() => {
    if (!open) return;
    let alive = true;
    agent
      .ports()
      .then((s) => alive && setServices(s || []))
      .catch(() => {});
    cloud.subdomains
      .list()
      .then((s) => alive && setReserved(s || []))
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [open]);

  const isHostRouted = proto === "http" || proto === "https" || proto === "tls";
  const isHTTP = proto === "http" || proto === "https";
  const supportsProxyProto = proto === "tcp" || proto === "tls";
  const protoInfo = PROTOS.find((p) => p.value === proto)!;
  const found = services.filter((s) => suits(s, proto)).slice(0, 6);
  const publicAddress = customDomain.trim()
    ? customDomain.trim()
    : isHostRouted
      ? `${subdomain.trim() || "random-name"}.${BASE}`
      : `${BASE}:${remotePort || "assigned port"}`;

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
      className="max-w-lg"
    >
      <form onSubmit={submit} className="flex flex-col gap-4">
        <div className="flex flex-col gap-1.5">
          <div className="segmented" role="group" aria-label="Protocol">
            {PROTOS.map((p) => (
              <button
                key={p.value}
                type="button"
                aria-pressed={proto === p.value}
                onClick={() => setProto(p.value)}
              >
                {p.label}
              </button>
            ))}
          </div>
          <p className="text-xs text-muted">{protoInfo.hint}</p>
        </div>

        <div className="flex flex-col gap-1.5">
          <Label htmlFor="addr">Local port or address</Label>
          <Input
            id="addr"
            required
            autoFocus
            placeholder={protoInfo.placeholder}
            value={addr}
            onChange={(e) => setAddr(e.target.value)}
            className="font-mono"
          />
          {found.length > 0 && (
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="text-xs text-muted">Running now:</span>
              {found.map((s) => (
                <button
                  key={s.port}
                  type="button"
                  className="port-chip"
                  aria-pressed={addr.trim() === String(s.port)}
                  onClick={() => setAddr(String(s.port))}
                  title={[s.app, s.title, s.process].filter(Boolean).join(" · ")}
                >
                  <strong>{s.port}</strong>
                  <span>{s.app || s.title || s.process || "service"}</span>
                </button>
              ))}
            </div>
          )}
        </div>

        <div className="target-preview">
          <div>
            <span>YOUR COMPUTER</span>
            <strong className="font-mono">{addr || "—"}</strong>
          </div>
          <ArrowRight size={17} />
          <div className="text-right">
            <span>THE INTERNET</span>
            <strong className="font-mono">{publicAddress}</strong>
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
          <div id="tunnel-advanced" className="flex flex-col gap-4">
            <div className="form-section">
              <h3>Address</h3>
              <Field id="name" label="Tunnel name">
                <Input
                  id="name"
                  placeholder="my-api"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </Field>
              {isHostRouted ? (
                <>
                  <Field id="sub" label="Reserved subdomain">
                    <Input
                      id="sub"
                      list="reserved-subdomains"
                      placeholder="my-app"
                      value={subdomain}
                      onChange={(e) => setSubdomain(e.target.value)}
                      className="font-mono"
                    />
                    <datalist id="reserved-subdomains">
                      {reserved.map((r) => (
                        <option key={r.id} value={r.subdomain} />
                      ))}
                    </datalist>
                  </Field>
                  <Field id="domain" label="Custom domain" wide>
                    <Input
                      id="domain"
                      placeholder="preview.example.com"
                      value={customDomain}
                      onChange={(e) => setCustomDomain(e.target.value)}
                      className="font-mono"
                    />
                  </Field>
                </>
              ) : (
                <Field id="rport" label="Public port">
                  <Input
                    id="rport"
                    type="number"
                    min={10000}
                    max={49999}
                    placeholder="assigned for you"
                    value={remotePort}
                    onChange={(e) => setRemotePort(e.target.value)}
                    className="font-mono"
                  />
                </Field>
              )}
            </div>

            <div className="form-section">
              <h3>Access and forwarding</h3>
              <Field id="allow-cidrs" label="Allowed IPs or ranges" wide>
                <Input
                  id="allow-cidrs"
                  placeholder="203.0.113.0/24, 198.51.100.7"
                  value={allowCidrs}
                  onChange={(e) => setAllowCidrs(e.target.value)}
                  className="font-mono"
                />
              </Field>
              {isHTTP && (
                <>
                  <Field id="auth" label="Password (user:pass)">
                    <Input
                      id="auth"
                      type="password"
                      autoComplete="new-password"
                      placeholder="user:secret"
                      value={basicAuth}
                      onChange={(e) => setBasicAuth(e.target.value)}
                      className="font-mono"
                    />
                  </Field>
                  <Field id="hostheader" label="Host header">
                    <Input
                      id="hostheader"
                      placeholder="localhost:3000"
                      value={hostHeader}
                      onChange={(e) => setHostHeader(e.target.value)}
                      className="font-mono"
                    />
                  </Field>
                  <Field id="upstream-proto" label="Local protocol" wide>
                    <Select
                      id="upstream-proto"
                      value={upstreamProto}
                      onChange={(e) => setUpstreamProto(e.target.value)}
                    >
                      <option value="">HTTP/1.1 (default)</option>
                      <option value="h2c">gRPC / HTTP/2 cleartext (h2c)</option>
                      <option value="h2">HTTP/2 over TLS (h2)</option>
                    </Select>
                  </Field>
                </>
              )}
              {supportsProxyProto && (
                <Field
                  id="proxy-proto"
                  label="PROXY protocol (keeps the visitor's IP)"
                  wide
                >
                  <Select
                    id="proxy-proto"
                    value={proxyProtocol}
                    onChange={(e) => setProxyProtocol(e.target.value)}
                  >
                    <option value="">Off</option>
                    <option value="v2">Version 2 (binary)</option>
                    <option value="v1">Version 1 (text)</option>
                  </Select>
                </Field>
              )}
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

        <div className="tunnel-form-actions flex justify-end gap-2">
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
