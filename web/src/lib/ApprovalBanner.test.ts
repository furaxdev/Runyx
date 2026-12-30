import { describe, expect, it } from "vitest";
import { kindLabel, sanitize } from "./ApprovalBanner.svelte";

describe("ApprovalBanner sanitize", () => {
  it("keeps plain text and newlines", () => {
    expect(sanitize("rm -rf build\nworkdir: /x")).toEqual({ text: "rm -rf build\nworkdir: /x", replaced: false });
  });

  it("replaces control, bidi and zero-width characters", () => {
    const { text, replaced } = sanitize("a‮b​c\u0007d﻿e⁦f\u009Bg\r");
    expect(replaced).toBe(true);
    expect(text).toBe("a⍰b⍰c⍰d⍰e⍰f⍰g⍰");
  });
});

describe("ApprovalBanner kindLabel", () => {
  it("names the dangerous kinds unmistakably", () => {
    expect(kindLabel("desktop_control")).toBe("CONTRÔLE TOTAL DU PC");
    expect(kindLabel("command")).toBe("COMMANDE SHELL");
    expect(kindLabel("push")).toBe("push");
  });
});
