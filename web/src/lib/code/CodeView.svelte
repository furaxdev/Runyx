<script lang="ts">
  // Runyx Code on the PC: sessions (pinned first), a "Nouvelle session"
  // composer with project + model, and the live session view. Same API
  // as the phone's Code screen (internal/codesession).
  import { onDestroy, onMount } from "svelte";
  import { codeApi, sessionMascot, type CodeSession, type RegistryModel } from "../api";
  import Mascot from "../Mascot.svelte";
  import CodeSessionView from "./CodeSessionView.svelte";
  import { Plus, Trash2, Star, Hand } from "../icons";

  export let installedModels: RegistryModel[] = [];
  export let model = "";

  let enabled: boolean | null = null;
  let projects: string[] = [];
  let project = "";
  let sessions: CodeSession[] = [];
  let openId: string | null = null;
  let draft = "";
  let error = "";
  let creating = false;
  let now = Date.now();
  let timer: ReturnType<typeof setInterval>;

  async function load() {
    try {
      const st = await codeApi.status();
      enabled = st.enabled;
      projects = st.projects;
      if (!projects.includes(project)) project = projects[0] ?? "";
      if (st.enabled) sessions = await codeApi.list();
      error = "";
    } catch (e) {
      error = String((e as Error).message ?? e);
    }
  }

  onMount(() => {
    void load();
    timer = setInterval(() => {
      now = Date.now();
      if (!openId) void load();
    }, 3000);
  });
  onDestroy(() => clearInterval(timer));

  async function create() {
    const prompt = draft.trim();
    if (!prompt || !model || creating) return;
    creating = true;
    try {
      const s = await codeApi.create(project, model, prompt);
      draft = "";
      openId = s.id;
      await load();
    } catch (e) {
      error = String((e as Error).message ?? e);
    } finally {
      creating = false;
    }
  }

  async function togglePin(s: CodeSession) {
    await codeApi.pin(s.id, !s.pinned).catch(() => {});
    await load();
  }

  async function remove(s: CodeSession) {
    if (!confirm(`Supprimer la session « ${s.title} » ?`)) return;
    await codeApi.remove(s.id).catch(() => {});
    await load();
  }

  function subtitle(s: CodeSession): string {
    const state = { waiting: "Vous attend", running: "En cours", error: "Erreur", idle: s.project || "Dossier racine" }[s.status];
    return s.preview ? `${state} · ${s.preview}` : state;
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      void create();
    }
  }

  $: if (!model && installedModels[0]) model = installedModels[0].pull_spec;
  $: pinned = sessions.filter((s) => s.pinned);
  $: recent = sessions.filter((s) => !s.pinned);
  $: groups = [
    { label: "Épinglés", list: pinned },
    { label: "Sessions récentes", list: recent },
  ];
</script>

{#if openId}
  {#key openId}
    <CodeSessionView id={openId} onBack={() => { openId = null; void load(); }} />
  {/key}
{:else}
  <div class="page">
    <h1>Code</h1>

    {#if error}<p class="error">{error}</p>{/if}

    {#if enabled === false}
      <div class="off">
        <Mascot state="sleep" size={56} />
        <p><strong>Runyx Code est désactivé.</strong></p>
        <p class="muted">Mets <code>agent_work_dir</code> dans <code>config.toml</code> : le dossier qui contient tes projets. Une session ne peut jamais en sortir.</p>
      </div>
    {:else if enabled}
      {#each groups as { label, list }}
        {#if label === "Sessions récentes" || list.length > 0}
          <section>
            <h2>{label}</h2>
            {#if list.length === 0}
              <p class="muted">Aucune session. Décris ce que Runyx doit faire dans un projet.</p>
            {/if}
            <ul>
              {#each list as s (s.id)}
                <li>
                  <button class="row" on:click={() => (openId = s.id)}>
                    <span class="text">
                      <span class="title">{s.title}</span>
                      <span class="sub">{subtitle(s)}</span>
                    </span>
                    {#if s.status === "waiting"}
                      <span class="hand" title="Vous attend" aria-label="Vous attend"><Hand size={18} aria-hidden="true" /></span>
                    {:else if s.status === "running" || s.mascot === "error"}
                      <Mascot state={sessionMascot(s, now)} size={24} />
                    {/if}
                  </button>
                  <button class="icon" title={s.pinned ? "Désépingler" : "Épingler"} aria-label={s.pinned ? "Désépingler" : "Épingler"} on:click={() => togglePin(s)}>
                    <Star size={14} fill={s.pinned ? "currentColor" : "none"} aria-hidden="true" />
                  </button>
                  <button class="icon" title="Supprimer" aria-label="Supprimer la session" on:click={() => remove(s)}>
                    <Trash2 size={14} aria-hidden="true" />
                  </button>
                </li>
              {/each}
            </ul>
          </section>
        {/if}
      {/each}

      <div class="composer">
        <textarea rows="2" placeholder="Nouvelle session" bind:value={draft} on:keydown={onKey} aria-label="Nouvelle session"></textarea>
        <div class="controls">
          <select bind:value={project} aria-label="Projet">
            {#each projects as p}<option value={p}>{p || "Dossier racine"}</option>{/each}
          </select>
          <select bind:value={model} aria-label="Modèle">
            {#each installedModels as m}<option value={m.pull_spec}>{m.name || m.pull_spec}</option>{:else}<option value="">Aucun modèle installé</option>{/each}
          </select>
          <button class="send" on:click={create} disabled={!draft.trim() || !model || creating} aria-label="Lancer la session">
            <Plus size={16} aria-hidden="true" /> Lancer
          </button>
        </div>
      </div>
    {/if}
  </div>
{/if}

<style>
  .page {
    flex: 1;
    overflow-y: auto;
    padding: 2rem 2.5rem;
    max-width: 760px;
    width: 100%;
    margin: 0 auto;
    box-sizing: border-box;
  }
  h1 {
    margin: 0 0 1.5rem;
  }
  h2 {
    font-size: 0.8rem;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--text-muted);
    font-weight: 500;
    margin: 0 0 0.5rem;
  }
  section {
    margin-bottom: 1.75rem;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    background: var(--bg-elevated);
    overflow: hidden;
  }
  ul:empty {
    display: none;
  }
  li {
    display: flex;
    align-items: center;
    border-top: 1px solid var(--border);
  }
  li:first-child {
    border-top: none;
  }
  .row {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.75rem 1rem;
    background: none;
    border: none;
    color: var(--text);
    text-align: left;
    cursor: pointer;
    font: inherit;
  }
  .row:hover {
    background: var(--bg-sunken);
  }
  .text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .title {
    font-weight: 500;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .sub {
    color: var(--text-muted);
    font-size: 0.875rem;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .hand {
    display: inline-flex;
    color: var(--accent);
  }
  .icon {
    background: none;
    border: none;
    color: var(--text-muted);
    padding: 0.5rem;
    cursor: pointer;
  }
  .icon:hover {
    color: var(--text);
  }
  .muted,
  .off p {
    color: var(--text-muted);
  }
  .off {
    text-align: center;
    padding: 2rem 0;
  }
  .off strong {
    color: var(--text);
  }
  .error {
    color: #c0392b;
  }
  .composer {
    position: sticky;
    bottom: 0;
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    background: var(--bg-elevated);
    box-shadow: var(--shadow);
    padding: 0.75rem;
  }
  textarea {
    width: 100%;
    box-sizing: border-box;
    resize: none;
    border: none;
    background: transparent;
    color: var(--text);
    font: inherit;
    outline: none;
  }
  .controls {
    display: flex;
    gap: 0.5rem;
    align-items: center;
  }
  select {
    background: var(--bg-sunken);
    color: var(--text);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    padding: 0.3rem 0.5rem;
    font: inherit;
    font-size: 0.85rem;
    max-width: 14rem;
  }
  .send {
    margin-left: auto;
    display: flex;
    align-items: center;
    gap: 0.3rem;
    background: var(--accent);
    color: var(--accent-contrast);
    border: none;
    border-radius: var(--radius-md);
    padding: 0.4rem 0.9rem;
    font: inherit;
    cursor: pointer;
  }
  .send:disabled {
    opacity: 0.5;
    cursor: default;
  }
</style>
