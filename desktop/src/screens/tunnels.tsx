import { useEffect, useRef, useState } from "react";
import {
  Activity,
  ArrowDownUp,
  ExternalLink,
  Plus,
  Radio,
  Square,
} from "lucide-react";
import { agent } from "@/lib/agent";
import { bytes, count } from "@/lib/format";
import { friendlyError } from "@/lib/errors";
import type { Tunnel } from "@/lib/types";
import { cn } from "@/lib/utils";
import { useNow } from "@/lib/hooks";
import { tunnelCurl } from "@/lib/curl";
import { Sparkline } from "@/components/sparkline";
import { useToast } from "@/components/ui/toast";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { StatusDot } from "@/components/ui/status-dot";
import { Spinner } from "@/components/ui/spinner";
import { CopyButton } from "@/components/copy-button";
import { Stat } from "@/components/stat";
import { TunnelDrawing } from "@/components/brand";
import { modKey } from "@/lib/hooks";

const dotFor = (s: string): "online" | "connecting" | "error" | "offline" =>
  s === "online"
    ? "online"
    : s === "connecting"
      ? "connecting"
      : s === "error"
        ? "error"
        : "offline";

// Mirrors status-dot.tsx's own tone mapping, reused for the card's left-edge
// accent bar so the two "this channel is live" signals agree with each other.
const accentTone: Record<ReturnType<typeof dotFor>, string> = {
  online: "bg-good",
  connecting: "bg-warning",
  error: "bg-critical",
  offline: "bg-muted",
};

const isWebProto = (p: string) => p === "http" || p === "https";

function fmtUptime(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  const pad = (n: number) => String(n).padStart(2, "0");
  return h > 0 ? `${h}:${pad(m)}:${pad(sec)}` : `${pad(m)}:${pad(sec)}`;
}

function TunnelCard({ t, onChanged }: { t: Tunnel; onChanged: () => void }) {
  const toast = useToast();
  const [stopping, setStopping] = useState(false);
  const [firstSeen] = useState(() => Date.now());
  const [spark, setSpark] = useState<number[]>([]);
  const [rate, setRate] = useState(0);
  const now = useNow(1000);
  const lastReq = useRef(t.metrics.requests);
  const lastSec = useRef(Math.floor(now / 1000));
  const web = isWebProto(t.proto);
  // Uptime from the server-side created_at so it survives a window reload; the
  // client-timed fallback (firstSeen) is only used if the agent sent no stamp.
  const created = Date.parse(t.created_at);
  const createdMs =
    Number.isFinite(created) && created > 0 ? created : firstSeen;

  // Sample request rate once per wall-clock second into a 30-point buffer.
  useEffect(() => {
    const sec = Math.floor(now / 1000);
    if (sec === lastSec.current) return;
    lastSec.current = sec;
    const delta = Math.max(0, t.metrics.requests - lastReq.current);
    lastReq.current = t.metrics.requests;
    setRate(delta);
    setSpark((prev) => [...prev, delta].slice(-30));
  }, [now, t.metrics.requests]);

  const stop = async () => {
    setStopping(true);
    try {
      await agent.stopTunnel(t.id);
      onChanged();
    } catch (e) {
      toast.error("Couldn't stop tunnel", { description: friendlyError(e) });
    } finally {
      setStopping(false);
    }
  };

  const status = dotFor(t.status);

  return (
    <div className="tunnel-card card-hover relative flex flex-col overflow-hidden rounded-lg border border-border bg-surface p-4 pl-5">
      <span
        className={cn("absolute inset-y-0 left-0 w-[3px]", accentTone[status])}
        aria-hidden
      />
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 flex-col gap-2">
          <div className="flex items-center gap-2">
            <StatusDot status={status} />
            <span className="tunnel-name truncate text-sm font-semibold">
              {t.name || `${t.proto.toUpperCase()} tunnel`}
            </span>
            <Badge tone="neutral" className="uppercase">
              {t.proto}
            </Badge>
          </div>
          <div className="flex items-center gap-1.5">
            <a
              href={web ? t.public_url : undefined}
              onClick={(e) => {
                e.preventDefault();
                if (web) agent.openURL(t.public_url);
              }}
              className={cn(
                "selectable truncate font-mono text-sm text-wire",
                web && "hover:underline",
              )}
              title={t.public_url}
            >
              {t.public_url.replace(/^https?:\/\//, "")}
            </a>
            <CopyButton
              value={t.public_url}
              className="size-7"
              onCopied={() => toast.success("Public URL copied")}
            />
            {web && (
              <Button
                variant="ghost"
                size="icon"
                className="size-7"
                onClick={() => agent.openURL(t.public_url)}
                title="Open in browser"
              >
                <ExternalLink />
              </Button>
            )}
          </div>
          <p className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-muted">
            <span>
              → <span className="selectable font-mono">{t.local_addr}</span>
            </span>
            <span>
              {t.status === "online"
                ? `Online · ${fmtUptime(now - createdMs)}`
                : t.status}
            </span>
          </p>
        </div>
        <div className="flex shrink-0 flex-col items-end gap-2">
          <Button
            variant="secondary"
            size="sm"
            onClick={stop}
            disabled={stopping}
          >
            {stopping ? <Spinner /> : <Square className="size-3.5" />}
            Stop
          </Button>
          {web && (
            <CopyButton
              value={tunnelCurl(t)}
              label="cURL"
              variant="ghost"
              onCopied={() => toast.success("cURL command copied")}
            />
          )}
        </div>
      </div>

      {web && (
        // The channel's live meter — promoted from a footnote-sized chart to
        // a first-class readout, with the current rate overlaid on top like a
        // VU meter's numeric readout rather than sitting beside it.
        <div className="relative mt-3">
          <Sparkline data={spark} height={52} />
          <span className="tabular pointer-events-none absolute right-0 top-0 rounded bg-surface/70 px-1 font-mono text-sm font-semibold text-wire">
            {rate}
            <span className="text-[10px] font-normal text-muted">/s</span>
          </span>
        </div>
      )}

      <div className="mt-3 grid grid-cols-4 divide-x divide-border border-t border-border pt-3">
        <Stat
          className="pr-3"
          label="Requests"
          value={<span className="text-wire">{count(t.metrics.requests)}</span>}
        />
        <Stat
          className="px-3"
          label="Conns"
          value={
            <span className="text-wire">{count(t.metrics.connections)}</span>
          }
        />
        <Stat
          className="px-3"
          label="In"
          value={<span className="text-wire">{bytes(t.metrics.bytes_in)}</span>}
        />
        <Stat
          className="pl-3"
          label="Out"
          value={
            <span className="text-wire">{bytes(t.metrics.bytes_out)}</span>
          }
        />
      </div>
    </div>
  );
}

export function Tunnels({
  tunnels,
  onNew,
  onChanged,
}: {
  tunnels: Tunnel[];
  onNew: () => void;
  onChanged: () => void;
}) {
  const totals = tunnels.reduce(
    (acc, t) => ({
      requests: acc.requests + t.metrics.requests,
      bytesIn: acc.bytesIn + t.metrics.bytes_in,
      bytesOut: acc.bytesOut + t.metrics.bytes_out,
    }),
    { requests: 0, bytesIn: 0, bytesOut: 0 },
  );

  return (
    <div className="flex flex-1 flex-col gap-4 overflow-y-auto p-5">
      <div className="tunnel-welcome">
        <div>
          <p className="eyebrow">YOUR LOCAL WORK, CONNECTED</p>
          <h1>Tunnels</h1>
          <p className="text-xs text-secondary">
            A little local. A world of possibilities.
          </p>
        </div>
        <Button onClick={onNew}>
          <Plus />
          New tunnel
        </Button>
      </div>
      <div className="workspace-summary" aria-label="Session overview">
        <div className="summary-item">
          <Radio />
          <div>
            <span>Active tunnels</span>
            <strong>
              {tunnels.filter((t) => t.status === "online").length}
            </strong>
          </div>
        </div>
        <div className="summary-item">
          <Activity />
          <div>
            <span>Requests</span>
            <strong>{count(totals.requests)}</strong>
          </div>
        </div>
        <div className="summary-item">
          <ArrowDownUp />
          <div>
            <span>Data transferred</span>
            <strong>{bytes(totals.bytesIn + totals.bytesOut)}</strong>
          </div>
        </div>
      </div>
      {tunnels.length === 0 ? (
        <section className="first-tunnel">
          <TunnelDrawing />
          <div className="first-tunnel-copy">
            <p className="eyebrow">FROM LOCALHOST, WITH LOVE</p>
            <h2>
              Your next idea.
              <br />
              One link away.
            </h2>
            <p>
              Share a preview, catch a webhook, or reach your local services.
              Start with the port your app is running on.
            </p>
            <Button onClick={onNew}>
              <Plus />
              Start your first tunnel
            </Button>
            <small>
              Or press <kbd>{modKey} N</kbd> · HTTP, TCP, UDP &amp; TLS
            </small>
          </div>
        </section>
      ) : (
        <div
          className="grid gap-4"
          style={{
            gridTemplateColumns:
              "repeat(auto-fit, minmax(min(100%, 350px), 1fr))",
          }}
        >
          {tunnels.map((t) => (
            <TunnelCard key={t.id} t={t} onChanged={onChanged} />
          ))}
        </div>
      )}
    </div>
  );
}
