// Draws the animated pixel-art mascot (sprites generated from
// mascot/*.svg, see internal/mascot) as unicode half blocks: one
// terminal cell holds two vertical pixels, so the 16x20 sprite takes
// 16 columns by 10 rows -- the same trick the pairing QR code uses.
import type { Screen } from "../term/buffer.js";
import type { RGB } from "../term/color.js";
import { MASCOT_FRAMES, MASCOT_HEIGHT, MASCOT_PALETTE, MASCOT_WIDTH, type MascotFrame, type MascotState } from "./sprites.js";

export type { MascotState } from "./sprites.js";

export const MASCOT_COLS = MASCOT_WIDTH;
export const MASCOT_ROWS = Math.ceil(MASCOT_HEIGHT / 2);
/** How often a screen showing the mascot should redraw. */
export const MASCOT_TICK_MS = 100;

/** RUNYX_TUI_REDUCED_MOTION=1 freezes the mascot on its first frame. */
export function reducedMotionFromEnv(env: NodeJS.ProcessEnv = process.env): boolean {
  return env.RUNYX_TUI_REDUCED_MOTION === "1";
}

/** The frame of state's animation showing at nowMs (a looping cycle). */
export function mascotFrame(state: MascotState, nowMs: number, reducedMotion = false): MascotFrame {
  const frames = MASCOT_FRAMES[state];
  if (reducedMotion || frames.length === 1) return frames[0]!;
  const cycle = frames.reduce((sum, f) => sum + f.ms, 0);
  let t = ((Math.floor(nowMs) % cycle) + cycle) % cycle;
  for (const f of frames) {
    if (t < f.ms) return f;
    t -= f.ms;
  }
  return frames[frames.length - 1]!;
}

function pixel(frame: MascotFrame, x: number, y: number): RGB | null {
  const ch = frame.rows[y]?.[x];
  if (ch === undefined || ch === ".") return null;
  return MASCOT_PALETTE[parseInt(ch, 36)] ?? null;
}

/** Draws state's current frame with its top-left cell at (row, col). */
export function drawMascot(screen: Screen, row: number, col: number, state: MascotState, nowMs: number, background: RGB, reducedMotion = false): void {
  const frame = mascotFrame(state, nowMs, reducedMotion);
  for (let r = 0; r < MASCOT_ROWS; r++) {
    for (let c = 0; c < MASCOT_COLS; c++) {
      const top = pixel(frame, c, r * 2);
      const bottom = pixel(frame, c, r * 2 + 1);
      if (top && bottom) screen.setCluster(row + r, col + c, "▀", 1, { fg: top, bg: bottom });
      else if (top) screen.setCluster(row + r, col + c, "▀", 1, { fg: top, bg: background });
      else if (bottom) screen.setCluster(row + r, col + c, "▄", 1, { fg: bottom, bg: background });
      else screen.setCluster(row + r, col + c, " ", 1, { bg: background });
    }
  }
}

/** A short caption for each state, shown under the mascot. */
export const MASCOT_CAPTION: Readonly<Record<MascotState, string>> = {
  idle: "prêt",
  thinking: "réfléchit…",
  working: "écrit…",
  done: "terminé !",
  error: "oups",
  sleep: "zzz",
};
