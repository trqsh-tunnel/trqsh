import { useCallback, useEffect, useState } from "react";
import { ArrowUpRight, CreditCard, RefreshCw } from "lucide-react";
import { agent, cloud } from "@/lib/agent";
import { friendlyError } from "@/lib/errors";
import { bytes, count } from "@/lib/format";
import { UPGRADE_URL } from "@/lib/links";
import { planState } from "@/lib/plan";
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
  const plan = planState(me);
  const noPlan = plan.code === "none";
  const traffic = me ? me.usage.bytes_in + me.usage.bytes_out : 0;
  return (
    <div className="flex flex-1 flex-col gap-4 overflow-y-auto p-5">
      <div className="screen-column">
        <div className="flex items-start justify-between gap-4">
          <div>
            <h1>Plan &amp; usage</h1>
            <p className="text-xs text-secondary">
              Your plan and what you have used this calendar month (UTC).
            </p>
          </div>
          <Button
            variant="ghost"
            size="sm"
            onClick={load}
            disabled={loading}
            aria-label="Refresh plan and usage"
            title="Refresh"
          >
            <RefreshCw className={loading ? "animate-spin" : ""} />
          </Button>
        </div>
        {error && (
          <InlineAlert>{error} Your usage could not be refreshed.</InlineAlert>
        )}
        <Card>
          <CardContent className="flex flex-wrap items-center justify-between gap-5">
            <div className="flex min-w-0 items-center gap-4">
              <span className="flex size-12 shrink-0 items-center justify-center rounded-xl border border-border bg-accent">
                <CreditCard size={23} />
              </span>
              <div className="min-w-0">
                {loading && !me ? (
                  <Skeleton className="h-10 w-40" />
                ) : (
                  <>
                    <div className="flex items-center gap-3">
                      <h2 className="text-xl font-semibold">{plan.label}</h2>
                      <Badge tone={plan.tone}>{plan.badge}</Badge>
                    </div>
                    <p className="text-xs text-secondary">{plan.note}</p>
                  </>
                )}
              </div>
            </div>
            <Button onClick={() => agent.openURL(UPGRADE_URL)}>
              {noPlan ? "Choose a plan" : "Manage plan"}
              <ArrowUpRight />
            </Button>
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>Usage</CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col gap-6">
            {me ? (
              <>
                <div className="grid grid-cols-3 gap-4">
                  <Stat label="Data used" value={bytes(traffic)} />
                  <Stat label="Requests" value={count(me.usage.requests)} />
                  <Stat
                    label="Tunnels at once"
                    value={noPlan ? "—" : me.limits.max_concurrent_tunnels}
                  />
                </div>
                {!noPlan && (
                  <Meter
                    label="Monthly bandwidth"
                    value={traffic}
                    max={me.limits.bandwidth_bytes_mo}
                    sublabel={`${bytes(traffic)} of ${bytes(me.limits.bandwidth_bytes_mo)}`}
                  />
                )}
                {me.limits.requests_mo > 0 && (
                  <Meter
                    label="Monthly requests"
                    value={me.usage.requests}
                    max={me.limits.requests_mo}
                    sublabel={`${count(me.usage.requests)} of ${count(me.limits.requests_mo)}`}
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
                Refresh once you are online to see your usage.
              </p>
            )}
          </CardContent>
        </Card>
        <p className="text-xs leading-6 text-muted">
          Change your card, switch plans or cancel on the billing page in your
          dashboard. Polar handles payments. Questions:{" "}
          <span className="selectable">hello@trqsh.uz</span>
        </p>
      </div>
    </div>
  );
}
