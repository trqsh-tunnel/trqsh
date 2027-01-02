import type { Me } from "./types";

export interface PlanState {
  /** Plan code in force; "" until something has answered. */
  code: string;
  label: string;
  /** Short badge text: Active, Trial, Ended, No plan. */
  badge: string;
  tone: "good" | "warning" | "neutral";
  /** One sentence on what happens next. */
  note: string;
}

const DAY = 24 * 60 * 60 * 1000;

function fmtDate(d: Date): string {
  return d.toLocaleDateString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
  });
}

function daysLeft(end: Date, now: number): string {
  const days = Math.ceil((end.getTime() - now) / DAY);
  return days <= 1 ? "less than a day left" : `${days} days left`;
}

/** What the account and plan screens say about a subscription. Without an
 *  answer it stays empty: being offline must not read as "no plan". */
export function planState(me: Me | null, now = Date.now()): PlanState {
  const code = (me?.plan || "").toLowerCase();
  const end = me?.plan_expires_at ? new Date(me.plan_expires_at) : null;
  const ended = !!end && end.getTime() < now;

  if (!me) {
    return { code: "", label: "Unavailable", badge: "Unknown", tone: "neutral", note: "Check your connection and refresh." };
  }
  if (code === "none" || !code) {
    return {
      code: "none",
      label: "No plan",
      badge: ended ? "Ended" : "Not started",
      tone: "warning",
      note: ended && end ? `Your plan or trial ended on ${fmtDate(end)}.` : "Choose a plan to open tunnels.",
    };
  }
  const label = code.charAt(0).toUpperCase() + code.slice(1);
  if (me.trialing) {
    return {
      code,
      label: `${label} trial`,
      badge: "Trial",
      tone: "warning",
      note: end
        ? `Free until ${fmtDate(end)}, ${daysLeft(end, now)}. Billing starts then unless you cancel.`
        : "Billing starts when the trial ends unless you cancel.",
    };
  }
  return {
    code,
    label,
    badge: "Active",
    tone: "good",
    note: end ? `Active until ${fmtDate(end)}.` : "Your subscription is active.",
  };
}
