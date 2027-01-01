import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "@/api/client";
import { cachedConfig, loadConfig, primeConfig, resetConfigCacheForTests, updateConfig } from "@/lib/config";

vi.mock("@/api/client", () => ({
  api: {
    getConfig: vi.fn(),
    setConfig: vi.fn(async () => undefined),
  },
}));

afterEach(() => {
  resetConfigCacheForTests();
  vi.clearAllMocks();
});

describe("updateConfig", () => {
  it("never overwrites the saved terminals when the config could not be loaded", async () => {
    vi.mocked(api.getConfig).mockRejectedValueOnce(new Error("backend not ready"));

    await updateConfig({ notifications: true }).catch(() => undefined);

    expect(api.setConfig).not.toHaveBeenCalledWith(expect.objectContaining({ terminals: { enabled: null, default: "" } }));
  });

  it("retries loading after a failed attempt", async () => {
    vi.mocked(api.getConfig)
      .mockRejectedValueOnce(new Error("backend not ready"))
      .mockResolvedValueOnce({ terminals: { enabled: ["kitty"], default: "kitty" }, notifications: false });

    await loadConfig().catch(() => undefined);
    await updateConfig({ notifications: true });

    expect(api.setConfig).toHaveBeenCalledWith({ terminals: { enabled: ["kitty"], default: "kitty" }, notifications: true });
  });

  it("serializes concurrent updateConfig writes so neither patch is lost or clobbered by rollback", async () => {
    primeConfig({ terminals: { enabled: null, default: "" }, notifications: false });
    let rejectFirst!: (err: Error) => void;
    vi.mocked(api.setConfig)
      .mockImplementationOnce(
        (() =>
          new Promise((_, reject) => {
            rejectFirst = reject;
          })) as unknown as typeof api.setConfig,
      )
      .mockResolvedValueOnce(undefined);

    const first = updateConfig({ notifications: true });
    const second = updateConfig({ terminals: { enabled: ["kitty"], default: "kitty" } });

    await vi.waitFor(() => expect(rejectFirst).toBeTypeOf("function"));
    rejectFirst(new Error("first failed"));
    await expect(first).rejects.toThrow("first failed");
    await expect(second).resolves.toEqual({
      terminals: { enabled: ["kitty"], default: "kitty" },
      notifications: false,
    });
    expect(cachedConfig()).toEqual({
      terminals: { enabled: ["kitty"], default: "kitty" },
      notifications: false,
    });
  });

  it("does not let a stale loadConfig overwrite a newer primeConfig call", async () => {
    let resolveLoad!: (cfg: { terminals: { enabled: string[] | null; default: string }; notifications: boolean }) => void;
    vi.mocked(api.getConfig).mockImplementationOnce(
      (() =>
        new Promise((resolve) => {
          resolveLoad = resolve;
        })) as unknown as typeof api.getConfig,
    );

    const loading = loadConfig();
    await vi.waitFor(() => expect(resolveLoad).toBeTypeOf("function"));
    primeConfig({ terminals: { enabled: ["alacritty"], default: "alacritty" }, notifications: true });
    resolveLoad({ terminals: { enabled: null, default: "" }, notifications: false });
    await loading;

    expect(cachedConfig()).toEqual({
      terminals: { enabled: ["alacritty"], default: "alacritty" },
      notifications: true,
    });
  });
});
