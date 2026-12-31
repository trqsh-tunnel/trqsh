"use client";

import { useState } from "react";
import { cardPlans, type CatalogPlan } from "@/lib/plans";
import { formatBytes, formatPrice, formatRetention } from "@/lib/format";
import { TRIAL_DAYS, billingUrl, site } from "@/lib/site";
import { Reveal } from "./reveal";

const descriptions: Record<string, string> = {
  pro: "Most popular. More room for what you build every day.",
  team: "For shared workflows and growing teams.",
};
function features(plan: CatalogPlan) {
  const list = [
    `${plan.max_concurrent_tunnels} concurrent tunnels`,
    `${formatBytes(plan.max_bandwidth_bytes_mo)} bandwidth a month`,
    `${plan.max_reserved_subdomains} reserved subdomain${plan.max_reserved_subdomains === 1 ? "" : "s"}`,
  ];
  if (plan.allow_custom_domains)
    list.push(`${plan.max_custom_domains} custom domains`);
  if (plan.allow_udp && plan.allow_tls) list.push("UDP and TLS tunnels");
  else list.push("HTTP, HTTPS and TCP");
  if (plan.code === "team") list.push("Team seats and SSO");
  else
    list.push(
      `${formatRetention(plan.inspector_history)} of inspector history`,
    );
  return list;
}
export function PricingTable() {
  const [cadence, setCadence] = useState<"monthly" | "annual">("monthly");
  return (
    <>
      <div className="billing-switch" role="group" aria-label="Billing period">
        <button
          type="button"
          aria-pressed={cadence === "monthly"}
          onClick={() => setCadence("monthly")}
        >
          Monthly
        </button>
        <button
          type="button"
          aria-pressed={cadence === "annual"}
          onClick={() => setCadence("annual")}
        >
          Yearly
        </button>
      </div>
      <section
        className="pricing-grid"
        aria-label="Available plans"
        aria-live="polite"
      >
        {cardPlans.map((plan, index) => {
          const cents =
            cadence === "annual"
              ? Math.round(plan.price_annual_cents / 12)
              : plan.price_monthly_cents;
          return (
            <Reveal
              as="article"
              key={plan.code}
              className={`sketch-card plan-card plan-${plan.code}`}
              delay={index * 90}
            >
              <h2>{plan.name}</h2>
              <p className="plan-price">
                <strong key={cents}>{formatPrice(cents)}</strong>{" "}
                a month
              </p>
              <p className="plan-description">{descriptions[plan.code]}</p>
              <a
                href={billingUrl(cadence)}
                className={`sketch-button${plan.code === "pro" ? " yellow" : ""}`}
              >
                Try {plan.name} free
              </a>
              <p className="annual-total">
                {TRIAL_DAYS} days free, then{" "}
                {cadence === "annual"
                  ? `${formatPrice(plan.price_annual_cents)} a year`
                  : `${formatPrice(plan.price_monthly_cents)} a month`}
              </p>
              <ul className="plan-features">
                {features(plan).map((feature) => (
                  <li key={feature}>{feature}</li>
                ))}
              </ul>
            </Reveal>
          );
        })}
      </section>
      <Reveal className="sketch-card payg-card">
        <p>
          <strong>Pay-as-you-go.</strong> Metered tunnels, bandwidth and domains
          for variable or automated workloads. Request limits and support rise
          with each plan: email on Pro, priority on Team. The free trial is for
          an account’s first plan.
        </p>
        <a
          href={site.telegramUrl}
          target="_blank"
          rel="noopener noreferrer"
          className="sketch-button"
        >
          Let’s talk<span className="sr-only"> (opens in a new tab)</span>
        </a>
      </Reveal>
    </>
  );
}
