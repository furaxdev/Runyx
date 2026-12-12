// The few Supabase calls the API makes, over plain fetch (no SDK).
import type { SubscriptionRow } from "./entitlements";

export interface Env {
  [name: string]: string | undefined;
  SUPABASE_URL?: string;
  SUPABASE_SERVICE_ROLE_KEY?: string;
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
    return !!this.env.SUPABASE_URL && !!this.env.SUPABASE_SERVICE_ROLE_KEY;
  }

  private headers(extra: Record<string, string> = {}): Record<string, string> {
    const key = this.env.SUPABASE_SERVICE_ROLE_KEY!;
    return { apikey: key, Authorization: `Bearer ${key}`, "Content-Type": "application/json", ...extra };
  }

  /** Resolves a user access token (JWT) to the user, via Supabase Auth itself. */
  async userFromToken(token: string): Promise<{ id: string; email: string } | null> {
    if (!token) return null;
    const res = await this.f(`${this.env.SUPABASE_URL}/auth/v1/user`, {
      headers: { apikey: this.env.SUPABASE_SERVICE_ROLE_KEY!, Authorization: `Bearer ${token}` },
    });
    if (!res.ok) return null;
    const u = (await res.json()) as { id?: string; email?: string };
    return u.id ? { id: u.id, email: u.email ?? "" } : null;
  }

  async subscriptions(userId: string): Promise<SubscriptionRow[]> {
    const res = await this.f(`${this.env.SUPABASE_URL}/rest/v1/subscriptions?user_id=eq.${encodeURIComponent(userId)}&select=*`, {
      headers: this.headers(),
    });
    if (!res.ok) throw new Error(`supabase ${res.status}`);
    return (await res.json()) as SubscriptionRow[];
  }

  async upsertSubscription(row: SubscriptionRow): Promise<void> {
    const res = await this.f(`${this.env.SUPABASE_URL}/rest/v1/subscriptions?on_conflict=source,external_id`, {
      method: "POST",
      headers: this.headers({ Prefer: "resolution=merge-duplicates,return=minimal" }),
      body: JSON.stringify({ ...row, updated_at: new Date().toISOString() }),
    });
    if (!res.ok) throw new Error(`supabase ${res.status}: ${await res.text()}`);
  }

  /** A real write, so Supabase counts the project as active (free projects pause after a week idle). */
  async keepalive(): Promise<void> {
    const res = await this.f(`${this.env.SUPABASE_URL}/rest/v1/keepalive?on_conflict=id`, {
      method: "POST",
      headers: this.headers({ Prefer: "resolution=merge-duplicates,return=minimal" }),
      body: JSON.stringify({ id: 1, pinged_at: new Date().toISOString() }),
    });
    if (!res.ok) throw new Error(`supabase ${res.status}: ${await res.text()}`);
  }
}
