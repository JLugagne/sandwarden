// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ToastProvider } from "@/components/Toaster";
import { queryKeys } from "@/store/realtime";
import { RealtimeProvider } from "./RealtimeProvider";
import type { EventEnvelope } from "@/types";

let listener: ((event: EventEnvelope) => void) | null = null;

vi.mock("@/api/ws", () => ({
  RealtimeClient: class {
    onStatus(cb: (status: "online") => void) {
      cb("online");
      return () => undefined;
    }
    subscribe(cb: (event: EventEnvelope) => void) {
      listener = cb;
      return () => {
        listener = null;
      };
    }
    start() {}
    stop() {}
  },
}));

vi.mock("@/lib/config", () => ({
  loadConfig: vi.fn(async () => ({ terminals: { enabled: null, default: "" }, notifications: false })),
}));

vi.mock("@/lib/notifications", () => ({
  notifyDesktop: vi.fn(),
}));

afterEach(() => {
  cleanup();
  listener = null;
  window.location.hash = "";
  vi.clearAllMocks();
});

describe("RealtimeProvider blocked events", () => {
  it("shows a clickable Review traffic toast and invalidates traffic and policy queries", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    render(
      <QueryClientProvider client={queryClient}>
        <ToastProvider>
          <RealtimeProvider>
            <div>app</div>
          </RealtimeProvider>
        </ToastProvider>
      </QueryClientProvider>,
    );

    act(() => {
      listener?.({
        topic: "blocked",
        ts: "2027-01-01T00:00:00Z",
        data: { host: "evil.test", sandbox: "my box", proxy_type: "https", rule: "", count_since: 1, at: "" },
      });
    });

    expect(await screen.findByText("Blocked: evil.test")).toBeDefined();
    expect(screen.getByText("sandbox my box")).toBeDefined();
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: queryKeys.traffic });
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: queryKeys.policyRules });
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ["sandbox-policy"] });

    fireEvent.click(screen.getByRole("button", { name: "Review traffic" }));
    expect(window.location.hash).toBe("#/sandboxes/my%20box?tab=traffic");
  });
});
