import { describe, expect, test } from "bun:test";
import { cellSafeText, linkTargetLabel, safeHyperlinkUrl, stripControlChars } from "../src/term/sanitize.js";
import { hyperlink } from "../src/term/ansi.js";
import { Screen } from "../src/term/buffer.js";
import { parseBlocks } from "../src/markdown/block.js";
import { parseInline, inlineToPlainText } from "../src/markdown/inline.js";
import { renderMarkdown } from "../src/markdown/render.js";

const OSC52 = "\x1b]52;c;aGFja2Vk\x07";

function render(src: string, width = 80) {
  return renderMarkdown(parseBlocks(src), { width, italicSupported: true });
}

describe("control character sanitizing", () => {
  test("stripControlChars drops C0/C1 but keeps newline and tab", () => {
    expect(stripControlChars(`a${OSC52}b\n\tc\x9b31m\x7f`)).toBe("a]52;c;aGFja2Vkb\n\tc31m");
  });

  test("cellSafeText drops every control and turns tabs into spaces", () => {
    expect(cellSafeText("a\tb\nc\x1bd")).toBe("a bcd");
  });

  test("Screen never emits a raw ESC/BEL from written text", () => {
    const s = new Screen(40, 1);
    s.clear();
    s.writeText(0, 0, `hi${OSC52}there`);
    s.setCluster(0, 30, "\x1b", 1, {});
    const out = s.diff("truecolor", false);
    expect(out).not.toContain("\x07");
    expect(out).not.toContain("\x1b]52");
    expect(out).toContain("there");
  });

  test("model text reaching the renderer carries no control characters", () => {
    const lines = render(`hello ${OSC52} world\r\n\x1b[2Jnext`);
    for (const l of lines) {
      expect(/[\x00-\x08\x0b-\x1f\x7f-\x9f]/.test(l.plainText)).toBe(false);
      for (const sp of l.spans) expect(/[\x00-\x08\x0b-\x1f\x7f-\x9f]/.test(sp.text)).toBe(false);
    }
  });
});

describe("hyperlinks", () => {
  test("only http/https URLs without controls or spaces are hyperlinkable", () => {
    expect(safeHyperlinkUrl("https://example.com/a?b=c")).toBe("https://example.com/a?b=c");
    expect(safeHyperlinkUrl("http://example.com")).toBe("http://example.com");
    expect(safeHyperlinkUrl("javascript:alert(1)")).toBeNull();
    expect(safeHyperlinkUrl("file:///etc/passwd")).toBeNull();
    expect(safeHyperlinkUrl(`https://example.com/${OSC52}`)).toBeNull();
    expect(safeHyperlinkUrl("https://example.com/\x9c")).toBeNull();
    expect(safeHyperlinkUrl("not a url")).toBeNull();
  });

  test("hyperlink() omits the OSC 8 opener for unsafe URLs", () => {
    expect(hyperlink(`https://x.test/\x1b\\${OSC52}`, "l1").start).toBe("");
    expect(hyperlink("https://x.test", "l1").start).toBe("\x1b]8;id=l1;https://x.test\x1b\\");
    expect(hyperlink("https://x.test", "a;b\x1b").start).toBe("\x1b]8;id=ab;https://x.test\x1b\\");
  });

  test("link regex does not accept control characters in the URL", () => {
    const nodes = parseInline(`[click](https://x.test/\x1b]52;c;aGk=\x07)`);
    expect(nodes.some((n) => n.kind === "link")).toBe(false);
  });

  test("link text is followed by its real domain", () => {
    const lines = render("see [your bank](https://evil.example/login)");
    expect(lines[0]!.plainText).toBe("see your bank (evil.example)");
    const linked = lines[0]!.spans.find((s) => s.linkUrl);
    expect(linked?.text).toBe("your bank");
    expect(linked?.linkUrl).toBe("https://evil.example/login");
  });

  test("non-http links are shown with their target and not hyperlinked", () => {
    const lines = render("[open](javascript:alert(1))");
    expect(lines[0]!.spans.some((s) => s.linkUrl)).toBe(false);
    expect(lines[0]!.plainText).toContain("(javascript:alert(1");
  });

  test("no suffix when the link text is the URL itself", () => {
    expect(inlineToPlainText(parseInline("[https://x.test](https://x.test)"))).toBe("https://x.test");
    expect(linkTargetLabel("https://sub.x.test:8080/p")).toBe("sub.x.test");
  });
});
