import { Check, CreditCard, Send } from "lucide-react";
import { api, safe, type Plan } from "@/lib/api";
import { checkoutAction, portalAction } from "./actions";
import { PageHeader } from "@/components/page-header";
import { CadenceToggle } from "@/components/cadence-toggle";
import { LoadError } from "@/components/load-error";
import { SpotlightGroup } from "@/components/spotlight";
import { Card, CardContent, CardHeader, CardTitle, CardDescription } from "@/components/ui/card";
import { SubmitButton } from "@/components/submit-button";
import { Button, buttonVariants } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { PlanBadge } from "@/components/plan-badge";
import { StatusDot } from "@/components/status-dot";
import { formatBytes, formatPrice } from "@/lib/format";
import { cn, stagger } from "@/lib/utils";

const RANK: Record<string, number> = { pro: 1, team: 2 };
const SUBSCRIBED = ["active", "trialing", "past_due", "paused"];
const NOTICES: Record<string, string> = {
  success: "Thanks! Your subscription is set up. Your new plan shows up here within a minute; refresh if it hasn't.",
  checkout: "We couldn't open the checkout. Nothing was charged. Please try again.",
  portal: "We couldn't open the billing portal. Please try again.",
};
const SITE = process.env.NEXT_PUBLIC_TRQSH_SITE_URL || process.env.TRQSH_SITE_URL || "https://trqsh.uz";

function fmtDate(s?: string | null): string {
  if (!s) return "";
  const d = new Date(s);
  return isNaN(d.getTime())
    ? ""
    : d.toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" });
}

export default async function BillingPage({
  searchParams,
}: {
  searchParams: Promise<{ cadence?: string; status?: string; error?: string }>;
}) {
  const sp = await searchParams;
  const cadence = sp.cadence === "annual" ? "annual" : "monthly";
  const [me, plansRaw, billing] = await Promise.all([
    safe(api.me()),
    safe(api.plans()),
    safe(api.subscription()),
  ]);

  // Defaulting to "none" here would tell a paying customer they have no plan.
  if (me === null || plansRaw === null || billing === null) {
    return (
      <div>
        <PageHeader eyebrow="Account" title="Billing" description="Your plan and how to change it." />
        <LoadError what="your plan" />
      </div>
    );
  }

  const currentPlan = me.plan;
  const expiresAt = me.plan_expires_at ?? null;
  const expDate = fmtDate(expiresAt);
  const expired = !!expiresAt && new Date(expiresAt).getTime() < Date.now();
  const sub = billing.subscription;
  const subscribed = !!sub && SUBSCRIBED.includes(sub.status);
  const periodEnd = fmtDate(sub?.current_period_end);
  const notice = NOTICES[sp.error ?? ""] ?? (sp.status === "success" ? NOTICES.success : undefined);
  const plans = plansRaw
    .filter((p) => p.code !== "payg")
    .sort((a, b) => (RANK[a.code] ?? 9) - (RANK[b.code] ?? 9));

  return (
    <div>
      <PageHeader eyebrow="Account" title="Billing" description="Your plan and how to change it." />

      {notice && (
        <p
          role={sp.error ? "alert" : "status"}
          className="rise mb-5 rounded-xl border border-dashed border-foreground/50 bg-accent/60 p-4 text-sm"
        >
          {notice}
        </p>
      )}

      <Card className="rise mb-8">
        <CardContent className="flex flex-wrap items-center justify-between gap-4 p-5 sm:p-6">
          <div className="flex flex-wrap items-center gap-3">
            <span className="text-sm text-secondary">Current plan</span>
            <PlanBadge plan={currentPlan} />
            {expDate &&
              (expired ? (
                <Badge variant="warning">
                  <StatusDot state="pending" /> Expired {expDate}
                </Badge>
              ) : (
                <Badge variant="good">
                  <StatusDot pulse={false} /> Active until {expDate}
                </Badge>
              ))}
            {subscribed && sub.status === "past_due" && (
              <Badge variant="warning">
                <StatusDot state="pending" /> Payment failed. Update your card
              </Badge>
            )}
            {subscribed && sub.status !== "past_due" && periodEnd && (
              <span className="text-sm text-muted">
                {sub.cancel_at_period_end ? "Ends" : sub.status === "trialing" ? "Trial until" : "Renews"} {periodEnd}
              </span>
            )}
          </div>
          {subscribed ? (
            <form action={portalAction}>
              <SubmitButton variant="outline">
                <CreditCard className="h-4 w-4" aria-hidden="true" />
                Manage billing
              </SubmitButton>
            </form>
          ) : (
            !billing.billing_enabled && (
              <a
                href={`${SITE}/upgrade?plan=${currentPlan === "team" ? "team" : "pro"}&cadence=${cadence}`}
                className={cn(buttonVariants({ variant: "outline" }))}
              >
                <Send className="h-4 w-4" aria-hidden="true" />
                Contact us to change
              </a>
            )
          )}
        </CardContent>
      </Card>

      <div className="rise mb-5 flex flex-wrap items-center justify-between gap-3" style={stagger(1)}>
        <h2 className="text-base font-semibold tracking-[-0.02em]">Plans</h2>
        <CadenceToggle value={cadence} />
      </div>

      <SpotlightGroup className="grid grid-cols-1 gap-4 md:grid-cols-2">
        {plans.map((p, i) => (
          <PlanCard
            key={`${p.code}-${cadence}`}
            plan={p}
            cadence={cadence}
            // A plan that was given until a date can still be bought.
            current={p.code === currentPlan && (subscribed || !expiresAt)}
            trialDays={billing.trial_days}
            mode={subscribed ? "portal" : billing.billing_enabled ? "checkout" : "contact"}
            index={i}
          />
        ))}
      </SpotlightGroup>

      <p className="mt-5 max-w-2xl text-xs leading-relaxed text-muted">
        {subscribed
          ? "Change your plan, update your card, download invoices or cancel from the billing portal."
          : billing.billing_enabled
            ? `You pay on our payment provider's secure page. ${
                billing.trial_days > 0
                  ? "The free trial needs a card, which is charged only when the trial ends. "
                  : ""
              }Cancel any time and keep your plan until the end of the period you paid for.`
            : "We don't take card payments yet. To upgrade, message us on Telegram with your account email and the plan you want — we activate it manually, usually within a few hours."}
      </p>
    </div>
  );
}

function PlanCard({
  plan,
  cadence,
  current,
  trialDays,
  mode,
  index,
}: {
  plan: Plan;
  cadence: string;
  current: boolean;
  /** Free trial a new checkout starts with; 0 = none. */
  trialDays: number;
  /** How this org gets another plan: provider portal, new checkout, or Telegram. */
  mode: "portal" | "checkout" | "contact";
  index: number;
}) {
  // Annual shows the effective per-month price (yearly total ÷ 12), matching the
  // marketing site.
  const monthlyCents =
    cadence === "annual" ? Math.round(plan.price_annual_cents / 12) : plan.price_monthly_cents;
  const features = [
    `${plan.max_bandwidth_bytes_mo ? formatBytes(plan.max_bandwidth_bytes_mo) : "Metered"} bandwidth`,
    `${plan.max_concurrent_tunnels || "Metered"} concurrent ${plan.max_concurrent_tunnels === 1 ? "tunnel" : "tunnels"}`,
    `${plan.max_reserved_subdomains} reserved ${plan.max_reserved_subdomains === 1 ? "subdomain" : "subdomains"}`,
    plan.allow_custom_domains
      ? `${plan.max_custom_domains} custom ${plan.max_custom_domains === 1 ? "domain" : "domains"}`
      : "HTTP/S + TCP",
    plan.allow_udp ? "UDP + TLS tunnels" : null,
  ].filter(Boolean) as string[];
  const trial = mode === "checkout" && !current && trialDays > 0;
  const price =
    cadence === "annual"
      ? `${formatPrice(plan.price_annual_cents)} a year`
      : `${formatPrice(plan.price_monthly_cents)} a month`;

  return (
    <Card
      spotlight
      className={cn("rise flex flex-col", current && "border-foreground ring-1 ring-foreground")}
      style={stagger(index + 2)}
    >
      <CardHeader>
        <div className="flex items-center justify-between">
          <CardTitle>{plan.name}</CardTitle>
          {current && <Badge variant="good">Current</Badge>}
        </div>
        <div className="mt-3">
          <span className="app-price text-4xl font-semibold tracking-[-0.055em] text-foreground">{formatPrice(monthlyCents)}</span>
          {monthlyCents > 0 && <span className="text-sm text-muted"> /mo</span>}
          {cadence === "annual" && plan.price_annual_cents > 0 && (
            <span className="mt-1 block text-xs text-muted">billed {formatPrice(plan.price_annual_cents)}/yr</span>
          )}
        </div>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col">
        <ul className="flex flex-1 flex-col gap-2.5 border-t border-border pt-5 text-sm">
          {features.map((f) => (
            <li key={f} className="flex items-center gap-2.5">
              <Check className="draw-icon h-4 w-4 shrink-0" aria-hidden="true" />
              <span className="text-secondary">{f}</span>
            </li>
          ))}
        </ul>
        <div className="mt-6">
          {current ? (
            <Button variant="outline" className="w-full" disabled>
              Current plan
            </Button>
          ) : mode === "portal" ? (
            <form action={portalAction}>
              <SubmitButton variant="outline" className="w-full">
                Switch to {plan.name}
              </SubmitButton>
            </form>
          ) : mode === "checkout" ? (
            <form action={checkoutAction}>
              <input type="hidden" name="plan" value={plan.code} />
              <input type="hidden" name="cadence" value={cadence} />
              <SubmitButton className="w-full">
                {trial ? `Start ${trialDays}-day free trial` : `Get ${plan.name}`}
              </SubmitButton>
              {trial && (
                <p className="mt-2 text-center text-xs text-muted">Then {price}. Cancel any time.</p>
              )}
            </form>
          ) : (
            <a
              href={`${SITE}/upgrade?plan=${plan.code}&cadence=${cadence}`}
              className={cn(buttonVariants({ variant: "default" }), "w-full")}
            >
              Get {plan.name}
            </a>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
