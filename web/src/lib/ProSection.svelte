<script lang="ts">
  // Runyx Pro: the optional cloud subscription. Local Runyx stays free
  // and account-free; nothing is sent to the cloud until the account is
  // turned on here (or by [cloud] enabled = true in config.toml).
  import { onMount } from "svelte";
  import { accountApi, formatPrice, type AccountStatus, type CloudPlan } from "./api";

  let status: AccountStatus | null = null;
  let plans: CloudPlan[] = [];
  let email = "";
  let code = "";
  let codeSent = false;
  let busy = false;
  let error = "";
  let notice = "";

  async function load() {
    try {
      status = await accountApi.status();
      if (status.enabled) plans = (await accountApi.plans()).plans;
    } catch (e) {
      error = String((e as Error).message ?? e);
    }
  }

  async function run(fn: () => Promise<void>) {
    busy = true;
    error = "";
    notice = "";
    try {
      await fn();
    } catch (e) {
      error = String((e as Error).message ?? e);
    } finally {
      busy = false;
    }
  }

  const sendCode = () =>
    run(async () => {
      await accountApi.sendCode(email.trim());
      codeSent = true;
      notice = `Lien envoyé à ${email.trim()}. Ouvre-le : la page affiche un code à coller ici.`;
    });
  const verify = () =>
    run(async () => {
      status = await accountApi.verify(email.trim(), code.trim());
      code = "";
      codeSent = false;
    });
  const enable = (on: boolean) =>
    run(async () => {
      status = await accountApi.setEnabled(on);
      plans = on ? (await accountApi.plans()).plans : [];
    });
  const logout = () => run(async () => void (status = await accountApi.logout()));
  const refresh = () => run(async () => void (status = await accountApi.refresh()));
  const subscribe = (plan: string) =>
    run(async () => {
      const r = await accountApi.checkout(plan);
      if (r.url) {
        window.open(r.url, "_blank", "noopener");
        notice = "La page de paiement s'est ouverte. Reviens ici puis clique « Actualiser ».";
      } else if (r.sandbox) {
        notice = "Abonnement de test activé (mode sandbox, rien n'a été payé).";
        status = await accountApi.status();
      }
    });

  onMount(load);
</script>

<section>
  <h2>Runyx Pro</h2>
  <p class="note">Runyx en local reste gratuit, sans compte. L'abonnement ajoute des services cloud : relais à distance, synchronisation, gros modèles en ligne, sessions Code sur GPU distants et en conteneurs.</p>

  {#if status && !status.enabled && status.available}
    <p class="note">Le compte Runyx est désactivé sur ce PC : aucune requête n'est envoyée au cloud.</p>
    <button on:click={() => enable(true)} disabled={busy}>Activer le compte Runyx</button>
  {:else if status && !status.enabled}
    <p class="note">Le compte Runyx n'est pas disponible dans cette version (section <code>[cloud]</code> de <code>config.toml</code>).</p>
  {:else if status && !status.signed_in}
    <div class="row">
      <input type="email" placeholder="ton@email.fr" bind:value={email} disabled={busy} aria-label="Adresse e-mail" />
      <button on:click={sendCode} disabled={busy || !email.includes("@")}>{codeSent ? "Renvoyer" : "Recevoir un lien"}</button>
    </div>
    {#if codeSent}
      <div class="row">
        <input inputmode="numeric" autocomplete="one-time-code" placeholder="Code de la page (rx-…)" bind:value={code} disabled={busy} aria-label="Code affiché par la page du lien reçu par e-mail" />
        <button on:click={verify} disabled={busy || code.trim().length < 6}>Se connecter</button>
      </div>
    {/if}
  {:else if status}
    <p>
      Connecté : <strong>{status.email}</strong> · offre <strong>{plans.find((p) => p.id === status?.plan)?.name ?? status.plan}</strong>
      {#if status.renews_at}· renouvellement le {new Date(status.renews_at).toLocaleDateString()}{/if}
    </p>
    <div class="row">
      <button class="ghost" on:click={refresh} disabled={busy}>Actualiser</button>
      <button class="ghost" on:click={logout} disabled={busy}>Se déconnecter</button>
    </div>
  {/if}
  {#if status?.enabled && !status.signed_in}
    <button class="ghost" on:click={() => enable(false)} disabled={busy}>Désactiver le compte</button>
  {/if}

  {#if status?.enabled && plans.length}
    <div class="plans">
      {#each plans as p (p.id)}
        <div class="plan" class:current={status.plan === p.id}>
          <div class="head"><strong>{p.name}</strong><span>{formatPrice(p.monthly_cents)}</span></div>
          {#if p.features.length === 0}
            <p class="note">Tout Runyx en local, sans compte.</p>
          {:else}
            <ul>
              {#each p.features as f}<li title={f.description}>{f.label}</li>{/each}
            </ul>
          {/if}
          {#if status.plan === p.id}
            <span class="badge">Ton offre</span>
          {:else if p.id !== "free" && status.signed_in}
            <button on:click={() => subscribe(p.id)} disabled={busy}>S'abonner</button>
          {/if}
        </div>
      {/each}
    </div>
  {/if}

  {#if notice}<p class="ok">{notice}</p>{/if}
  {#if error}<p class="warn">{error}</p>{/if}
</section>

<style>
  .note {
    font-size: 0.85rem;
    color: var(--text-muted);
  }
  .row {
    display: flex;
    gap: 0.5rem;
    margin: 0.4rem 0;
  }
  input {
    flex: 1;
    background: var(--bg-sunken);
    color: var(--text);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    padding: 0.4rem 0.6rem;
    font: inherit;
  }
  button {
    background: var(--accent);
    color: var(--accent-contrast);
    border: none;
    border-radius: var(--radius-md);
    padding: 0.4rem 0.9rem;
    font: inherit;
    cursor: pointer;
  }
  button.ghost {
    background: none;
    color: var(--text);
    border: 1px solid var(--border);
  }
  button:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .plans {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
    gap: 0.6rem;
    margin-top: 0.8rem;
  }
  .plan {
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    padding: 0.75rem;
    background: var(--bg-elevated);
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }
  .plan.current {
    border-color: var(--accent);
  }
  .head {
    display: flex;
    justify-content: space-between;
    gap: 0.5rem;
  }
  .head span {
    color: var(--text-muted);
    font-size: 0.85rem;
  }
  ul {
    margin: 0;
    padding-left: 1.1rem;
    font-size: 0.85rem;
  }
  .badge {
    font-size: 0.8rem;
    color: var(--accent);
  }
  .ok {
    font-size: 0.85rem;
    color: #2e7d32;
  }
  .warn {
    font-size: 0.85rem;
    color: #b3261e;
  }
</style>
