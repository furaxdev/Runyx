// The few Supabase calls the API makes, over plain fetch (no SDK).
import type { SubscriptionRow } from "./entitlements";

export interface Env {
  [name: string]: string | undefined;
  SUPABASE_URL?: string;
  /** The project's public (anon / publishable) key. */
  SUPABASE_ANON_KEY?: string;
  /** Shared with the database's write functions; never the service role key. */
  RUNYX_DB_SECRET?: string;
  STRIPE_SECRET_KEY?: string;
  STRIPE_WEBHOOK_SECRET?: string;
  STRIPE_PRICE_PRO?: string;
  STRIPE_PRICE_MAX?: string;
  REVENUECAT_WEBHOOK_SECRET?: string;
  CRON_SECRET?: string;
  /** "sandbox" lets /api/checkout grant a 30-day subscription without paying. Never set it in production. */
  BILLING_MODE?: string;
  PUBLIC_SITE_URL?: string;
}

export type Fetch = typeof fetch;

export class Supabase {
  constructor(private env: Env, private f: Fetch = fetch) {}

  get configured(): boolean {
    return !!this.env.SUPABASE_URL && !!this.env.SUPABASE_ANON_KEY && !!this.env.RUNYX_DB_SECRET;
  }

  /** Resolves a user access token (JWT) to the user, via Supabase Auth itself. */
  async userFromToken(token: string): Promise<{ id: string; email: string } | null> {
    if (!token) return null;
    const res = await this.f(`${this.env.SUPABASE_URL}/auth/v1/user`, {
      headers: { apikey: this.env.SUPABASE_ANON_KEY!, Authorization: `Bearer ${token}` },
    });
    if (!res.ok) return null;
    const u = (await res.json()) as { id?: string; email?: string };
    return u.id ? { id: u.id, email: u.email ?? "" } : null;
  }

  /** The user's own rows, read with the user's token: row-level security filters them. */
  async subscriptions(userId: string, token: string): Promise<SubscriptionRow[]> {
    const res = await this.f(`${this.env.SUPABASE_URL}/rest/v1/subscriptions?user_id=eq.${encodeURIComponent(userId)}&select=*`, {
      headers: { apikey: this.env.SUPABASE_ANON_KEY!, Authorization: `Bearer ${token}` },
    });
    if (!res.ok) throw new Error(`supabase ${res.status}`);
    return (await res.json()) as SubscriptionRow[];
  }

  // Writes go through two SECURITY DEFINER functions gated by
  // RUNYX_DB_SECRET (see migrations/0002): this API never holds the
  // project's service role key.
  private async rpc(name: string, args: Record<string, unknown>): Promise<void> {
    const res = await this.f(`${this.env.SUPABASE_URL}/rest/v1/rpc/${name}`, {
      method: "POST",
      headers: { apikey: this.env.SUPABASE_ANON_KEY!, "Content-Type": "application/json" },
      body: JSON.stringify({ secret: this.env.RUNYX_DB_SECRET, ...args }),
    });
    if (!res.ok) throw new Error(`supabase ${res.status}: ${await res.text()}`);
  }

  upsertSubscription(row: SubscriptionRow): Promise<void> {
    return this.rpc("runyx_upsert_subscription", {
      p_user_id: row.user_id,
      p_plan: row.plan,
      p_status: row.status,
      p_source: row.source,
      p_period_end: row.current_period_end,
      p_external_id: row.external_id,
    });
  }

  /** A real write, so Supabase counts the project as active (free projects pause after a week idle). */
  keepalive(): Promise<void> {
    return this.rpc("runyx_keepalive", {});
  }
}
