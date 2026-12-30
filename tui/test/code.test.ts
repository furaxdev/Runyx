import { afterEach, describe, expect, test } from "bun:test";
import { RunyxClient } from "../src/api/client.js";
import type { CodeSession } from "../src/api/types.js";
import { pendingApproval, sessionCaption, sessionMascot, transcript } from "../src/code/model.js";

function session(over: Partial<CodeSession> = {}): CodeSession {
  return {
    id: "cs_1",
    title: "t",
    project: "p",
    model: "m",
    status: "idle",
    pinned: false,
    origin: "pc",
    preview: "",
    version: 1,
    mascot: "idle",
    mascot_since: new Date(0).toISOString(),
    ...over,
  };
}

describe("Code screen model", () => {
  test("the mascot follows the daemon's state; done lasts 4 s", () => {
    const at = Date.parse("2026-01-01T00:00:00Z");
    expect(sessionMascot(session({ mascot: "thinking" }), at)).toBe("thinking");
    expect(sessionMascot(session({ mascot: "working", mascot_tool: "read_file" }), at)).toBe("working");
    expect(sessionMascot(session({ mascot: "waiting" }), at)).toBe("idle");
    expect(sessionMascot(session({ mascot: "done", mascot_since: "2026-01-01T00:00:00Z" }), at + 3000)).toBe("done");
    expect(sessionMascot(session({ mascot: "done", mascot_since: "2026-01-01T00:00:00Z" }), at + 5000)).toBe("idle");
    expect(sessionMascot(session({ mascot: "error" }), at)).toBe("error");
  });

  test("captions name the tool at work and the wait", () => {
    expect(sessionCaption(session({ mascot: "working", mascot_tool: "run_command" }))).toBe("Lance une commande…");
    expect(sessionCaption(session({ mascot: "working", mascot_tool: "other" }))).toBe("Travaille…");
    expect(sessionCaption(session({ mascot: "waiting" }))).toContain("validation");
    expect(sessionCaption(session())).toBe("");
  });

  test("the pending approval is the undecided one", () => {
    const s = session({
      events: [
        { seq: 1, kind: "approval", text: "a", approval_id: "old", decision: "allowed" },
        { seq: 2, kind: "approval", text: "b", approval_id: "new", detail: "x\ny", needs_pc: true },
      ],
    });
    expect(pendingApproval(s)?.approval_id).toBe("new");
    expect(pendingApproval(session({ events: [{ seq: 1, kind: "approval", text: "a", decision: "denied" }] }))).toBeUndefined();
    const lines = transcript(s).map((l) => l.text);
    expect(lines).toContain("    y");
    expect(lines.some((l) => l.includes("seul le PC"))).toBe(true);
  });
});

const originalFetch = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = originalFetch;
});

describe("RunyxClient Code API", () => {
  test("long-polls with the known version and posts decisions", async () => {
    const calls: { url: string; method: string; body: string | undefined }[] = [];
    globalThis.fetch = (async (url: string, init?: RequestInit) => {
      calls.push({ url, method: init?.method ?? "GET", body: init?.body as string | undefined });
      return new Response(JSON.stringify(session({ version: 8 })), { status: 200 });
    }) as unknown as typeof fetch;
    const c = new RunyxClient("http://127.0.0.1:11535");
    expect((await c.codeSession("cs_1", 7)).version).toBe(8);
    await c.codeDecide("cs_1", "ap 1", true);
    expect(calls[0]!.url).toBe("http://127.0.0.1:11535/api/runyx/code/sessions/cs_1?wait=1&version=7");
    expect(calls[1]!.url).toBe("http://127.0.0.1:11535/api/runyx/code/sessions/cs_1/approvals/ap%201");
    expect(JSON.parse(calls[1]!.body!)).toEqual({ allow: true });
  });

  test("surfaces the daemon's refusal", async () => {
    globalThis.fetch = (async () => new Response('{"error":"nope"}', { status: 403 })) as unknown as typeof fetch;
    await expect(new RunyxClient("http://127.0.0.1:11535").codeStop("cs_1")).rejects.toThrow("nope");
  });
});
