import type { Metadata } from "next";
import { PricingTable } from "@/components/pricing-table";
import { TRIAL_DAYS } from "@/lib/site";

export const metadata: Metadata = {
  title: "Pricing",
  description: "Try trqsh free for 7 days. Compare Pro, Team and pay-as-you-go plans for tunnels, bandwidth and custom domains, billed monthly or yearly.",
};

export default function PricingPage() {
  return <div className="shell pricing-page">
    <header className="page-introduction">
      <h1 className="concept-heading">Pick a plan.</h1>
      <p>Every plan starts with {TRIAL_DAYS} days free. You add a card to begin, and pay nothing if you cancel before the trial ends.</p>
    </header>
    <PricingTable />
  </div>;
}
