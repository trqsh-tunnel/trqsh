import { useCallback, useEffect, useState } from "react";
import { ArrowRight, ArrowUpRight, LogOut, RefreshCw } from "lucide-react";
import { agent, cloud, host, type HostInfo } from "@/lib/agent";
import { UPGRADE_URL } from "@/lib/links";
import { planState } from "@/lib/plan";
import type { Me, Status } from "@/lib/types";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { InlineAlert } from "@/components/ui/inline-alert";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { Avatar } from "@/components/avatar";
import { CopyButton } from "@/components/copy-button";

function Detail({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex min-h-11 items-center justify-between gap-4 py-2">
      <dt className="text-xs text-muted">{label}</dt>
      <dd className="flex min-w-0 items-center gap-1 text-right text-xs font-medium">
        {children}
      </dd>
    </div>
  );
}

export function Account({
  status,
  onShowUsage,
  onSignOut,
}: {
  status: Status;
  onShowUsage: () => void;
  onSignOut: () => void;
}) {
  const toast = useToast();
  const [env, setEnv] = useState<HostInfo | null>(null);
  const [me, setMe] = useState<Me | null>(null);
  const [loading, setLoading] = useState(true);
  const [confirmOut, setConfirmOut] = useState(false);

  useEffect(() => {
    host
      .env()
      .then(setEnv)
      .catch(() => {});
  }, []);

  const load = useCallback(() => {
    setLoading(true);
    cloud
      .me()
      .then(setMe)
      .catch(() => {})
      .finally(() => setLoading(false));
  }, []);
  useEffect(() => load(), [load]);

  const dashboard = env?.dashboard_url ?? "https://app.trqsh.uz";
  const plan = planState(me);
  const user = me?.user;
  const displayName = user?.name || user?.email || "Your account";
  const accountID = me?.org.id || status.account_id;
  // Only the very first fetch skeletons — a manual refresh keeps showing the
  // last-known data rather than blanking it out again.
  const firstLoad = loading && !me;

  return (
    <div className="flex flex-1 flex-col gap-4 overflow-y-auto p-5">
      <div className="screen-column">
        <div className="flex items-start justify-between gap-4">
          <div>
            <h1>Account</h1>
            <p className="text-xs text-secondary">
              Who you are signed in as on this computer.
            </p>
          </div>
          <Button
            variant="ghost"
            size="sm"
            onClick={load}
            disabled={loading}
            aria-label="Refresh account"
            title="Refresh"
          >
            <RefreshCw className={loading ? "animate-spin" : ""} />
          </Button>
        </div>

        {!me && !loading && (
          <InlineAlert tone="warning">
            Couldn&apos;t load your account. Check your connection and refresh.
          </InlineAlert>
        )}

        <Card>
          <CardContent className="flex items-center gap-4">
            {firstLoad ? (
              <>
                <Skeleton className="size-12 shrink-0 rounded-full" />
                <div className="flex min-w-0 flex-1 flex-col gap-2">
                  <Skeleton className="h-4 w-32" />
                  <Skeleton className="h-3 w-44" />
                </div>
              </>
            ) : (
              <>
                <Avatar
                  src={user?.avatar_url}
                  name={displayName}
                  className="size-12 rounded-full bg-accent text-lg font-semibold ring-1 ring-border"
                />
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-semibold">{displayName}</p>
                  {user?.email && (
                    <p className="selectable truncate text-xs text-muted">
                      {user.email}
                    </p>
                  )}
                </div>
                {user?.oauth_provider && (
                  <Badge tone="neutral">
                    {user.oauth_provider === "github" ? "GitHub" : "Google"}
                  </Badge>
                )}
              </>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex-row items-center justify-between">
            <CardTitle>Plan</CardTitle>
            {!firstLoad && <Badge tone={plan.tone}>{plan.badge}</Badge>}
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            {firstLoad ? (
              <Skeleton className="h-10" />
            ) : (
              <div>
                <p className="text-base font-semibold">{plan.label}</p>
                <p className="text-xs text-secondary">{plan.note}</p>
              </div>
            )}
            <div className="flex flex-wrap gap-2">
              <Button onClick={() => agent.openURL(UPGRADE_URL)}>
                {plan.code === "none" ? "Choose a plan" : "Manage plan"}
                <ArrowUpRight />
              </Button>
              <Button variant="secondary" onClick={onShowUsage}>
                See usage
                <ArrowRight />
              </Button>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Details</CardTitle>
          </CardHeader>
          <CardContent>
            <dl className="divide-y divide-border">
              <Detail label="Account ID">
                <span className="selectable truncate font-mono">
                  {accountID || "—"}
                </span>
                {accountID && (
                  <CopyButton
                    value={accountID}
                    className="size-7"
                    onCopied={() => toast.success("Account ID copied")}
                  />
                )}
              </Detail>
              <Detail label="Connection">
                {status.connected
                  ? `Connected over ${status.kind.toUpperCase()}`
                  : "Connects when you start a tunnel"}
              </Detail>
            </dl>
          </CardContent>
        </Card>

        <div className="flex flex-wrap items-center justify-between gap-2">
          <Button variant="ghost" onClick={() => agent.openURL(dashboard)}>
            Open dashboard
            <ArrowUpRight />
          </Button>
          <Button
            variant="ghost"
            className="text-critical hover:bg-critical/10"
            onClick={() => setConfirmOut(true)}
          >
            <LogOut />
            Sign out
          </Button>
        </div>
      </div>

      <Dialog
        open={confirmOut}
        onClose={() => setConfirmOut(false)}
        title="Sign out?"
        description="Active tunnels will stop and you'll return to sign-in."
      >
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={() => setConfirmOut(false)}>
            Cancel
          </Button>
          <Button
            variant="danger"
            onClick={() => {
              setConfirmOut(false);
              onSignOut();
            }}
          >
            <LogOut />
            Sign out
          </Button>
        </div>
      </Dialog>
    </div>
  );
}
