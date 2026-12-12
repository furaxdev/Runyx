// Stripe without the SDK: webhook signature check and the event fields
// Runyx needs. Docs: stripe.com/docs/webhooks/signatures.
import { createHmac, timingSafeEqual } from "node:crypto";
import type { SubStatus, SubscriptionRow } from "./entitlements";
import { planById } from "./plans";

export const SIGNATURE_TOLERANCE_S = 300;

/** Verifies a Stripe-Signature header against the raw body. */
export function verifyStripeSignature(rawBody: string, header: string | null, secret: string, nowS = Math.floor(Date.now() / 1000)): boolean {
  if (!header || !secret) return false;
  let t = "";
  const v1: string[] = [];
  for (const part of header.split(",")) {
    const [k, v] = part.split("=", 2);
    if (k === "t") t = v ?? "";
    else if (k === "v1" && v) v1.push(v);
  }
  const ts = Number(t);
  if (!t || !Number.isFinite(ts) || Math.abs(nowS - ts) > SIGNATURE_TOLERANCE_S || v1.length === 0) return false;
  const expected = createHmac("sha256", secret).update(`${t}.${rawBody}`).digest();
  return v1.some((sig) => {
    const got = Buffer.from(sig, "hex");
    return got.length === expected.length && timingSafeEqual(got, expected);
  });
}

const STATUS: Record<string, SubStatus> = {
  active: "active",
  trialing: "trialing",
  past_due: "past_due",
  unpaid: "past_due",
  canceled: "canceled",
  incomplete: "incomplete",
  incomplete_expired: "expired",
  paused: "expired",
};

/**
 * Maps a customer.subscription.* event to a row, or null when it is not
 * one of ours (no user/plan metadata set by our checkout).
 */
export function subscriptionFromEvent(event: any): SubscriptionRow | null {
  if (!event || typeof event.type !== "string" || !event.type.startsWith("customer.subscription.")) return null;
  const sub = event.data?.object;
  const userId = sub?.metadata?.user_id;
  const plan = sub?.metadata?.plan;
  if (typeof userId !== "string" || !userId || typeof plan !== "string" || !planById(plan) || plan === "free") return null;
  // current_period_end moved to the items in recent API versions.
  const end = sub.current_period_end ?? sub.items?.data?.[0]?.current_period_end;
  if (typeof end !== "number") return null;
  let status = STATUS[sub.status] ?? "expired";
  if (event.type === "customer.subscription.deleted") status = "expired";
  return {
    user_id: userId,
    plan: plan as SubscriptionRow["plan"],
    status,
    source: "stripe",
    current_period_end: new Date(end * 1000).toISOString(),
    external_id: String(sub.id),
  };
}

/** Form body for POST /v1/checkout/sessions. */
export function checkoutForm(opts: { priceId: string; userId: string; email: string; plan: string; successUrl: string; cancelUrl: string }): URLSearchParams {
  const f = new URLSearchParams();
  f.set("mode", "subscription");
  f.set("line_items[0][price]", opts.priceId);
  f.set("line_items[0][quantity]", "1");
  f.set("client_reference_id", opts.userId);
  if (opts.email) f.set("customer_email", opts.email);
  f.set("subscription_data[metadata][user_id]", opts.userId);
  f.set("subscription_data[metadata][plan]", opts.plan);
  f.set("success_url", opts.successUrl);
  f.set("cancel_url", opts.cancelUrl);
  f.set("allow_promotion_codes", "true");
  return f;
}
