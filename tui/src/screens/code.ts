// Runyx Code screen: the sessions that run on this PC (same daemon API
// as the phone's Code tab and the web UI), a session followed live with
// the daemon's long poll, its approvals, and the mascot that shows what
// the session is doing right now. This TUI is the PC (admin), so it may
// allow any request, needs_pc ones included.
//
// Keys -- list: Up/Down, Enter open, n new, p pin, Delete remove, Esc back.
// New session: type the request, Tab next project, Enter launch, Esc cancel.
// Session: type + Enter reply, Ctrl+A allow, Ctrl+D deny, Ctrl+X stop,
// Up/Down scroll, Esc back to the list.
import type { Terminal } from "../term/terminal.js";
import type { Screen } from "../term/buffer.js";
import type { Rect } from "../layout/flex.js";
import { drawBox } from "../widgets/box.js";
import { drawLine, wrapText } from "../widgets/text.js";
import { TextBuffer, drawTextInput } from "../widgets/textinput.js";
import type { RunyxClient } from "../api/client.js";
import type { CodeSession } from "../api/types.js";
import { drawMascot, MASCOT_COLS, MASCOT_ROWS, MASCOT_TICK_MS, reducedMotionFromEnv } from "../mascot/render.js";
import { pendingApproval, sessionCaption, sessionMascot, statusLabel, transcript, type TranscriptLine } from "../code/model.js";

const LIST_REFRESH_MS = 3000;

export interface CodeScreenOptions {
  model: string;
}

type Mode = "list" | "new" | "session";

export async function runCodeScreen(terminal: Terminal, client: RunyxClient, opts: CodeScreenOptions): Promise<{ action: "back" }> {
  const reducedMotion = reducedMotionFromEnv();
  const input = new TextBuffer();
  let mode: Mode = "list";
  let enabled: boolean | null = null;
  let projects: string[] = [""];
  let projectIdx = 0;
  let sessions: CodeSession[] = [];
  let selected = 0;
  let open: CodeSession | null = null;
  let follow: AbortController | null = null;
  let scrollUp = 0;
  let status = "";
  let error: string | null = null;
  let model = opts.model;

  async function refreshList(): Promise<void> {
    try {
      const st = await client.codeStatus();
      enabled = st.enabled;
      projects = st.projects.length ? st.projects : [""];
      if (projectIdx >= projects.length) projectIdx = 0;
      if (st.enabled) sessions = await client.codeSessions();
      if (selected >= sessions.length) selected = Math.max(0, sessions.length - 1);
      error = null;
    } catch (e) {
      error = (e as Error).message ?? String(e);
    }
    terminal.requestRender();
  }

  /** Follows one session until the user leaves it (long poll on its version). */
  async function followSession(id: string): Promise<void> {
    follow?.abort();
    const ctrl = new AbortController();
    follow = ctrl;
    let version: number | undefined;
    while (!ctrl.signal.aborted) {
      try {
        const s = await client.codeSession(id, version, ctrl.signal);
        if (ctrl.signal.aborted) return;
        open = s;
        version = s.version;
        error = null;
      } catch (e) {
        if (ctrl.signal.aborted) return;
        error = (e as Error).message ?? String(e);
        await new Promise((r) => setTimeout(r, 2000));
      }
      terminal.requestRender();
    }
  }

  function openSession(s: CodeSession): void {
    open = s;
    mode = "session";
    scrollUp = 0;
    input.clear();
    status = "";
    void followSession(s.id);
  }

  function leaveSession(): void {
    follow?.abort();
    follow = null;
    open = null;
    mode = "list";
    input.clear();
    void refreshList();
  }

  function act(p: Promise<unknown>, done: string): void {
    p.then(() => {
      status = done;
      terminal.requestRender();
    }).catch((e) => {
      status = `échec : ${(e as Error).message ?? e}`;
      terminal.requestRender();
    });
  }

  // ---- drawing ----

  function drawList(screen: Screen, inner: Rect): void {
    const theme = terminal.theme;
    const footer = inner.row + inner.height - 1;
    if (enabled === false) {
      drawLine(screen, inner, inner.row, "Runyx Code est désactivé.", { fg: theme.text, attrs: { bold: true } });
      drawLine(screen, inner, inner.row + 1, "Mets agent_work_dir dans config.toml : le dossier qui contient tes projets.", { fg: theme.textMuted });
      drawLine(screen, inner, footer, "Esc/q : retour", { fg: theme.textMuted });
      return;
    }
    const ordered = orderedSessions();
    let row = inner.row;
    let lastPinned: boolean | null = null;
    if (ordered.length === 0) {
      drawLine(screen, inner, row++, "Aucune session. Appuie sur n pour en lancer une.", { fg: theme.textMuted });
    }
    ordered.forEach((s, i) => {
      if (row >= footer - 1) return;
      if (s.pinned !== lastPinned) {
        if (lastPinned !== null) row++;
        drawLine(screen, inner, row++, s.pinned ? "ÉPINGLÉS" : "SESSIONS RÉCENTES", { fg: theme.textMuted, attrs: { bold: true } });
        lastPinned = s.pinned;
      }
      const sel = i === selected;
      const badge = s.status === "waiting" ? " ✋" : s.status === "running" ? " ●" : s.mascot === "error" ? " !" : "";
      const line = `${sel ? ">" : " "} ${s.title}${badge}  — ${statusLabel(s)}${s.preview ? ` · ${s.preview}` : ""}`;
      drawLine(screen, inner, row++, line, { fg: s.status === "waiting" ? theme.warning : theme.text, bg: sel ? theme.surfaceElevated : null }, true);
    });
    drawLine(screen, inner, footer, status || "↑/↓ choisir  Entrée ouvrir  n nouvelle  p épingler  Suppr supprimer  Esc retour", {
      fg: status ? theme.warning : theme.textMuted,
    }, true);
  }

  function drawNew(screen: Screen, inner: Rect): void {
    const theme = terminal.theme;
    drawLine(screen, inner, inner.row, "Nouvelle session", { fg: theme.text, attrs: { bold: true } });
    drawLine(screen, inner, inner.row + 1, `Projet : ${projects[projectIdx] || "Dossier racine"}   (Tab pour changer)`, { fg: theme.textMuted });
    drawLine(screen, inner, inner.row + 2, `Modèle : ${model || "aucun modèle installé"}`, { fg: theme.textMuted });
    drawTextInput(screen, { row: inner.row + 4, col: inner.col, width: inner.width, height: Math.max(1, inner.height - 6) }, input, "Décris ce que Runyx doit faire…", {
      fg: theme.text,
      placeholderFg: theme.textMuted,
    });
    drawLine(screen, inner, inner.row + inner.height - 1, status || "Entrée lancer  Tab projet  Esc annuler", { fg: status ? theme.warning : theme.textMuted });
  }

  function drawSession(screen: Screen, inner: Rect, s: CodeSession): void {
    const theme = terminal.theme;
    const now = Date.now();
    const footerRow = inner.row + inner.height - 1;
    const inputRow = footerRow - 2;
    const showMascot = inner.width >= MASCOT_COLS + 30 && inner.height >= MASCOT_ROWS + 5;
    const textWidth = showMascot ? inner.width - MASCOT_COLS - 2 : inner.width;

    drawLine(screen, inner, inner.row, `${s.project || "Dossier racine"} · ${s.model}`, { fg: theme.textMuted }, true);

    // Mascot panel, top right: the session's exact state from the daemon.
    const caption = sessionCaption(s);
    if (showMascot) {
      const col = inner.col + inner.width - MASCOT_COLS;
      drawMascot(screen, inner.row + 1, col, sessionMascot(s, now), now, theme.background, reducedMotion);
      const capRect: Rect = { row: inner.row + 1 + MASCOT_ROWS, col: col - 2, width: MASCOT_COLS + 2, height: 2 };
      wrapText(caption, capRect.width).slice(0, 2).forEach((l, i) => drawLine(screen, capRect, capRect.row + i, l, { fg: s.mascot === "waiting" ? theme.warning : theme.textMuted }));
    }

    // Transcript, bottom-aligned, scrollable with Up/Down.
    const area: Rect = { row: inner.row + 2, col: inner.col, width: textWidth, height: Math.max(1, inputRow - inner.row - 3) };
    const wrapped: TranscriptLine[] = [];
    for (const l of transcript(s)) for (const w of l.text === "" ? [""] : wrapText(l.text, area.width)) wrapped.push({ text: w, tone: l.tone });
    if (!showMascot && caption) wrapped.push({ text: caption, tone: "approval" });
    const maxUp = Math.max(0, wrapped.length - area.height);
    if (scrollUp > maxUp) scrollUp = maxUp;
    const start = Math.max(0, wrapped.length - area.height - scrollUp);
    wrapped.slice(start, start + area.height).forEach((l, i) => {
      const fg = { user: theme.accent, assistant: theme.text, tool: theme.textMuted, approval: theme.warning, error: theme.danger, muted: theme.textMuted }[l.tone];
      drawLine(screen, area, area.row + i, l.text, l.tone === "user" ? { fg, attrs: { bold: true } } : { fg });
    });

    const running = s.status === "running" || s.status === "waiting";
    const inputRect: Rect = { row: inputRow, col: inner.col, width: inner.width, height: 1 };
    drawLine(screen, inner, inputRow - 1, "─".repeat(inner.width), { fg: theme.border });
    drawTextInput(screen, inputRect, input, running ? "Runyx travaille…" : "Répondre…", { fg: theme.text, placeholderFg: theme.textMuted });

    const pending = pendingApproval(s);
    const hints = pending
      ? "Ctrl+A autoriser une fois  Ctrl+D refuser  Ctrl+X arrêter  Esc sessions"
      : running
        ? "Ctrl+X arrêter  ↑/↓ défiler  Esc sessions"
        : "Entrée envoyer  ↑/↓ défiler  Esc sessions";
    drawLine(screen, inner, footerRow, error ? `erreur : ${error}` : status || hints, { fg: error ? theme.danger : status ? theme.warning : theme.textMuted }, true);
  }

  function draw(screen: Screen): void {
    const theme = terminal.theme;
    const full: Rect = { row: 0, col: 0, width: screen.width, height: screen.height };
    const title = mode === "session" && open ? `Code — ${open.title}` : "Code";
    const inner = drawBox(screen, full, { title, borderFg: theme.border, fg: theme.accent });
    if (mode === "list" && error && enabled === null) {
      drawLine(screen, inner, inner.row, `erreur : ${error}`, { fg: theme.danger });
      return;
    }
    if (mode === "session" && open) drawSession(screen, inner, open);
    else if (mode === "new") drawNew(screen, inner);
    else drawList(screen, inner);
  }

  function orderedSessions(): CodeSession[] {
    return [...sessions.filter((s) => s.pinned), ...sessions.filter((s) => !s.pinned)];
  }

  // ---- startup ----

  terminal.setDrawFn(draw);
  await refreshList();
  if (!model) {
    try {
      model = (await client.listModels())[0]?.name ?? "";
    } catch {
      // stays empty; the "new session" form says so
    }
  }
  const listTimer = setInterval(() => {
    if (mode === "list") void refreshList();
  }, LIST_REFRESH_MS);
  const mascotTick = setInterval(() => {
    if (mode === "session") terminal.requestRender();
  }, MASCOT_TICK_MS);

  return new Promise((resolve) => {
    const finish = () => {
      follow?.abort();
      clearInterval(listTimer);
      clearInterval(mascotTick);
      terminal.off("key", onKey);
      resolve({ action: "back" });
    };

    const typing = (e: { key: string; ctrl: boolean }): boolean => {
      if (e.key === "Backspace") input.backspace();
      else if (e.key === "Delete") input.deleteForward();
      else if (e.key === "Left") input.moveLeft();
      else if (e.key === "Right") input.moveRight();
      else if (e.key.length === 1 && !e.ctrl) input.insert(e.key);
      else return false;
      return true;
    };

    const onKey = (e: { key: string; ctrl: boolean }) => {
      status = "";
      if (mode === "list") {
        const ordered = orderedSessions();
        const cur = ordered[selected];
        if (e.key === "Escape" || e.key === "q") return finish();
        if (e.key === "Up") selected = Math.max(0, selected - 1);
        else if (e.key === "Down") selected = Math.min(Math.max(0, ordered.length - 1), selected + 1);
        else if (e.key === "Enter" && cur) openSession(cur);
        else if (e.key === "n" && enabled) {
          mode = "new";
          input.clear();
        } else if (e.key === "p" && cur) act(client.codePin(cur.id, !cur.pinned).then(refreshList), cur.pinned ? "désépinglée" : "épinglée");
        else if (e.key === "Delete" && cur) act(client.codeDelete(cur.id).then(refreshList), `supprimée : ${cur.title}`);
      } else if (mode === "new") {
        if (e.key === "Escape") {
          mode = "list";
          input.clear();
        } else if (e.key === "Tab") projectIdx = (projectIdx + 1) % projects.length;
        else if (e.key === "Enter") {
          const prompt = input.value().trim();
          if (!prompt) status = "écris d'abord ce que Runyx doit faire";
          else if (!model) status = "aucun modèle installé";
          else {
            input.clear();
            client
              .codeCreate(projects[projectIdx] ?? "", model, prompt)
              .then((s) => openSession(s))
              .catch((err) => {
                status = `échec : ${(err as Error).message ?? err}`;
                terminal.requestRender();
              });
          }
        } else typing(e);
      } else if (mode === "session" && open) {
        const s = open;
        const pending = pendingApproval(s);
        const running = s.status === "running" || s.status === "waiting";
        if (e.key === "Escape") leaveSession();
        else if (e.ctrl && e.key === "a" && pending?.approval_id) act(client.codeDecide(s.id, pending.approval_id, true), "autorisé une fois");
        else if (e.ctrl && e.key === "d" && pending?.approval_id) act(client.codeDecide(s.id, pending.approval_id, false), "refusé");
        else if (e.ctrl && e.key === "x" && running) act(client.codeStop(s.id), "arrêt demandé");
        else if (e.key === "Up") scrollUp += 1;
        else if (e.key === "Down") scrollUp = Math.max(0, scrollUp - 1);
        else if (e.key === "Enter") {
          const text = input.value().trim();
          if (text && !running) {
            input.clear();
            scrollUp = 0;
            act(client.codeSend(s.id, text), "");
          }
        } else typing(e);
      }
      terminal.requestRender();
    };
    terminal.on("key", onKey);
    terminal.requestRender();
  });
}
