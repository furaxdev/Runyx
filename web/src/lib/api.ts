import { withAdmin } from "./admin";

// Thin client for Runyx's own API (/api/runyx/*) and the Ollama/OpenAI
// surfaces, used by the web UI.

export interface Conversation {
  ID: string;
  Title: string;
  Model: string;
  Folder: string;
  Pinned: boolean;
  ProjectID: string;
  CreatedAt: string;
  UpdatedAt: string;
}

export interface Message {
  ID: string;
  ConversationID: string;
  ParentID: string;
  BranchID: string;
  Role: string;
  Content: string;
  CreatedAt: string;
}

export interface DashboardStats {
  loaded_models: { name: string; port: number; idle_seconds: number }[];
  total_ram_mb: number;
  total_vram_mb: number;
  backend: string;
}

export interface ModelEntry {
  name: string;
  modified_at: string;
  size: number;
  digest: string;
}

export interface UpdateCheckResult {
  current_version: string;
  latest_version?: string;
  update_available: boolean;
  download_url?: string;
  checked_at: string;
  error?: string;
  disabled?: boolean;
}

export interface GPUSaverStatus {
  enabled: boolean;
  available: boolean;
  recommended?: boolean;
  reason?: string;
  imported?: boolean;
  in_use?: boolean;
}

export interface DeviceInfo {
  id: string;
  name: string;
  created_at: string;
}

export interface PermissionsSnapshot {
  shell_agent: {
    enabled: boolean;
    work_dir: string;
    allow_prefixes: string[];
    deny_prefixes: string[];
  };
  vision_enabled: boolean;
  voice_enabled: boolean;
  web_search_on: boolean;
  devices: DeviceInfo[];
}

export type Fit = "comfortable" | "ok" | "tight" | "too_large";

export interface RegistryModel {
  id: string;
  name: string;
  publisher: string;
  family: string;
  params_b: number;
  repo: string;
  file: string;
  size_bytes: number;
  license: string;
  mmproj_file?: string;
  hf_url: string;
  description: string;
  capabilities: string[];
  context_length: number;
  installed: boolean;
  fit: Fit;
  pull_spec: string;
}

export interface Project {
  ID: string;
  Name: string;
  SystemPrompt: string;
  FilesDir: string;
}

export interface PullProgress {
  downloaded?: number;
  total?: number;
  done: boolean;
  name?: string;
  error?: string;
}

export interface PermissionModeState {
  mode: "ask" | "plan" | "auto" | "bypass";
  bypass_until?: string;
}

export interface DesktopStatus {
  active: boolean;
  device_name?: string;
  expires_at?: string;
}

export interface ApprovalRequest {
  id: string;
  kind: string;
  summary: string;
  detail: string;
  hash: string;
  created_at: string;
  expires_at: string;
}

// Every call in this module goes through this, so the admin header is
// attached in one place (see ./admin.ts).
const fetch = (input: RequestInfo | URL, init?: RequestInit) => globalThis.fetch(input, withAdmin(input, init));

async function json<T>(res: Response): Promise<T> {
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new Error(`HTTP ${res.status}: ${body}`);
  }
  return res.json() as Promise<T>;
}

export const api = {
  listConversations: () => fetch("/api/runyx/conversations").then((r) => json<Conversation[]>(r)),
  newConversation: (title: string, model: string) =>
    fetch("/api/runyx/conversations", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ Title: title, Model: model }),
    }).then((r) => json<Conversation>(r)),
  messages: (id: string, branch = "main") =>
    fetch(`/api/runyx/conversations/${id}/messages?branch=${encodeURIComponent(branch)}`).then((r) =>
      json<Message[]>(r)
    ),
  addMessage: (id: string, role: string, content: string, branch = "main", parentId = "") =>
    fetch(`/api/runyx/conversations/${id}/messages`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ Role: role, Content: content, Branch: branch, ParentID: parentId }),
    }).then((r) => json<Message>(r)),
  pin: (id: string, pinned: boolean) =>
    fetch(`/api/runyx/conversations/${id}/pin`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ Pinned: pinned }),
    }),
  rename: (id: string, title: string) =>
    fetch(`/api/runyx/conversations/${id}/rename`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ Title: title }),
    }).then((r) => {
      if (!r.ok) throw new Error(`rename failed: HTTP ${r.status}`);
    }),
  deleteConversation: (id: string) =>
    fetch(`/api/runyx/conversations/${id}`, { method: "DELETE" }).then((r) => {
      if (!r.ok) throw new Error(`delete failed: HTTP ${r.status}`);
    }),
  exportConversation: (id: string, format: "markdown" | "json" = "markdown") =>
    fetch(`/api/runyx/conversations/${id}/export?format=${format}`).then(async (r) => {
      if (!r.ok) throw new Error(`export failed: HTTP ${r.status}`);
      return r.text();
    }),
  search: (q: string) => fetch(`/api/runyx/search?q=${encodeURIComponent(q)}`).then((r) => json<Message[]>(r)),
  dashboard: () => fetch("/api/runyx/dashboard").then((r) => json<DashboardStats>(r)),
  checkUpdate: () => fetch("/api/runyx/update").then((r) => json<UpdateCheckResult>(r)),
  gpuSaverStatus: (model?: string) =>
    fetch(`/api/runyx/gpu-saver${model ? `?model=${encodeURIComponent(model)}` : ""}`).then((r) => json<GPUSaverStatus>(r)),
  models: () => fetch("/v1/models").then((r) => json<{ data: { id: string }[] }>(r)),
  tags: () => fetch("/api/tags").then((r) => json<{ models: ModelEntry[] }>(r)),
  permissions: () => fetch("/api/runyx/permissions").then((r) => json<PermissionsSnapshot>(r)),
  revokeDevice: (id: string) => fetch(`/api/runyx/permissions/devices/${id}`, { method: "DELETE" }),
  whoami: () => fetch("/api/runyx/whoami").then((r) => json<{ first_name: string }>(r)),
  registry: () => fetch("/api/runyx/registry").then((r) => json<RegistryModel[]>(r)),
  deleteModel: (name: string) =>
    fetch("/api/delete", {
      method: "DELETE",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name }),
    }),
  listProjects: () => fetch("/api/runyx/projects").then((r) => json<Project[]>(r)),
  newProject: (name: string) =>
    fetch("/api/runyx/projects", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ Name: name }),
    }).then((r) => json<Project>(r)),

  // Streams a server-side model pull as NDJSON progress lines. Pass
  // `signal` from an AbortController to implement "pause" — aborting
  // cancels the request, the server stops mid-chunk, and the partial
  // download resumes automatically the next time pull() is called with
  // the same model.
  async pull(
    target: { id: string } | { repo: string; file: string },
    onProgress: (p: PullProgress) => void,
    signal?: AbortSignal
  ): Promise<void> {
    const res = await fetch("/api/runyx/models/pull", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(target),
      signal,
    });
    if (!res.ok || !res.body) {
      throw new Error(`pull failed: HTTP ${res.status}`);
    }
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buf = "";
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      buf += decoder.decode(value, { stream: true });
      const lines = buf.split("\n");
      buf = lines.pop() ?? "";
      for (const line of lines) {
        if (!line.trim()) continue;
        try {
          onProgress(JSON.parse(line) as PullProgress);
        } catch {
          // ignore malformed line
        }
      }
    }
  },
  pairingQRCode: async (deviceName: string): Promise<{ ok: true; url: string } | { ok: false; error: string }> => {
    const res = await fetch("/api/runyx/pairing/qrcode", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ DeviceName: deviceName }),
    });
    if (!res.ok) {
      const body = await res.json().catch(() => ({ error: `HTTP ${res.status}` }));
      return { ok: false, error: body.error ?? `HTTP ${res.status}` };
    }
    const blob = await res.blob();
    return { ok: true, url: URL.createObjectURL(blob) };
  },
  transcribeAudio: (blob: Blob): Promise<{ text: string; warnings?: string[] }> => {
    const form = new FormData();
    form.append("file", blob, "recording.webm");
    return fetch("/api/runyx/voice/transcribe", { method: "POST", body: form }).then((r) => json(r));
  },
  synthesizeSpeech: async (text: string): Promise<Blob> => {
    const res = await fetch("/api/runyx/voice/synthesize", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ Text: text }),
    });
    if (!res.ok) throw new Error(`synthesize failed: HTTP ${res.status}`);
    return res.blob();
  },
  uploadAttachment: (file: File) => {
    const form = new FormData();
    form.append("file", file);
    return fetch("/api/runyx/attachments", { method: "POST", body: form }).then((r) =>
      json<{ file_name: string; kind: string; text: string; warnings?: string[] }>(r)
    );
  },

  // Pending human-approval requests (shell commands, Desktop Control
  // sessions, ...) -- see internal/approval. listApprovals is meant to
  // be polled; decideApproval's hash must be the exact one shown, or
  // the daemon refuses the decision (the request's content changed
  // since it was shown).
  listApprovals: () => fetch("/api/runyx/approvals").then((r) => json<ApprovalRequest[]>(r)),
  decideApproval: (id: string, hash: string, allow: boolean) =>
    fetch(`/api/runyx/approvals/${id}/decide`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ Hash: hash, Allow: allow }),
    }).then((r) => {
      if (!r.ok) throw new Error(`decide approval failed: HTTP ${r.status}`);
    }),

  // Desktop Control: request blocks (the daemon submits an approval
  // request and waits for a human on the PC to decide) until approved,
  // denied, or it expires. Call sites should expect this to take a
  // while and show that, rather than a frozen button.
  requestDesktopControl: (requesterLabel: string) =>
    fetch("/api/runyx/desktop/request", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ RequesterLabel: requesterLabel }),
    }).then((r) => json<{ token: string }>(r)),
  desktopScreenshot: (token: string) =>
    fetch("/api/runyx/desktop/screenshot", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ Token: token }),
    }).then((r) => {
      if (!r.ok) throw new Error(`screenshot failed: HTTP ${r.status}`);
      return r.blob();
    }),
  desktopInput: (
    token: string,
    input: { Action: string; X?: number; Y?: number; Button?: string; DY?: number; Text?: string; Key?: string }
  ) =>
    fetch("/api/runyx/desktop/input", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ Token: token, ...input }),
    }).then((r) => {
      if (!r.ok) throw new Error(`input failed: HTTP ${r.status}`);
    }),
  adminCheck: () => fetch("/api/runyx/admin/check").then((r) => json<{ admin: boolean }>(r)),
  permissionMode: () => fetch("/api/runyx/permission-mode").then((r) => json<PermissionModeState>(r)),
  setPermissionMode: (mode: PermissionModeState["mode"]) =>
    fetch("/api/runyx/permission-mode", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ Mode: mode }),
    }).then((r) => json<PermissionModeState>(r)),
  desktopStatus: () => fetch("/api/runyx/desktop/status").then((r) => json<DesktopStatus>(r)),
  stopDesktopControl: () =>
    fetch("/api/runyx/desktop/stop", { method: "POST" }).then((r) => {
      if (!r.ok) throw new Error(`stop failed: HTTP ${r.status}`);
    }),
  endDesktopControl: (token: string) =>
    fetch("/api/runyx/desktop/end", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ Token: token }),
    }),

  // Streams assistant text via the OpenAI-compatible endpoint, calling
  // onDelta for each token chunk.
  async streamChat(
    model: string,
    messages: { role: string; content: string }[],
    onDelta: (text: string) => void,
    signal?: AbortSignal,
    opts?: { maxTokens?: number; temperature?: number }
  ): Promise<void> {
    const res = await fetch("/v1/chat/completions", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        model,
        messages,
        stream: true,
        ...(opts?.maxTokens !== undefined ? { max_tokens: opts.maxTokens } : {}),
        ...(opts?.temperature !== undefined ? { temperature: opts.temperature } : {}),
      }),
      signal,
    });
    if (!res.ok || !res.body) {
      throw new Error(`chat request failed: HTTP ${res.status}`);
    }
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buf = "";
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      buf += decoder.decode(value, { stream: true });
      const lines = buf.split("\n");
      buf = lines.pop() ?? "";
      for (const line of lines) {
        if (!line.startsWith("data: ")) continue;
        const data = line.slice(6);
        if (data === "[DONE]") return;
        try {
          const chunk = JSON.parse(data);
          const delta = chunk.choices?.[0]?.delta?.content;
          if (delta) onDelta(delta);
        } catch {
          // ignore malformed keep-alive lines
        }
      }
    }
  },
};

// ---- Runyx Code (internal/codesession) ----

export interface CodeEvent {
  seq: number;
  kind: "user" | "assistant" | "tool" | "approval" | "error";
  text: string;
  tool?: string;
  approval_id?: string;
  detail?: string;
  needs_pc?: boolean;
  decision?: "" | "allowed" | "denied" | "expired";
}

export interface CodeSession {
  id: string;
  title: string;
  project: string;
  model: string;
  status: "running" | "waiting" | "idle" | "error";
  pinned: boolean;
  origin: string;
  preview: string;
  version: number;
  mascot: "idle" | "thinking" | "working" | "waiting" | "done" | "error";
  mascot_tool?: string;
  mascot_since: string;
  events?: CodeEvent[];
}

async function ok(res: Response): Promise<void> {
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    let msg = body;
    try {
      msg = JSON.parse(body).error ?? body;
    } catch {
      // not JSON
    }
    throw new Error(msg || `HTTP ${res.status}`);
  }
}

const postJSON = (url: string, body: unknown) =>
  fetch(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

export const codeApi = {
  status: () => fetch("/api/runyx/code/status").then((r) => json<{ enabled: boolean; projects: string[] }>(r)),
  list: () => fetch("/api/runyx/code/sessions").then((r) => json<CodeSession[]>(r)),
  create: async (project: string, model: string, prompt: string) => {
    const r = await postJSON("/api/runyx/code/sessions", { project, model, prompt });
    await ok(r.clone());
    return (await r.json()) as CodeSession;
  },
  /** With knownVersion, waits (up to ~25 s) until the session changes. */
  get: (id: string, knownVersion?: number, signal?: AbortSignal) =>
    fetch(`/api/runyx/code/sessions/${encodeURIComponent(id)}${knownVersion !== undefined ? `?wait=1&version=${knownVersion}` : ""}`, { signal }).then((r) =>
      json<CodeSession>(r)
    ),
  send: async (id: string, text: string) => ok(await postJSON(`/api/runyx/code/sessions/${encodeURIComponent(id)}/messages`, { text })),
  stop: async (id: string) => ok(await postJSON(`/api/runyx/code/sessions/${encodeURIComponent(id)}/stop`, {})),
  pin: async (id: string, pinned: boolean) => ok(await postJSON(`/api/runyx/code/sessions/${encodeURIComponent(id)}/pin`, { pinned })),
  remove: async (id: string) => ok(await fetch(`/api/runyx/code/sessions/${encodeURIComponent(id)}`, { method: "DELETE" })),
  decide: async (id: string, approvalId: string, allow: boolean) =>
    ok(await postJSON(`/api/runyx/code/sessions/${encodeURIComponent(id)}/approvals/${encodeURIComponent(approvalId)}`, { allow })),
};

/** What the mascot shows for a session; "done" lasts 4 s (Runyx Code plan). */
export function sessionMascot(s: CodeSession, now = Date.now()): "idle" | "thinking" | "working" | "done" | "error" {
  switch (s.mascot) {
    case "thinking":
    case "working":
    case "error":
      return s.mascot;
    case "done":
      return now - Date.parse(s.mascot_since) < 4000 ? "done" : "idle";
    default:
      return "idle";
  }
}

/** The mascot's caption while a turn runs, or "" when idle. */
export function sessionMascotCaption(s: CodeSession): string {
  switch (s.mascot) {
    case "thinking":
      return "Runyx réfléchit…";
    case "working":
      return (
        { read_file: "Lit un fichier…", list_dir: "Parcourt le projet…", write_file: "Écrit un fichier…", run_command: "Lance une commande…", command: "Lance une commande…" }[
          s.mascot_tool ?? ""
        ] ?? "Travaille…"
      );
    case "waiting":
      return "Attend ta validation";
    default:
      return "";
  }
}

// ---- Runyx cloud account (internal/account) ----

export interface AccountStatus {
  enabled: boolean;
  /** Can be turned on from Settings (the endpoints are known). */
  available?: boolean;
  signed_in: boolean;
  email?: string;
  plan: "free" | "pro" | "max";
  features: string[];
  limits?: { cloud_model_tokens: number; cloud_code_hours: number; container_hours: number };
  renews_at?: string | null;
  checked_at?: string;
  error?: string;
}

export interface CloudPlan {
  id: "free" | "pro" | "max";
  name: string;
  monthly_cents: number;
  features: { id: string; label: string; description: string }[];
  limits: { cloud_model_tokens: number; cloud_code_hours: number; container_hours: number };
}

export const accountApi = {
  status: () => fetch("/api/runyx/account").then((r) => json<AccountStatus>(r)),
  plans: () => fetch("/api/runyx/account/plans").then((r) => json<{ plans: CloudPlan[] }>(r)),
  sendCode: async (email: string) => ok(await postJSON("/api/runyx/account/code", { email })),
  verify: async (email: string, code: string) => {
    const r = await postJSON("/api/runyx/account/verify", { email, code });
    await ok(r.clone());
    return (await r.json()) as AccountStatus;
  },
  setEnabled: async (enabled: boolean) => {
    const r = await postJSON("/api/runyx/account/enable", { enabled });
    await ok(r.clone());
    return (await r.json()) as AccountStatus;
  },
  refresh: async () => {
    const r = await postJSON("/api/runyx/account/refresh", {});
    await ok(r.clone());
    return (await r.json()) as AccountStatus;
  },
  logout: async () => {
    const r = await postJSON("/api/runyx/account/logout", {});
    await ok(r.clone());
    return (await r.json()) as AccountStatus;
  },
  checkout: async (plan: string) => {
    const r = await postJSON("/api/runyx/account/checkout", { plan });
    await ok(r.clone());
    return (await r.json()) as { url?: string; sandbox?: boolean; plan?: string; renews_at?: string };
  },
};

/** "12 €/mois", or "Gratuit". */
export function formatPrice(cents: number): string {
  if (cents === 0) return "Gratuit";
  const euros = cents / 100;
  return `${Number.isInteger(euros) ? euros : euros.toFixed(2).replace(".", ",")} €/mois`;
}
