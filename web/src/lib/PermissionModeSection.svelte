<script lang="ts">
  import { onMount } from "svelte";
  import { api, type PermissionModeState } from "./api";

  const modes: { id: PermissionModeState["mode"]; label: string; help: string }[] = [
    { id: "ask", label: "Demander", help: "Chaque action attend votre confirmation." },
    { id: "plan", label: "Lecture seule", help: "Toute action est refusée automatiquement." },
    { id: "auto", label: "Auto", help: "Comme le mode auto de Claude : lectures et modifications du projet passent, les actions destructrices ou qui touchent aux secrets sont bloquées, le reste est relu par le modèle local avant de s'exécuter. Pause après 3 refus d'affilée." },
    { id: "bypass", label: "Tout autoriser", help: "Toutes les commandes shell passent sans confirmation pendant 1 heure, puis retour à « Demander »." },
  ];

  let state: PermissionModeState = { mode: "ask" };
  let error = "";

  async function load() {
    try {
      state = await api.permissionMode();
    } catch (e) {
      error = String(e);
    }
  }

  async function choose(id: PermissionModeState["mode"]) {
    if (id === "bypass" && !confirm("Tout autoriser pendant 1 heure ? Les commandes shell s'exécuteront sans vous demander. Le contrôle du PC à distance demandera toujours une confirmation.")) {
      return;
    }
    error = "";
    try {
      state = await api.setPermissionMode(id);
    } catch (e) {
      error = String(e);
    }
  }

  onMount(load);
</script>

<section>
  <h2>Autorisations</h2>
  {#each modes as m}
    <label class="mode" class:danger={m.id === "bypass"}>
      <input type="radio" name="permission-mode" checked={state.mode === m.id} on:change={() => choose(m.id)} />
      <span><strong>{m.label}</strong> — {m.help}</span>
    </label>
  {/each}
  {#if state.mode === "bypass" && state.bypass_until}
    <p class="warn">Tout autoriser actif jusqu'à {new Date(state.bypass_until).toLocaleTimeString()}.</p>
  {/if}
  <p class="note">Quel que soit le mode, le contrôle du PC à distance (Desktop Control) demande toujours votre confirmation, et seul ce PC peut changer ce réglage.</p>
  {#if error}<p class="warn">{error}</p>{/if}
</section>

<style>
  .mode {
    display: flex;
    gap: 0.5rem;
    align-items: flex-start;
    padding: 0.35rem 0;
    font-size: 0.9rem;
  }
  .danger strong {
    color: #b3261e;
  }
  .note {
    font-size: 0.8rem;
    color: var(--text-muted);
  }
  .warn {
    font-size: 0.85rem;
    color: #b3261e;
  }
</style>
