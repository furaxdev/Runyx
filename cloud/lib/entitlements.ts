// Turns stored subscriptions into what an account may use right now.
import { planById, type Feature, type PlanId } from "./plans";

export type Source = "stripe" | "app_store" | "play_store" | "sandbox";
export type SubStatus = "active" | "trialing" | "past_due" | "canceled" | "expired" | "incomplete";

export interface SubscriptionRow {
  user_id: string;
  plan: PlanId;
  status: SubStatus;
  source: Source;
  current_period_end: string; // ISO
  external_id: string;
}

/** Past-due subscriptions keep working this long while payment is retried. */
export const GRACE_MS = 3 * 24 * 3600 * 1000;

export interface Entitlements {
  plan: PlanId;
  features: Feature[];
  limits: { cloud_model_tokens: number; cloud_code_hours: number; container_hours: number };
  renews_at: string | null;
  source: Source | null;
}

const RANK: Record<PlanId, number> = { free: 0, pro: 1, max: 2 };

function live(s: SubscriptionRow, now: number): boolean {
  const end = Date.parse(s.current_period_end);
  if (Number.isNaN(end)) return false;
  if (s.status === "active" || s.status === "trialing") return end > now;
  if (s.status === "past_due") return end + GRACE_MS > now;
  // Canceled at period end still runs until the period is over.
  if (s.status === "canceled") return end > now;
  return false;
}

/** The best live subscription wins (a user may pay on two stores by mistake). */
export function entitlementsFor(subs: SubscriptionRow[], now = Date.now()): Entitlements {
  const best = subs
    .filter((s) => live(s, now) && planById(s.plan))
    .sort((a, b) => RANK[b.plan] - RANK[a.plan] || Date.parse(b.current_period_end) - Date.parse(a.current_period_end))[0];
  const plan = planById(best?.plan ?? "free")!;
  return {
    plan: plan.id,
    features: [...plan.features],
    limits: { ...plan.limits },
    renews_at: best ? best.current_period_end : null,
    source: best ? best.source : null,
  };
}
