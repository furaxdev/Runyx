import { afterEach, describe, expect, it, vi } from "vitest";
import { withAdmin } from "./admin";

describe("withAdmin", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("adds the header only for same-origin requests", () => {
    const store = new Map([["runyx.admin", "a".repeat(64)]]);
    vi.stubGlobal("sessionStorage", { getItem: (k: string) => store.get(k) ?? null, setItem: () => {} });
    vi.stubGlobal("location", { origin: "http://127.0.0.1:11535" });

    const same = new Headers(withAdmin("/api/runyx/approvals").headers);
    expect(same.get("X-Runyx-Admin")).toBe("a".repeat(64));

    const other = new Headers(withAdmin("https://evil.example/x").headers);
    expect(other.get("X-Runyx-Admin")).toBeNull();
  });

  it("adds nothing without a secret", () => {
    vi.stubGlobal("sessionStorage", { getItem: () => null, setItem: () => {} });
    vi.stubGlobal("location", { origin: "http://127.0.0.1:11535" });
    expect(new Headers(withAdmin("/api/tags").headers).get("X-Runyx-Admin")).toBeNull();
  });
});
