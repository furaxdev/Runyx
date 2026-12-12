<script lang="ts">
  import { onMount, onDestroy } from "svelte";
  import { api, type DesktopStatus } from "./api";

  // Persistent, unmissable while a paired device controls this PC, with
  // a one-click kill switch -- only the PC itself can see or stop it.
  let status: DesktopStatus = { active: false };
  let timer: ReturnType<typeof setInterval>;

  async function poll() {
    try {
      status = await api.desktopStatus();
    } catch {
      // Keep the last known state rather than flickering the warning away.
    }
  }

  async function stop() {
    await api.stopDesktopControl().catch(() => {});
    await poll();
  }

  onMount(() => {
    poll();
    timer = setInterval(poll, 2000);
  });
  onDestroy(() => clearInterval(timer));
</script>

{#if status.active}
  <div class="indicator" role="alert">
    <span class="dot" aria-hidden="true"></span>
    <span class="text">« {status.device_name} » contrôle ce PC (écran, souris, clavier)</span>
    <button on:click={stop}>Arrêter</button>
  </div>
{/if}

<style>
  .indicator {
    position: fixed;
    bottom: 1rem;
    right: 1rem;
    z-index: 600;
    display: flex;
    align-items: center;
    gap: 0.6rem;
    max-width: min(460px, 92vw);
    background: #b3261e;
    color: #fff;
    border-radius: var(--radius-lg);
    padding: 0.6rem 0.8rem;
    box-shadow: var(--shadow);
    font-size: 0.85rem;
  }
  .dot {
    width: 0.6rem;
    height: 0.6rem;
    border-radius: 50%;
    background: #fff;
    flex: none;
  }
  .text {
    flex: 1;
    overflow-wrap: anywhere;
  }
  button {
    border: none;
    border-radius: var(--radius-md);
    padding: 0.35rem 0.8rem;
    background: #fff;
    color: #b3261e;
    font-weight: 600;
    cursor: pointer;
  }
</style>
