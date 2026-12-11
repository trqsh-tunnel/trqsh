import type { Metadata } from "next";
import { PricingTable } from "@/components/pricing-table";

export const metadata: Metadata = {
  title: "Pricing",
  description: "Start free. Compare trqsh Free, Pro, Team and pay-as-you-go plans for tunnels, bandwidth and custom domains. Save with yearly billing.",
};

export default function PricingPage() {
  return <div className="shell pricing-page">
    <header className="page-introduction">
      <h1 className="concept-heading">Pick a plan.</h1>
      <p>Start free and move up when you need more tunnels, bandwidth or domains. Yearly plans cost less per month.</p>
    </header>
    <PricingTable />
  </div>;
}
