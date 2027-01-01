// @vitest-environment jsdom
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { Browser } from "@wailsio/runtime";
import { installLinkGuard } from "./links";

vi.mock("@wailsio/runtime", () => ({
  Browser: {
    OpenURL: vi.fn(async () => undefined),
  },
}));

describe("installLinkGuard", () => {
  let nativeOpen: typeof window.open;
  let spyOpen: ReturnType<typeof vi.fn>;

  beforeAll(() => {
    nativeOpen = window.open;
    spyOpen = vi.fn(() => null);
    window.open = spyOpen as unknown as typeof window.open;
    installLinkGuard();
  });

  afterAll(() => {
    window.open = nativeOpen;
  });

  beforeEach(() => {
    vi.clearAllMocks();
    document.body.innerHTML = "";
  });

  it("blocks dangerous schemes including whitespace/control-char obfuscation on click", () => {
    for (const href of [
      "javascript:alert(1)",
      "  JAVASCRIPT:alert(1)",
      "java\tscript:alert(1)",
      "java\nscript:alert(1)",
      "\u0001javascript:alert(1)",
      "data:text/html,<script>alert(1)</script>",
      "da\tta:text/html,hi",
      "vb\rscript:msgbox(1)",
    ]) {
      const a = document.createElement("a");
      a.setAttribute("href", href);
      document.body.appendChild(a);
      const event = new MouseEvent("click", { bubbles: true, cancelable: true, button: 0 });
      a.dispatchEvent(event);
      expect(event.defaultPrevented, `expected click to be blocked for ${JSON.stringify(href)}`).toBe(true);
      expect(Browser.OpenURL).not.toHaveBeenCalled();
    }
  });

  it("blocks dangerous schemes including whitespace/control-char obfuscation in window.open", () => {
    for (const href of [
      "javascript:alert(1)",
      "java\tscript:alert(1)",
      "\u0000data:text/html,hi",
      "vb\nscript:msgbox(1)",
    ]) {
      const result = window.open(href);
      expect(result, `expected window.open to return null for ${JSON.stringify(href)}`).toBeNull();
      expect(spyOpen).not.toHaveBeenCalled();
      expect(Browser.OpenURL).not.toHaveBeenCalled();
    }
  });

  it("opens external http(s) links in the OS browser", () => {
    const a = document.createElement("a");
    a.setAttribute("href", "https://example.com/docs");
    document.body.appendChild(a);
    const event = new MouseEvent("click", { bubbles: true, cancelable: true, button: 0 });
    a.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(true);
    expect(Browser.OpenURL).toHaveBeenCalledWith("https://example.com/docs");
  });
});
