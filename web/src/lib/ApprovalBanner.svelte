<script context="module" lang="ts">
  // Control, bidi-override and zero-width characters can hide or reorder
  // what a human is approving; \n is kept so multi-line details still read.
  const SUSPICIOUS =
    /[\u0000-\u0009\u000B-\u001F\u007F-\u009F​-‏‪-‮⁦-⁩﻿]/g;

  export function sanitize(s: string): { text: string; replaced: boolean } {
    let replaced = false;
    const text = s.replace(SUSPICIOUS, () => {
      replaced = true;
      return "⍰";
    });
    return { text, replaced };
  }

  export function kindLabel(kind: string): string {
    switch (kind) {
      case "desktop_control":
        return "CONTRÔLE TOTAL DU PC";
      case "command":
        return "COMMANDE SHELL";
      default:
        return kind;
    }
  }

  export const SWAP_LOCK_MS = 1000;
</script>

<script lang="ts">
  import { onMount, onDestroy } from "svelte";
  import { fly } from "svelte/transition";
  import { api, type ApprovalRequest } from "./api";

  export let reduceMotion = false;

  // Polled every 2s; this is the only place pending approvals surface.
  // The daemon lists them oldest first and only the oldest is shown, so
  // the request under the cursor can't silently change between polls.
  let pending: ApprovalRequest[] = [];
  let deciding: Record<string, boolean> = {};
  let timer: ReturnType<typeof setInterval>;

  let shownId: string | undefined;
  let locked = false;
  let lockTimer: ReturnType<typeof setTimeout> | undefined;

  async function poll() {
    try {
      pending = await api.listApprovals();
    } catch {
      // Keep showing what we last had while the daemon is unreachable.
    }
  }

  async function decide(req: ApprovalRequest, allow: boolean) {
    if (locked || deciding[req.id]) return;
    deciding = { ...deciding, [req.id]: true };
    try {
      await api.decideApproval(req.id, req.hash, allow);
    } catch {
      // Already expired or decided elsewhere; the next poll drops it.
    }
    await poll();
  }

  // Anti click-swap: whenever a different request takes the slot, both
  // buttons stay disabled briefly so a click aimed at the previous one
  // can't land on it.
  function onShown(id: string | undefined) {
    if (id === shownId) return;
    shownId = id;
    clearTimeout(lockTimer);
    locked = id !== undefined;
    if (locked) lockTimer = setTimeout(() => (locked = false), SWAP_LOCK_MS);
  }

  $: current = pending[0];
  $: onShown(current?.id);
  $: summary = current ? sanitize(current.summary) : { text: "", replaced: false };
  $: detail = current ? sanitize(current.detail) : { text: "", replaced: false };
  $: suspicious = summary.replaced || detail.replaced;
  $: duration = reduceMotion ? 0 : 220;

  onMount(() => {
    poll();
    timer = setInterval(poll, 2000);
  });
  onDestroy(() => {
    clearInterval(timer);
    clearTimeout(lockTimer);
  });
</script>

{#if current}
  <div class="banner" role="alertdialog" aria-labelledby="approval-kind" transition:fly={{ y: -20, duration }}>
    <div class="scroll">
      <div class="head">
        <span id="approval-kind" class="kind" class:danger={current.kind === "desktop_control"}>
          {kindLabel(current.kind)}
        </span>
        <span class="counter">1 / {pending.length}</span>
      </div>
      <strong class="summary">{summary.text}</strong>
      {#if suspicious}
        <p class="warning">
          Attention : cette demande contient des caractères invisibles ou de contrôle, remplacés par ⍰.
        </p>
      {/if}
      <pre class="detail">{detail.text}</pre>
    </div>
    <div class="actions">
      <button class="deny" on:click={() => decide(current, false)} disabled={locked || deciding[current.id]}>
        Refuser
      </button>
      <button class="allow" on:click={() => decide(current, true)} disabled={locked || deciding[current.id]}>
        Autoriser
      </button>
    </div>
  </div>
{/if}

<style>
  .banner {
    position: fixed;
    top: 1rem;
    left: 50%;
    transform: translateX(-50%);
    width: min(560px, 92vw);
    max-height: 90vh;
    background: var(--bg-elevated);
    border: 2px solid var(--accent);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow);
    z-index: 500;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .scroll {
    overflow-y: auto;
    padding: 0.9rem 1.1rem 0.4rem;
    min-height: 0;
  }
  .head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 0.75rem;
    margin-bottom: 0.5rem;
  }
  .kind {
    font-size: 1.35rem;
    font-weight: 800;
    letter-spacing: 0.03em;
    color: var(--accent);
    word-break: break-word;
  }
  .kind.danger {
    color: #e5484d;
  }
  .counter {
    flex-shrink: 0;
    font-size: 0.85rem;
    color: var(--text-muted);
    font-variant-numeric: tabular-nums;
  }
  .summary {
    display: block;
    color: var(--text);
    font-size: 0.9rem;
    word-break: break-word;
  }
  .warning {
    margin: 0.5rem 0 0;
    padding: 0.4rem 0.6rem;
    border-radius: var(--radius-md, 8px);
    background: rgba(229, 72, 77, 0.15);
    color: #e5484d;
    font-size: 0.8rem;
    font-weight: 600;
  }
  .detail {
    margin: 0.5rem 0 0;
    font-family: var(--font-mono, monospace);
    font-size: 0.78rem;
    color: var(--text);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .actions {
    flex-shrink: 0;
    display: flex;
    justify-content: flex-end;
    gap: 0.5rem;
    padding: 0.6rem 1.1rem 0.9rem;
    border-top: 1px solid var(--border, rgba(127, 127, 127, 0.25));
    background: var(--bg-elevated);
  }
  .actions button {
    border: none;
    border-radius: var(--radius-md, 8px);
    padding: 0.5rem 1rem;
    font-size: 0.9rem;
    cursor: pointer;
  }
  .actions button:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .deny {
    background: transparent;
    color: var(--text-muted);
    border: 1px solid var(--text-muted) !important;
  }
  .allow {
    background: var(--accent);
    color: var(--accent-contrast, #fff);
  }
</style>
