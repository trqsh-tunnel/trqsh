import type { Metadata } from "next";
import Link from "next/link";
import { CreditCard, Check, ArrowLeft } from "lucide-react";
import { TRIAL_DAYS, billingUrl, site } from "@/lib/site";
import { planByCode } from "@/lib/plans";
import { formatPrice } from "@/lib/format";

export const metadata: Metadata = {
  title: "Upgrade",
  description:
    "Upgrade your trqsh plan from the billing page in your dashboard.",
  // A step in a flow, not a destination: keep it out of search results.
  robots: { index: false, follow: true },
};

export default async function UpgradePage({
  searchParams,
}: {
  searchParams: Promise<{ plan?: string; cadence?: string }>;
}) {
  const sp = await searchParams;
  const code = sp.plan === "max" || sp.plan === "team" ? "max" : "pro";
  const cadence = sp.cadence === "annual" ? "annual" : "monthly";
  const plan = planByCode(code);
  const name = plan?.name ?? "Pro";

  const monthlyCents =
    cadence === "annual"
      ? Math.round((plan?.price_annual_cents ?? 0) / 12)
      : (plan?.price_monthly_cents ?? 0);

  const steps = [
    <>Sign in to the dashboard. Your billing page opens next.</>,
    <>
      Choose {name} ({cadence === "annual" ? "yearly" : "monthly"}) and add your
      card on Polar&apos;s secure checkout page. A first plan starts with{" "}
      {TRIAL_DAYS} days free.
    </>,
    <>
      Your new plan usually shows up within a minute. Update your card, download
      invoices or cancel from the same billing page.
    </>,
  ];

  return (
    <div className="shell simple-page">
      <div className="mx-auto max-w-xl">
        <Link
          href="/pricing"
          className="mb-8 inline-flex items-center gap-1.5 text-sm text-secondary transition-colors hover:text-foreground"
        >
          <ArrowLeft className="h-4 w-4" aria-hidden="true" />
          Back to pricing
        </Link>

        <header className="mb-8">
          <p className="eyebrow mb-4">Your next step</p>
          <h1 className="page-heading text-foreground">
            Upgrade to {name}
          </h1>
          <p className="mt-3 text-secondary">
            Pay by card from the billing page in your dashboard. It only takes a
            minute.
          </p>
        </header>

        <div className="mb-6 flex items-center justify-between border-y border-border py-5">
          <div>
            <p className="text-sm text-secondary">{name} plan</p>
            <p className="mt-0.5 text-2xl font-semibold tracking-tight text-foreground tabular">
              {formatPrice(monthlyCents)}
              <span className="text-sm font-normal text-muted">/mo</span>
            </p>
            {cadence === "annual" && plan && (
              <p className="text-xs text-muted tabular">
                billed {formatPrice(plan.price_annual_cents)}/yr
              </p>
            )}
          </div>
          <span className="text-xs font-medium text-muted">
            {cadence === "annual" ? "Yearly" : "Monthly"}
          </span>
        </div>

        <a
          href={billingUrl(cadence)}
          className="sketch-button yellow flex w-full items-center justify-center gap-2"
        >
          <CreditCard className="h-4 w-4" aria-hidden="true" />
          Continue to billing
        </a>

        <ol className="mt-8 flex flex-col gap-4">
          {steps.map((s, i) => (
            <li key={i} className="flex items-start gap-3">
              <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-primary/15 text-xs font-semibold text-primary">
                {i + 1}
              </span>
              <span className="text-sm text-secondary">{s}</span>
            </li>
          ))}
        </ol>

        <div className="mt-8 flex items-start gap-2 border-t border-border pt-5 text-sm text-secondary">
          <Check className="mt-0.5 h-4 w-4 shrink-0 text-good" aria-hidden="true" />
          <span>
            Sign in with{" "}
            <span className="font-medium text-foreground">
              the account you use in the app
            </span>
            , so the plan lands in the right place.
          </span>
        </div>

        <p className="mt-5 text-sm text-secondary">
          Polar is our payment provider and merchant of record: it charges your
          card, handles sales tax and sends your receipt. Questions? Message us
          on{" "}
          <a
            href={site.telegramUrl}
            target="_blank"
            rel="noopener noreferrer"
            className="font-medium text-primary hover:underline"
          >
            Telegram
            <span className="sr-only"> (opens in a new tab)</span>
          </a>{" "}
          or email{" "}
          <a
            href={`mailto:${site.supportEmail}`}
            className="font-medium text-primary hover:underline"
          >
            {site.supportEmail}
          </a>
          .
        </p>
      </div>
    </div>
  );
}
