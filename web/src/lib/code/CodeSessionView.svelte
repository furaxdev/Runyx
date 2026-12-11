<script lang="ts">
  // One Runyx Code session, followed live with the daemon's long poll
  // (?wait=1&version=V). The PC is admin, so it may allow every request,
  // needs_pc ones included; a phone may not.
  import { onDestroy, onMount, tick } from "svelte";
  import { codeApi, sessionMascot, sessionMascotCaption, type CodeEvent, type CodeSession } from "../api";
  import Mascot from "../Mascot.svelte";
  import { ChevronRight, Square, SendHorizontal, Check, X, Wrench, Hand } from "../icons";

  export let id: string;
  export let onBack: () => void;

  let session: CodeSession | null = null;
  let error = "";
  let reply = "";
  let busy = false;
  let now = Date.now();
  let scroller: HTMLDivElement;
  let alive = true;
  let ctrl: AbortController | null = null;
  let clock: ReturnType<typeof setInterval>;

  async function follow() {
    while (alive) {
      try {
        ctrl = new AbortController();
        const s = await codeApi.get(id, session?.version, ctrl.signal);
        const grew = (s.events?.length ?? 0) !== (session?.events?.length ?? 0);
        session = s;
        error = "";
        if (grew) {
          await tick();
          scroller?.scrollTo({ top: scroller.scrollHeight });
        }
      } catch (e) {
        if (!alive) return;
        error = String((e as Error).message ?? e);
        await new Promise((r) => setTimeout(r, 2000));
      }
    }
  }

  onMount(() => {
    void follow();
    clock = setInterval(() => (now = Date.now()), 500);
  });
  onDestroy(() => {
    alive = false;
    ctrl?.abort();
    clearInterval(clock);
  });

  async function act(fn: () => Promise<void>) {
    busy = true;
    try {
      await fn();
      error = "";
    } catch (e) {
      error = String((e as Error).message ?? e);
    } finally {
      busy = false;
    }
  }

  const send = () => {
    const text = reply.trim();
    if (!text) return;
    void act(async () => {
      await codeApi.send(id, text);
      reply = "";
    });
  };
  const decide = (ev: CodeEvent, allow: boolean) => act(() => codeApi.decide(id, ev.approval_id ?? "", allow));
  const stop = () => act(() => codeApi.stop(id));

  function onKey(e: KeyboardEvent) {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      send();
    }
  }

  const decisionLabel: Record<string, string> = { allowed: "Autorisé", denied: "Refusé", expired: "Expiré" };

  $: running = session?.status === "running" || session?.status === "waiting";
  $: caption = session ? sessionMascotCaption(session) : "";
  $: mascot = session ? sessionMascot(session, now) : "idle";
</script>

<div class="wrap">
  <header>
    <button class="back" on:click={onBack} aria-label="Retour aux sessions">
      <span class="flip"><ChevronRight size={16} aria-hidden="true" /></span> Sessions
    </button>
    <div class="head">
      <strong>{session?.title ?? "…"}</strong>
      {#if session}<span class="muted">{session.project || "Dossier racine"} · {session.model}</span>{/if}
    </div>
    {#if running}
      <button class="stop" on:click={stop} disabled={busy} aria-label="Arrêter la session">
        <Square size={12} fill="currentColor" aria-hidden="true" /> Arrêter
      </button>
    {/if}
  </header>

  <div class="events" bind:this={scroller}>
    {#each session?.events ?? [] as ev (ev.seq)}
      {#if ev.kind === "user"}
        <div class="user">{ev.text}</div>
      {:else if ev.kind === "assistant"}
        <div class="assistant">{ev.text}</div>
      {:else if ev.kind === "tool"}
        <div class="tool"><Wrench size={12} aria-hidden="true" /> <span>{ev.text}</span></div>
      {:else if ev.kind === "approval"}
        <div class="approval" class:pending={!ev.decision}>
          <div class="q">{ev.text}</div>
          {#if ev.detail}<pre>{ev.detail}</pre>{/if}
          {#if ev.needs_pc}<div class="warn">Code exécuté directement : seul le PC peut l'autoriser.</div>{/if}
          {#if !ev.decision}
            <div class="actions">
              <button class="allow" disabled={busy} on:click={() => decide(ev, true)}><Check size={14} aria-hidden="true" /> Autoriser une fois</button>
              <button class="deny" disabled={busy} on:click={() => decide(ev, false)}><X size={14} aria-hidden="true" /> Refuser</button>
            </div>
          {:else}
            <div class="muted small">{decisionLabel[ev.decision] ?? ev.decision}</div>
          {/if}
        </div>
      {:else}
        <div class="err">{ev.text}</div>
      {/if}
    {/each}
  </div>

  <div class="status" aria-live="polite">
    <Mascot state={mascot} size={40} label="Runyx" />
    <span class="muted">{caption || (session?.status === "error" && session.mascot === "error" ? "Le tour a échoué" : "")}</span>
    {#if session?.mascot === "waiting"}<span class="hand" aria-label="Attend ta validation"><Hand size={18} aria-hidden="true" /></span>{/if}
  </div>

  {#if error}<p class="error">{error}</p>{/if}

  <div class="composer">
    <textarea rows="2" placeholder={running ? "Runyx travaille…" : "Répondre"} bind:value={reply} on:keydown={onKey} disabled={running} aria-label="Répondre"></textarea>
    <button class="send" on:click={send} disabled={running || busy || !reply.trim()} aria-label="Envoyer">
      <SendHorizontal size={16} aria-hidden="true" />
    </button>
  </div>
</div>

<style>
  .wrap {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-height: 0;
    max-width: 820px;
    width: 100%;
    margin: 0 auto;
    padding: 1rem 2rem;
    box-sizing: border-box;
  }
  header {
    display: flex;
    align-items: center;
    gap: 1rem;
    padding-bottom: 0.75rem;
    border-bottom: 1px solid var(--border);
  }
  .back,
  .stop {
    display: flex;
    align-items: center;
    gap: 0.3rem;
    background: none;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    color: var(--text);
    padding: 0.3rem 0.6rem;
    font: inherit;
    font-size: 0.85rem;
    cursor: pointer;
  }
  .flip {
    display: inline-flex;
    transform: scaleX(-1);
  }
  .head {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .head strong {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .muted {
    color: var(--text-muted);
    font-size: 0.85rem;
  }
  .small {
    font-size: 0.8rem;
  }
  .events {
    flex: 1;
    overflow-y: auto;
    padding: 1rem 0;
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }
  .user {
    align-self: flex-end;
    background: var(--bg-sunken);
    border-radius: var(--radius-lg);
    padding: 0.5rem 0.8rem;
    max-width: 80%;
    white-space: pre-wrap;
  }
  .assistant {
    white-space: pre-wrap;
    line-height: 1.5;
  }
  .tool {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    color: var(--text-muted);
    font-family: var(--font-mono);
    font-size: 0.8rem;
  }
  .tool span {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .approval {
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    padding: 0.75rem;
    background: var(--bg-elevated);
  }
  .approval.pending {
    border-color: var(--accent);
  }
  .approval pre {
    font-family: var(--font-mono);
    font-size: 0.8rem;
    background: var(--bg-sunken);
    padding: 0.5rem;
    border-radius: var(--radius-sm);
    overflow-x: auto;
    max-height: 14rem;
    margin: 0.5rem 0;
  }
  .warn {
    font-size: 0.8rem;
    color: #b9770e;
    margin-bottom: 0.4rem;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
  }
  .actions button {
    display: flex;
    align-items: center;
    gap: 0.3rem;
    border-radius: var(--radius-md);
    padding: 0.35rem 0.8rem;
    font: inherit;
    font-size: 0.85rem;
    cursor: pointer;
    border: 1px solid var(--border);
    background: none;
    color: var(--text);
  }
  .actions .allow {
    background: var(--accent);
    color: var(--accent-contrast);
    border-color: var(--accent);
  }
  .err,
  .error {
    color: #c0392b;
  }
  .status {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    min-height: 44px;
  }
  .hand {
    display: inline-flex;
    color: var(--accent);
  }
  .composer {
    display: flex;
    gap: 0.5rem;
    align-items: flex-end;
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    background: var(--bg-elevated);
    padding: 0.6rem;
  }
  textarea {
    flex: 1;
    resize: none;
    border: none;
    background: transparent;
    color: var(--text);
    font: inherit;
    outline: none;
  }
  .send {
    background: var(--accent);
    color: var(--accent-contrast);
    border: none;
    border-radius: var(--radius-md);
    padding: 0.45rem;
    cursor: pointer;
    display: flex;
  }
  .send:disabled,
  button:disabled {
    opacity: 0.5;
    cursor: default;
  }
</style>
