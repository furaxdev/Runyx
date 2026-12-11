// Pure helpers behind the Code screen, kept apart from the terminal so
// they can be tested: what the mascot shows for a session, its caption,
// and the transcript as plain lines.
import type { CodeEvent, CodeSession } from "../api/types.js";
import type { MascotState } from "../mascot/render.js";

/** "done" lasts 4 s after a turn (same rule as iOS and the web UI). */
export const DONE_FOR_MS = 4000;

export function sessionMascot(s: CodeSession, nowMs: number): MascotState {
  switch (s.mascot) {
    case "thinking":
    case "working":
    case "error":
      return s.mascot;
    case "done":
      return nowMs - Date.parse(s.mascot_since) < DONE_FOR_MS ? "done" : "idle";
    default:
      return "idle";
  }
}

const TOOL_CAPTION: Record<string, string> = {
  read_file: "Lit un fichier…",
  list_dir: "Parcourt le projet…",
  write_file: "Écrit un fichier…",
  run_command: "Lance une commande…",
  command: "Lance une commande…",
};

export function sessionCaption(s: CodeSession): string {
  switch (s.mascot) {
    case "thinking":
      return "Runyx réfléchit…";
    case "working":
      return TOOL_CAPTION[s.mascot_tool ?? ""] ?? "Travaille…";
    case "waiting":
      return "✋ Attend ta validation";
    case "error":
      return "Le tour a échoué";
    default:
      return "";
  }
}

/** The approval still waiting for a decision, if any (the last one). */
export function pendingApproval(s: CodeSession): CodeEvent | undefined {
  const evs = s.events ?? [];
  for (let i = evs.length - 1; i >= 0; i--) {
    const ev = evs[i]!;
    if (ev.kind === "approval" && !ev.decision) return ev;
  }
  return undefined;
}

export function statusLabel(s: CodeSession): string {
  switch (s.status) {
    case "waiting":
      return "vous attend";
    case "running":
      return "en cours";
    case "error":
      return "erreur";
    default:
      return s.project || "dossier racine";
  }
}

export interface TranscriptLine {
  text: string;
  tone: "user" | "assistant" | "tool" | "approval" | "error" | "muted";
}

const DECISION: Record<string, string> = { allowed: "autorisé", denied: "refusé", expired: "expiré" };

/** The transcript as lines to wrap and draw, blank lines between turns. */
export function transcript(s: CodeSession): TranscriptLine[] {
  const out: TranscriptLine[] = [];
  for (const ev of s.events ?? []) {
    switch (ev.kind) {
      case "user":
        if (out.length > 0) out.push({ text: "", tone: "muted" });
        out.push({ text: `› ${ev.text}`, tone: "user" });
        break;
      case "assistant":
        out.push({ text: ev.text, tone: "assistant" });
        break;
      case "tool":
        out.push({ text: `  ⚙ ${ev.text}`, tone: "tool" });
        break;
      case "approval":
        out.push({ text: `? ${ev.text}`, tone: "approval" });
        if (ev.detail) for (const l of ev.detail.split("\n")) out.push({ text: `    ${l}`, tone: "muted" });
        if (ev.needs_pc) out.push({ text: "  Code exécuté directement : seul le PC peut l'autoriser.", tone: "muted" });
        out.push({ text: ev.decision ? `  → ${DECISION[ev.decision] ?? ev.decision}` : "  → en attente (Ctrl+A autoriser, Ctrl+D refuser)", tone: ev.decision ? "muted" : "approval" });
        break;
      default:
        out.push({ text: `! ${ev.text}`, tone: "error" });
    }
  }
  return out;
}
