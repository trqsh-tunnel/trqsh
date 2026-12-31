import { Badge } from "@/components/ui/badge";

const LABELS: Record<string, string> = {
  none: "No plan",
  pro: "Pro",
  team: "Team",
  payg: "Pay-as-you-go",
};

export function PlanBadge({ plan }: { plan: string }) {
  const label = LABELS[plan] ?? plan;
  return <Badge variant={plan === "none" ? "muted" : "default"}>{label}</Badge>;
}
