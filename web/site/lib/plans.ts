import { CATALOG, type CatalogPlan } from "./catalog.generated";

export type { CatalogPlan };

/** All plans, cheapest → most flexible (order fixed by the generator). */
export const plans = CATALOG;

/** Flat-rate subscription tiers rendered as pricing cards. */
export const cardPlans = CATALOG.filter((p) => p.code !== "payg");

/** The metered plan, shown as a separate "scale beyond" strip. */
export const paygPlan = CATALOG.find((p) => p.code === "payg");

export function planByCode(code: string): CatalogPlan | undefined {
  return CATALOG.find((p) => p.code === code);
}
