import { useCallback, useEffect, useState } from "react";
import { ArrowUpRight, CreditCard, RefreshCw } from "lucide-react";
import { agent, cloud } from "@/lib/agent";
import { friendlyError } from "@/lib/errors";
import { bytes, count } from "@/lib/format";
import { SUPPORT_URL, UPGRADE_URL } from "@/lib/links";
import type { Me } from "@/lib/types";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { InlineAlert } from "@/components/ui/inline-alert";
import { Meter } from "@/components/ui/meter";
import { Skeleton } from "@/components/ui/skeleton";
import { Stat } from "@/components/stat";

export function Billing() {
  const [me, setMe] = useState<Me | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const load = useCallback(() => {
    setLoading(true);
    setError(null);
    cloud
      .me()
      .then(setMe)
      .catch((e) => setError(friendlyError(e)))
      .finally(() => setLoading(false));
  }, []);
  useEffect(() => load(), [load]);
  const expired =
    !!me?.plan_expires_at &&
    new Date(me.plan_expires_at).getTime() < Date.now();
  const noPlan = me?.plan === "none";
  const traffic = me ? me.usage.bytes_in + me.usage.bytes_out : 0;
  return (
    <div className="flex flex-1 flex-col gap-4 overflow-y-auto p-5">
      <div className="flex items-start justify-between gap-4">
        <div>
          <h1>Plan &amp; usage</h1>
          <p className="text-xs text-secondary">
            Your plan and actual usage, all in one place.
          </p>
        </div>
        <Button
          variant="secondary"
          size="sm"
          onClick={load}
          disabled={loading}
          aria-label="Refresh plan and usage"
        >
          <RefreshCw className={loading ? "animate-spin" : ""} />
          Refresh
        </Button>
      </div>
      {error && (
        <InlineAlert>{error} Your usage could not be refreshed.</InlineAlert>
      )}
      <Card>
        <CardContent className="flex flex-wrap items-center justify-between gap-5">
          <div className="flex items-center gap-4">
            <span className="flex size-12 items-center justify-center rounded-xl border border-border bg-accent">
              <CreditCard size={23} />
            </span>
            <div>
              <p className="eyebrow">YOUR CURRENT PLAN</p>
              {me ? (
                <div className="flex items-center gap-3">
                  <h2 className="text-xl font-semibold capitalize">
                    {noPlan ? "No plan" : me.plan}
                  </h2>
                  <Badge tone={noPlan ? "warning" : "good"}>
                    {!noPlan ? "Active" : expired ? "Ended" : "Not started"}
                  </Badge>
                </div>
              ) : loading ? (
                <Skeleton className="h-6 w-24" />
              ) : (
                <p className="text-sm text-muted">Plan unavailable</p>
              )}
            </div>
          </div>
          <Button onClick={() => agent.openURL(UPGRADE_URL)}>
            <ArrowUpRight />
            {noPlan ? "Choose a plan" : "Compare plans"}
          </Button>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>Usage this month</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-6">
          {me ? (
            <>
              <div className="grid grid-cols-3 gap-4">
                <Stat label="Bandwidth used" value={bytes(traffic)} />
                <Stat label="Requests" value={count(me.usage.requests)} />
                <Stat
                  label="Tunnel allowance"
                  value={noPlan ? "—" : me.limits.max_concurrent_tunnels}
                />
              </div>
              {!noPlan && (
                <Meter
                  label="Monthly bandwidth"
                  value={traffic}
                  max={me.limits.bandwidth_bytes_mo}
                  sublabel={`${bytes(traffic)} / ${bytes(me.limits.bandwidth_bytes_mo)}`}
                />
              )}
              {me.limits.requests_mo > 0 && (
                <Meter
                  label="Monthly requests"
                  value={me.usage.requests}
                  max={me.limits.requests_mo}
                  sublabel={`${count(me.usage.requests)} / ${count(me.limits.requests_mo)}`}
                />
              )}
            </>
          ) : loading ? (
            <>
              <Skeleton className="h-14 w-full" />
              <Skeleton className="h-2 w-full" />
            </>
          ) : (
            <p className="text-sm text-secondary">
              Connect to the control plane and refresh to see your monthly
              usage.
            </p>
          )}
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>Payments &amp; plan changes</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-wrap items-center justify-between gap-4">
          <p className="max-w-md text-xs leading-7 text-secondary">
            Plans have a fixed price, and your first one starts with a free
            trial. Choose a plan, update your card or cancel on the billing page
            in your dashboard. Payments are
            handled by Polar, our payment provider.
          </p>
          <div className="flex flex-wrap gap-2">
            <Button variant="ghost" onClick={() => agent.openURL(SUPPORT_URL)}>
              Ask on Telegram
            </Button>
            <Button
              variant="secondary"
              onClick={() => agent.openURL(UPGRADE_URL)}
            >
              Manage your plan
              <ArrowUpRight />
            </Button>
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
