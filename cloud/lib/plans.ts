// The offers of Runyx's optional subscription. Running models locally is
// and stays free, with no account: every feature listed here is a cloud
// service that costs us money to run. Prices are placeholders until the
// owner sets them (and creates the matching Stripe prices / store
// products, referenced by id below).

export type Feature =
  | "relay" // reach your PC from your phone outside the home network, end-to-end encrypted
  | "sync" // encrypted sync of conversations and settings between devices
  | "cloud_models" // chat with models too big for your PC, hosted
  | "cloud_code" // Runyx Code sessions on remote GPUs when the PC is off or too small
  | "cloud_containers"; // Runyx Code sessions in disposable cloud containers (repo cloned, tools installed)

export const FEATURES: Record<Feature, { label: string; description: string }> = {
  relay: { label: "Relais à distance", description: "Joindre ton PC depuis ton téléphone hors de chez toi, chiffré de bout en bout." },
  sync: { label: "Synchronisation", description: "Conversations et réglages synchronisés et chiffrés entre tes appareils." },
  cloud_models: { label: "Gros modèles en ligne", description: "Discuter avec des modèles trop gros pour ton PC." },
  cloud_code: { label: "Sessions Code cloud", description: "Lancer des sessions Runyx Code sur des GPU distants quand ton PC est éteint ou trop faible." },
  cloud_containers: { label: "Conteneurs cloud", description: "Sessions Code dans un conteneur jetable : dépôt cloné, outils installés, comme Claude Code cloud." },
};

export type PlanId = "free" | "pro" | "max";

export interface Plan {
  id: PlanId;
  name: string;
  /** Monthly price in euro cents; 0 for free. Placeholder until set by the owner. */
  monthly_cents: number;
  features: Feature[];
  /** Monthly allowances; 0 = not included. */
  limits: { cloud_model_tokens: number; cloud_code_hours: number; container_hours: number };
  /** Stripe price id, from STRIPE_PRICE_<PLAN> in the deployment. */
  stripe_price_env?: string;
  /** App Store / Play product id (RevenueCat entitlement of the same name). */
  store_product?: string;
}

export const PLANS: Plan[] = [
  {
    id: "free",
    name: "Runyx",
    monthly_cents: 0,
    features: [],
    limits: { cloud_model_tokens: 0, cloud_code_hours: 0, container_hours: 0 },
  },
  {
    id: "pro",
    name: "Runyx Pro",
    monthly_cents: 1200,
    features: ["relay", "sync", "cloud_models", "cloud_code"],
    limits: { cloud_model_tokens: 2_000_000, cloud_code_hours: 20, container_hours: 0 },
    stripe_price_env: "STRIPE_PRICE_PRO",
    store_product: "runyx_pro_monthly",
  },
  {
    id: "max",
    name: "Runyx Max",
    monthly_cents: 3000,
    features: ["relay", "sync", "cloud_models", "cloud_code", "cloud_containers"],
    limits: { cloud_model_tokens: 10_000_000, cloud_code_hours: 80, container_hours: 60 },
    stripe_price_env: "STRIPE_PRICE_MAX",
    store_product: "runyx_max_monthly",
  },
];

export function planById(id: string): Plan | undefined {
  return PLANS.find((p) => p.id === id);
}

/** What a client may see of the plans (no env names). */
export function publicPlans() {
  return PLANS.map(({ stripe_price_env: _s, ...p }) => ({
    ...p,
    features: p.features.map((f) => ({ id: f, ...FEATURES[f] })),
  }));
}
