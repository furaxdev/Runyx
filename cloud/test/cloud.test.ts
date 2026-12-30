import { describe, expect, test } from "bun:test";
import { createHmac } from "node:crypto";
import { entitlementsFor, GRACE_MS, type SubscriptionRow } from "../lib/entitlements";
import { checkout, entitlements, keepalive, plans, revenueCatWebhook, stripeWebhook } from "../lib/handlers";
import { publicPlans } from "../lib/plans";
import { subscriptionFromRevenueCat } from "../lib/revenuecat";
import { subscriptionFromEvent, verifyStripeSignature } from "../lib/stripe";

const NOW = Date.parse("2027-01-15T12:00:00Z");
const USER = "6f1c2a9e-3b4d-4e5f-8a9b-0c1d2e3f4a5b";
const iso = (ms: number) => new Date(ms).toISOString();
const sub = (over: Partial<SubscriptionRow>): SubscriptionRow => ({
  user_id: USER, plan: "pro", status: "active", source: "stripe", current_period_end: iso(NOW + 86400000), external_id: "x", ...over,
});

describe("entitlements", () => {
  test("no subscription is the free plan", () => {
    const e = entitlementsFor([], NOW);
    expect(e.plan).toBe("free");
    expect(e.features).toEqual([]);
  });
  test("the best live subscription wins; expired ones do not count", () => {
    const e = entitlementsFor([sub({}), sub({ plan: "max", source: "app_store", current_period_end: iso(NOW - 1) })], NOW);
    expect(e.plan).toBe("pro");
    expect(entitlementsFor([sub({}), sub({ plan: "max", source: "app_store" })], NOW).plan).toBe("max");
  });
  test("past due keeps working through the grace period, canceled until period end", () => {
    expect(entitlementsFor([sub({ status: "past_due", current_period_end: iso(NOW - GRACE_MS + 1000) })], NOW).plan).toBe("pro");
    expect(entitlementsFor([sub({ status: "past_due", current_period_end: iso(NOW - GRACE_MS - 1000) })], NOW).plan).toBe("free");
    expect(entitlementsFor([sub({ status: "canceled" })], NOW).plan).toBe("pro");
    expect(entitlementsFor([sub({ status: "expired" })], NOW).plan).toBe("free");
  });
  test("public plans never leak env names", () => {
    expect(JSON.stringify(publicPlans())).not.toContain("STRIPE_");
    expect(publicPlans().find((p) => p.id === "max")!.features.map((f) => f.id)).toContain("cloud_containers");
  });
});

describe("stripe", () => {
  const secret = "whsec_test";
  const sign = (body: string, t: number) => `t=${t},v1=${createHmac("sha256", secret).update(`${t}.${body}`).digest("hex")}`;
  test("signature check: good, tampered, stale", () => {
    const body = '{"a":1}';
    const t = Math.floor(NOW / 1000);
    expect(verifyStripeSignature(body, sign(body, t), secret, t)).toBe(true);
    expect(verifyStripeSignature('{"a":2}', sign(body, t), secret, t)).toBe(false);
    expect(verifyStripeSignature(body, sign(body, t - 1000), secret, t)).toBe(false);
    expect(verifyStripeSignature(body, null, secret, t)).toBe(false);
    expect(verifyStripeSignature(body, sign(body, t), "", t)).toBe(false);
  });
  test("subscription events map to rows; foreign ones are ignored", () => {
    const ev = (type: string, extra: object = {}) => ({
      type,
      data: { object: { id: "sub_1", status: "active", metadata: { user_id: USER, plan: "max" }, items: { data: [{ current_period_end: NOW / 1000 + 3600 }] }, ...extra } },
    });
    expect(subscriptionFromEvent(ev("customer.subscription.updated"))).toMatchObject({ plan: "max", status: "active", source: "stripe", external_id: "sub_1" });
    expect(subscriptionFromEvent(ev("customer.subscription.deleted"))!.status).toBe("expired");
    expect(subscriptionFromEvent(ev("customer.subscription.updated", { metadata: {} }))).toBeNull();
    expect(subscriptionFromEvent(ev("invoice.paid"))).toBeNull();
  });
});

describe("revenuecat", () => {
  const ev = (type: string, extra: object = {}) => ({ event: { type, app_user_id: USER, product_id: "runyx_pro_monthly", expiration_at_ms: NOW + 1000, store: "APP_STORE", original_transaction_id: "t1", ...extra } });
  test("purchase, cancellation, expiration, unknown users", () => {
    expect(subscriptionFromRevenueCat(ev("INITIAL_PURCHASE"))).toMatchObject({ plan: "pro", status: "active", source: "app_store" });
    expect(subscriptionFromRevenueCat(ev("CANCELLATION"))!.status).toBe("canceled");
    expect(subscriptionFromRevenueCat(ev("EXPIRATION", { store: "PLAY_STORE" }))).toMatchObject({ status: "expired", source: "play_store" });
    expect(subscriptionFromRevenueCat(ev("INITIAL_PURCHASE", { app_user_id: "$RCAnonymousID:abc" }))).toBeNull();
    expect(subscriptionFromRevenueCat(ev("INITIAL_PURCHASE", { product_id: "other" }))).toBeNull();
  });
});

// A fake Supabase: /auth/v1/user and /rest/v1/subscriptions|keepalive.
function fakeSupabase(rows: SubscriptionRow[] = []) {
  const writes: { path: string; body: any }[] = [];
  const f = (async (url: string, init?: RequestInit) => {
    const u = new URL(url);
    if (u.pathname === "/auth/v1/user") {
      const auth = new Headers(init?.headers).get("authorization");
      return auth === "Bearer good" ? Response.json({ id: USER, email: "a@b.c" }) : new Response("no", { status: 401 });
    }
    if (u.pathname === "/rest/v1/subscriptions" && (init?.method ?? "GET") === "GET") {
      // Read with the user's own token (RLS), never a privileged key.
      const auth = new Headers(init?.headers).get("authorization");
      return auth === "Bearer good" ? Response.json(rows) : new Response("no", { status: 401 });
    }
    if (u.host === "api.stripe.com") return Response.json({ url: "https://checkout.stripe.com/c/1" });
    if (init?.method === "POST") {
      writes.push({ path: u.pathname, body: JSON.parse(init.body as string) });
      return new Response(null, { status: 201 });
    }
    return new Response("unexpected " + url, { status: 500 });
  }) as unknown as typeof fetch;
  return { f, writes };
}

const env = { SUPABASE_URL: "https://db.example", SUPABASE_ANON_KEY: "anon", RUNYX_DB_SECRET: "dbs" };
const req = (path: string, init: RequestInit = {}) => new Request("https://tryrunyx.vercel.app" + path, init);

describe("handlers", () => {
  test("plans are public", async () => {
    expect(((await plans().json()) as any).plans.length).toBe(3);
  });
  test("entitlements need a valid token", async () => {
    const { f } = fakeSupabase([sub({})]);
    expect((await entitlements(req("/api/entitlements"), env, { fetch: f })).status).toBe(401);
    const res = await entitlements(req("/api/entitlements", { headers: { Authorization: "Bearer good" } }), env, { fetch: f, now: () => NOW });
    expect(await res.json()).toMatchObject({ plan: "pro", user: { email: "a@b.c" } });
  });
  test("checkout: Stripe when configured, sandbox only when asked, else 503", async () => {
    const auth = { method: "POST", headers: { Authorization: "Bearer good" }, body: JSON.stringify({ plan: "pro" }) };
    let s = fakeSupabase();
    expect((await checkout(req("/api/checkout", auth), env, { fetch: s.f })).status).toBe(503);
    s = fakeSupabase();
    const sandbox = await checkout(req("/api/checkout", auth), { ...env, BILLING_MODE: "sandbox" }, { fetch: s.f, now: () => NOW });
    expect(await sandbox.json()).toMatchObject({ sandbox: true, plan: "pro" });
    expect(s.writes[0]).toMatchObject({ path: "/rest/v1/rpc/runyx_upsert_subscription", body: { secret: "dbs", p_source: "sandbox", p_user_id: USER } });
    s = fakeSupabase();
    const paid = await checkout(req("/api/checkout", auth), { ...env, STRIPE_SECRET_KEY: "sk", STRIPE_PRICE_PRO: "price_1" }, { fetch: s.f });
    expect(await paid.json()).toEqual({ url: "https://checkout.stripe.com/c/1" });
    const bad = await checkout(req("/api/checkout", { ...auth, body: JSON.stringify({ plan: "free" }) }), env, { fetch: s.f });
    expect(bad.status).toBe(400);
  });
  test("webhooks refuse bad secrets and store good events", async () => {
    const s = fakeSupabase();
    expect((await stripeWebhook(req("/x", { method: "POST", body: "{}" }), { ...env, STRIPE_WEBHOOK_SECRET: "w" }, { fetch: s.f })).status).toBe(400);
    const body = JSON.stringify({ event: { type: "RENEWAL", app_user_id: USER, product_id: "runyx_max_monthly", expiration_at_ms: NOW, store: "APP_STORE", id: "e1" } });
    expect((await revenueCatWebhook(req("/x", { method: "POST", body, headers: { Authorization: "nope" } }), { ...env, REVENUECAT_WEBHOOK_SECRET: "rc" }, { fetch: s.f })).status).toBe(401);
    expect((await revenueCatWebhook(req("/x", { method: "POST", body, headers: { Authorization: "rc" } }), { ...env, REVENUECAT_WEBHOOK_SECRET: "rc" }, { fetch: s.f })).status).toBe(200);
    expect(s.writes[0]!.body).toMatchObject({ p_plan: "max", p_source: "app_store" });
  });
  test("keepalive: cron secret required, then writes the row", async () => {
    const s = fakeSupabase();
    expect((await keepalive(req("/api/cron/keepalive"), { ...env, CRON_SECRET: "c" }, { fetch: s.f })).status).toBe(401);
    expect((await keepalive(req("/api/cron/keepalive", { headers: { Authorization: "Bearer c" } }), env, { fetch: s.f })).status).toBe(401);
    const ok = await keepalive(req("/api/cron/keepalive", { headers: { Authorization: "Bearer c" } }), { ...env, CRON_SECRET: "c" }, { fetch: s.f });
    expect(ok.status).toBe(200);
    expect(s.writes[0]).toMatchObject({ path: "/rest/v1/rpc/runyx_keepalive", body: { secret: "dbs" } });
  });
});
