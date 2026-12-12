// This boot's admin secret proves the tab belongs to the human at this
// PC: the daemon hands it out only in the URL fragment of Runyx's own
// window, `runyx open`, and the link `runyx serve` prints. Fragments are
// never sent to a server or in a Referer; we move it into session
// storage (this tab only) and strip it from the address bar.
const KEY = "runyx.admin";

export function captureAdminSecret(): void {
  if (typeof location === "undefined") return;
  const match = /(?:^#|&)admin=([0-9a-f]{64})(?:&|$)/.exec(location.hash);
  if (!match) return;
  try {
    sessionStorage.setItem(KEY, match[1]);
  } catch {
    // Storage unavailable (private mode): the secret just won't survive a reload.
    memorySecret = match[1];
  }
  history.replaceState(null, "", location.pathname + location.search);
}

let memorySecret = "";

export function adminSecret(): string {
  try {
    return sessionStorage.getItem(KEY) ?? memorySecret;
  } catch {
    return memorySecret;
  }
}

// Same-origin requests get the admin header; never sent anywhere else.
export function withAdmin(input: RequestInfo | URL, init: RequestInit = {}): RequestInit {
  const secret = adminSecret();
  if (!secret || typeof location === "undefined") return init;
  const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
  if (!(url.startsWith("/") || url.startsWith(location.origin))) return init;
  const headers = new Headers(init.headers);
  headers.set("X-Runyx-Admin", secret);
  return { ...init, headers };
}
