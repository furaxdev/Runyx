import { describe, expect, test } from "bun:test";
import { Screen } from "../src/term/buffer.js";
import { drawMascot, mascotFrame, MASCOT_COLS, MASCOT_ROWS, reducedMotionFromEnv } from "../src/mascot/render.js";
import { MASCOT_FRAMES, MASCOT_PALETTE } from "../src/mascot/sprites.js";

describe("mascot", () => {
  test("every state has frames covering the 16x20 grid", () => {
    for (const [state, frames] of Object.entries(MASCOT_FRAMES)) {
      expect(frames.length).toBeGreaterThan(0);
      for (const f of frames) {
        expect(f.ms).toBeGreaterThan(0);
        expect(f.rows.length).toBe(20);
        for (const r of f.rows) {
          expect(r.length).toBe(16);
          for (const ch of r) if (ch !== ".") expect(MASCOT_PALETTE[parseInt(ch, 36)]).toBeDefined();
        }
      }
      expect(state).toBeTruthy();
    }
  });

  test("frames follow the animation timeline and loop", () => {
    const [first, second] = MASCOT_FRAMES.working;
    expect(mascotFrame("working", 0)).toBe(first!);
    expect(mascotFrame("working", first!.ms)).toBe(second!);
    expect(mascotFrame("working", first!.ms + second!.ms)).toBe(first!); // loops
    expect(mascotFrame("working", first!.ms, true)).toBe(first!); // reduced motion
  });

  test("reduced motion comes from the environment", () => {
    expect(reducedMotionFromEnv({ RUNYX_TUI_REDUCED_MOTION: "1" })).toBe(true);
    expect(reducedMotionFromEnv({})).toBe(false);
  });

  test("draws two pixels per cell with half blocks", () => {
    const screen = new Screen(MASCOT_COLS, MASCOT_ROWS);
    const bg = [1, 2, 3] as const;
    drawMascot(screen, 0, 0, "idle", 0, bg);
    const cells = [];
    for (let r = 0; r < MASCOT_ROWS; r++) for (let c = 0; c < MASCOT_COLS; c++) cells.push(screen.backAt(r, c)!);
    const blocks = cells.filter((c) => c.text === "▀" || c.text === "▄");
    expect(blocks.length).toBeGreaterThan(30);
    // Fully transparent cells keep the background.
    expect(cells.some((c) => c.text === " " && c.bg === bg)).toBe(true);
  });
});
