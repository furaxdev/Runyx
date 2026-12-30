<script lang="ts">
  import { onMount } from "svelte";
  import { api } from "./api";

  // Without this boot's admin secret, this tab can chat but can't see or
  // answer approvals, pair devices or change permissions: say so plainly.
  let missing = false;

  onMount(async () => {
    try {
      missing = !(await api.adminCheck()).admin;
    } catch {
      missing = false;
    }
  });
</script>

{#if missing}
  <div class="notice" role="status">
    Cet onglet n'a pas les droits administrateur : les demandes d'autorisation, l'appairage et les réglages de
    sécurité n'y fonctionnent pas. Ouvre Runyx avec <code>runyx</code> ou <code>runyx open</code> (ou le lien
    affiché par <code>runyx serve</code>).
    <button on:click={() => (missing = false)} aria-label="Fermer">×</button>
  </div>
{/if}

<style>
  .notice {
    position: fixed;
    bottom: 1rem;
    left: 50%;
    transform: translateX(-50%);
    width: min(560px, 92vw);
    background: var(--bg-elevated);
    border: 1px solid var(--accent);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow);
    padding: 0.7rem 2.2rem 0.7rem 1rem;
    font-size: 0.82rem;
    color: var(--text);
    z-index: 400;
  }
  code {
    font-family: var(--font-mono);
  }
  button {
    position: absolute;
    top: 0.35rem;
    right: 0.5rem;
    border: none;
    background: none;
    color: var(--text-muted);
    font-size: 1.1rem;
    cursor: pointer;
  }
</style>
