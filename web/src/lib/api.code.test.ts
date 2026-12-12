import { describe, expect, it } from "vitest";
import { sessionMascot, sessionMascotCaption, type CodeSession } from "./api";

const base: CodeSession = {
  id: "cs_1", title: "t", project: "", model: "m", status: "idle", pinned: false, origin: "pc",
  preview: "", version: 1, mascot: "idle", mascot_since: new Date(0).toISOString(),
};

describe("code session mascot", () => {
  it("shows done for 4 seconds, then idle", () => {
    const since = Date.parse("2026-12-11T10:00:00Z");
    const s = { ...base, mascot: "done" as const, mascot_since: new Date(since).toISOString() };
    expect(sessionMascot(s, since + 1000)).toBe("done");
    expect(sessionMascot(s, since + 5000)).toBe("idle");
  });
  it("passes through thinking, working and error; waiting is idle", () => {
    expect(sessionMascot({ ...base, mascot: "thinking" })).toBe("thinking");
    expect(sessionMascot({ ...base, mascot: "working" })).toBe("working");
    expect(sessionMascot({ ...base, mascot: "error" })).toBe("error");
    expect(sessionMascot({ ...base, mascot: "waiting" })).toBe("idle");
  });
  it("captions name the tool in use", () => {
    expect(sessionMascotCaption({ ...base, mascot: "working", mascot_tool: "read_file" })).toBe("Lit un fichier…");
    expect(sessionMascotCaption({ ...base, mascot: "waiting" })).toBe("Attend ta validation");
    expect(sessionMascotCaption(base)).toBe("");
  });
});

import { formatPrice } from "./api";

describe("formatPrice", () => {
  it("shows free, whole and decimal euro prices", () => {
    expect(formatPrice(0)).toBe("Gratuit");
    expect(formatPrice(1200)).toBe("12 €/mois");
    expect(formatPrice(999)).toBe("9,99 €/mois");
  });
});
