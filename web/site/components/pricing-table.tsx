"use client";

import { useState } from "react";
import Link from "next/link";
import { cardPlans, type CatalogPlan } from "@/lib/plans";
import { formatBytes, formatPrice, formatRetention } from "@/lib/format";
import { signupUrl, site } from "@/lib/site";
import { Reveal } from "./reveal";

const descriptions: Record<string, string> = {
  free: "For your first tunnel and side projects.",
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
          const free = plan.code === "free";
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
                {free ? "forever" : "a month"}
              </p>
              <p className="plan-description">{descriptions[plan.code]}</p>
              {free ? (
                <a href={signupUrl} className="sketch-button">
                  Start free
                </a>
              ) : (
                <Link
                  href={`/upgrade?plan=${plan.code}&cadence=${cadence}`}
                  className={`sketch-button${plan.code === "pro" ? " yellow" : ""}`}
                >
                  Get {plan.name}
                </Link>
              )}
              {cadence === "annual" && !free && (
                <p className="annual-total">
                  {formatPrice(plan.price_annual_cents)} billed yearly
                </p>
              )}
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
          with each plan: community on Free, email on Pro, priority on Team.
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
