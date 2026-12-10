<script lang="ts">
  import { onMount, onDestroy } from "svelte";
  import { fly } from "svelte/transition";
  import { api, type ApprovalRequest } from "./api";

  export let reduceMotion = false;

  // Polled, not pushed: internal/approval has no subscribe/notify
  // mechanism (it's a generic queue any component can Submit to), and
  // a 2s poll is plenty responsive for something a human must notice
  // and act on anyway -- this is the only place in the whole app that
  // surfaces a pending approval (shell commands, Desktop Control
  // sessions, ...) at all, so it's mounted once in App.svelte, not
  // per-view.
  let pending: ApprovalRequest[] = [];
  let deciding: Record<string, boolean> = {};
  let timer: ReturnType<typeof setInterval>;

  async function poll() {
    try {
      pending = await api.listApprovals();
    } catch {
      // The daemon being briefly unreachable shouldn't flash an empty
      // banner away and back; just keep showing whatever we last had.
    }
  }

  async function decide(req: ApprovalRequest, allow: boolean) {
    deciding = { ...deciding, [req.id]: true };
    try {
      await api.decideApproval(req.id, req.hash, allow);
    } catch {
      // Most likely it already expired or was decided elsewhere
      // (another client); the next poll will drop it from the list.
    }
    await poll();
  }

  $: duration = reduceMotion ? 0 : 220;

  onMount(() => {
    poll();
    timer = setInterval(poll, 2000);
  });
  onDestroy(() => clearInterval(timer));
</script>

{#each pending as req (req.id)}
  <div class="banner" role="alertdialog" transition:fly={{ y: -20, duration }}>
    <div class="body">
      <strong>{req.summary}</strong>
      <pre class="detail">{req.detail}</pre>
    </div>
    <div class="actions">
      <button class="deny" on:click={() => decide(req, false)} disabled={deciding[req.id]}>Refuser</button>
      <button class="allow" on:click={() => decide(req, true)} disabled={deciding[req.id]}>Autoriser</button>
    </div>
  </div>
{/each}

<style>
  .banner {
    position: fixed;
    top: 1rem;
    left: 50%;
    transform: translateX(-50%);
    width: min(520px, 92vw);
    background: var(--bg-elevated);
    border: 1px solid var(--accent);
    border-radius: var(--radius-lg);
    padding: 0.9rem 1.1rem;
    box-shadow: var(--shadow);
    z-index: 500;
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }
  .body strong {
    display: block;
    color: var(--text);
    font-size: 0.9rem;
  }
  .detail {
    margin: 0.4rem 0 0;
    font-family: var(--font-mono, monospace);
    font-size: 0.75rem;
    color: var(--text-muted);
    white-space: pre-wrap;
    word-break: break-word;
    max-height: 8rem;
    overflow-y: auto;
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: 0.5rem;
  }
  .actions button {
    border: none;
    border-radius: var(--radius-md, 8px);
    padding: 0.45rem 0.9rem;
    font-size: 0.85rem;
    cursor: pointer;
  }
  .actions button:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .deny {
    background: transparent;
    color: var(--text-muted);
  }
  .allow {
    background: var(--accent);
    color: var(--accent-contrast, #fff);
  }
</style>
