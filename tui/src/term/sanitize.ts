// Untrusted text (model replies, daemon strings) must never carry raw
// terminal control sequences to the TTY: an ESC/OSC in a reply could
// rewrite the clipboard (OSC 52), retitle the window, etc.

const CONTROL_EXCEPT_NL_TAB = /[\x00-\x08\x0b-\x1f\x7f-\x9f]/g;
const ANY_CONTROL = /[\x00-\x1f\x7f-\x9f]/g;
const HAS_CONTROL = /[\x00-\x1f\x7f-\x9f]/;

/** Removes C0/C1 control characters, keeping "\n" and "\t". */
export function stripControlChars(s: string): string {
  return s.replace(CONTROL_EXCEPT_NL_TAB, "");
}

/** Text safe to place in a single screen cell: tabs become spaces, every other control is dropped. */
export function cellSafeText(s: string): string {
  return s.replace(/\t/g, " ").replace(ANY_CONTROL, "");
}

/** Returns the URL if it may be emitted inside an OSC 8 hyperlink (http/https, no control chars or spaces), else null. */
export function safeHyperlinkUrl(url: string): string | null {
  if (HAS_CONTROL.test(url) || /\s/.test(url)) return null;
  let parsed: URL;
  try {
    parsed = new URL(url);
  } catch {
    return null;
  }
  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return null;
  if (!parsed.hostname) return null;
  return url;
}

/** What to show next to a link's text so its real target is visible: the host for http(s), else the URL itself. */
export function linkTargetLabel(url: string): string {
  if (safeHyperlinkUrl(url)) return new URL(url).hostname;
  return cellSafeText(url);
}
