// The cloud API's handlers, as plain (Request, env) -> Response functions
// so they can be tested without Vercel. api/*.ts only wires them up.
import { entitlementsFor } from "./entitlements";
import { planById, publicPlans } from "./plans";
import { subscriptionFromRevenueCat, verifyRevenueCat } from "./revenuecat";
import { checkoutForm, subscriptionFromEvent, verifyStripeSignature } from "./stripe";
import { Supabase, type Env, type Fetch } from "./supabase";

export interface Deps {
  fetch?: Fetch;
  now?: () => number;
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json", "Cache-Control": "no-store" } });

const err = (status: number, message: string) => json({ error: message }, status);

function bearer(req: Request): string {
  const h = req.headers.get("authorization") ?? "";
  return h.toLowerCase().startsWith("bearer ") ? h.slice(7).trim() : "";
}

async function authed(req: Request, db: Supabase) {
  if (!db.configured) return { error: err(503, "accounts are not configured on this deployment") };
  const user = await db.userFromToken(bearer(req));
  if (!user) return { error: err(401, "sign in again") };
  return { user };
}

export function plans(): Response {
  return json({ plans: publicPlans() });
}

export async function entitlements(req: Request, env: Env, deps: Deps = {}): Promise<Response> {
  const db = new Supabase(env, deps.fetch);
  const a = await authed(req, db);
  if (a.error) return a.error;
  const subs = await db.subscriptions(a.user.id, bearer(req));
  return json({ user: { id: a.user.id, email: a.user.email }, ...entitlementsFor(subs, (deps.now ?? Date.now)()) });
}

export async function checkout(req: Request, env: Env, deps: Deps = {}): Promise<Response> {
  if (req.method !== "POST") return err(405, "POST only");
  const db = new Supabase(env, deps.fetch);
  const a = await authed(req, db);
  if (a.error) return a.error;
  let body: { plan?: string };
  try {
    body = (await req.json()) as { plan?: string };
  } catch {
    return err(400, "invalid JSON");
  }
  const plan = planById(body.plan ?? "");
  if (!plan || plan.id === "free") return err(400, "unknown plan");
  const site = env.PUBLIC_SITE_URL || "https://tryrunyx.vercel.app";
  const priceId = plan.stripe_price_env ? env[plan.stripe_price_env] : undefined;

  if (env.STRIPE_SECRET_KEY && priceId) {
    const res = await (deps.fetch ?? fetch)("https://api.stripe.com/v1/checkout/sessions", {
      method: "POST",
      headers: { Authorization: `Bearer ${env.STRIPE_SECRET_KEY}`, "Content-Type": "application/x-www-form-urlencoded" },
      body: checkoutForm({
        priceId,
        userId: a.user.id,
        email: a.user.email,
        plan: plan.id,
        successUrl: `${site}/?pro=merci`,
        cancelUrl: `${site}/?pro=annule`,
      }).toString(),
    });
    if (!res.ok) return err(502, "Stripe refused the checkout");
    const session = (await res.json()) as { url?: string };
    return json({ url: session.url });
  }
  if (env.BILLING_MODE === "sandbox") {
    const end = new Date((deps.now ?? Date.now)() + 30 * 24 * 3600 * 1000).toISOString();
    await db.upsertSubscription({ user_id: a.user.id, plan: plan.id, status: "active", source: "sandbox", current_period_end: end, external_id: `sandbox-${a.user.id}` });
    return json({ sandbox: true, plan: plan.id, renews_at: end });
  }
  return err(503, "payments are not configured yet");
}

export async function stripeWebhook(req: Request, env: Env, deps: Deps = {}): Promise<Response> {
  const raw = await req.text();
  const nowS = Math.floor((deps.now ?? Date.now)() / 1000);
  if (!verifyStripeSignature(raw, req.headers.get("stripe-signature"), env.STRIPE_WEBHOOK_SECRET ?? "", nowS)) return err(400, "bad signature");
  const row = subscriptionFromEvent(JSON.parse(raw));
  if (row) await new Supabase(env, deps.fetch).upsertSubscription(row);
  return json({ received: true });
}

export async function revenueCatWebhook(req: Request, env: Env, deps: Deps = {}): Promise<Response> {
  if (!verifyRevenueCat(req.headers.get("authorization"), env.REVENUECAT_WEBHOOK_SECRET ?? "")) return err(401, "bad secret");
  let body: unknown;
  try {
    body = await req.json();
  } catch {
    return err(400, "invalid JSON");
  }
  const row = subscriptionFromRevenueCat(body);
  if (row) await new Supabase(env, deps.fetch).upsertSubscription(row);
  return json({ received: true });
}

/** Vercel Cron calls this daily with Authorization: Bearer $CRON_SECRET. */
export async function keepalive(req: Request, env: Env, deps: Deps = {}): Promise<Response> {
  if (!env.CRON_SECRET || bearer(req) !== env.CRON_SECRET) return err(401, "cron only");
  const db = new Supabase(env, deps.fetch);
  if (!db.configured) return err(503, "Supabase is not configured");
  await db.keepalive();
  return json({ ok: true, at: new Date((deps.now ?? Date.now)()).toISOString() });
}
