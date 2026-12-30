// RevenueCat webhooks for App Store / Play subscriptions. The apps log
// in to RevenueCat with the Supabase user id, so app_user_id is ours.
import { timingSafeEqual } from "node:crypto";
import type { SubStatus, SubscriptionRow } from "./entitlements";
import { PLANS } from "./plans";

/** RevenueCat sends the secret we configured as the Authorization header. */
export function verifyRevenueCat(header: string | null, secret: string): boolean {
  if (!header || !secret) return false;
  const a = Buffer.from(header.replace(/^Bearer\s+/i, ""));
  const b = Buffer.from(secret);
  return a.length === b.length && timingSafeEqual(a, b);
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function subscriptionFromRevenueCat(body: any): SubscriptionRow | null {
  const e = body?.event;
  if (!e || typeof e.type !== "string") return null;
  const userId = e.app_user_id;
  if (typeof userId !== "string" || !UUID.test(userId)) return null; // anonymous RevenueCat ids are not ours
  const plan = PLANS.find((p) => p.store_product && p.store_product === e.product_id);
  if (!plan || typeof e.expiration_at_ms !== "number") return null;
  let status: SubStatus;
  switch (e.type) {
    case "INITIAL_PURCHASE":
    case "RENEWAL":
    case "PRODUCT_CHANGE":
    case "UNCANCELLATION":
    case "SUBSCRIPTION_EXTENDED":
      status = e.period_type === "TRIAL" ? "trialing" : "active";
      break;
    case "CANCELLATION":
      status = "canceled";
      break;
    case "BILLING_ISSUE":
      status = "past_due";
      break;
    case "EXPIRATION":
      status = "expired";
      break;
    default:
      return null;
  }
  return {
    user_id: userId,
    plan: plan.id,
    status,
    source: e.store === "PLAY_STORE" ? "play_store" : "app_store",
    current_period_end: new Date(e.expiration_at_ms).toISOString(),
    external_id: String(e.original_transaction_id ?? e.transaction_id ?? e.id),
  };
}
