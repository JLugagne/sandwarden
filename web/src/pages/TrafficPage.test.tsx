// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "@/api/client";
import { ToastProvider } from "@/components/Toaster";
import { TrafficPage } from "./TrafficPage";

vi.mock("@/api/client", () => ({
  api: {
    listSandboxes: vi.fn(async () => [
      { name: "box", id: "box", status: "running", running: true, workspace: "/w", mount_policy_denied: false, profiles: [], run_args: "", connect: { run: "", shell: "" }, cpu_percent: 0, memory_used_bytes: 0, memory_total_bytes: 0 },
      { name: "box-2", id: "box-2", status: "running", running: true, workspace: "/w2", mount_policy_denied: false, profiles: [], run_args: "", connect: { run: "", shell: "" }, cpu_percent: 0, memory_used_bytes: 0, memory_total_bytes: 0 },
    ]),
    profiles: vi.fn(async () => []),
    traffic: vi.fn(async () => ({
      blocked_hosts: [
        { host: "pending.test", vm_name: "box", proxy_type: "https", rule: "default-deny", last_seen: "", since: "", count_since: 1 },
        { host: "other-pending.test", vm_name: "box-2", proxy_type: "https", rule: "default-deny", last_seen: "", since: "", count_since: 1 },
      ],
      allowed_hosts: [],
    })),
    policyRules: vi.fn(async () => [
      {
        id: "deny-box",
        name: "",
        policy_id: "",
        scope: "local",
        applies_to: "box",
        sandbox_id: "box",
        resource_type: "domain",
        decision: "deny",
        resources: ["box-only.test"],
        origin: "user",
        status: "",
        editable: true,
      },
      {
        id: "deny-box-2",
        name: "",
        policy_id: "",
        scope: "local",
        applies_to: "box-2",
        sandbox_id: "box-2",
        resource_type: "domain",
        decision: "deny",
        resources: ["other-only.test"],
        origin: "user",
        status: "",
        editable: true,
      },
    ]),
    policyAction: vi.fn(async () => ({ results: [{ action: "allow" }] })),
    addRules: vi.fn(async () => undefined),
  },
}));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("TrafficPage", () => {
  it("matches all-sandbox pending counts to the per-sandbox views", async () => {
    vi.mocked(api.listSandboxes).mockResolvedValueOnce([
      { name: "box", id: "sbx-1", status: "running", running: true, workspace: "/w", mount_policy_denied: false, profiles: [], run_args: "", connect: { run: "", shell: "" }, cpu_percent: 0, memory_used_bytes: 0, memory_total_bytes: 0 },
    ]);
    vi.mocked(api.traffic).mockResolvedValueOnce({
      blocked_hosts: [
        { host: "by-id.test", vm_name: "sbx-1", proxy_type: "https", rule: "default-deny", last_seen: "", since: "", count_since: 1 },
        { host: "orphan.test", vm_name: "", proxy_type: "https", rule: "default-deny", last_seen: "", since: "", count_since: 1 },
      ],
      allowed_hosts: [],
    });
    vi.mocked(api.policyRules).mockResolvedValueOnce([]);
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter>
          <ToastProvider>
            <TrafficPage />
          </ToastProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(await screen.findByText("by-id.test")).toBeDefined();
    expect(screen.queryByText("orphan.test")).toBeNull();
    expect(within(screen.getByRole("tab", { name: /Review/ })).getByText("1")).toBeDefined();

    fireEvent.change(screen.getByRole("combobox", { name: "Sandbox" }), { target: { value: "box" } });
    await waitFor(() => expect(within(screen.getByRole("tab", { name: /Review/ })).getByText("1")).toBeDefined());
  });

  it("removes rules even when the daemon does not mark them editable", async () => {
    vi.mocked(api.policyRules).mockResolvedValueOnce([
      {
        id: "legacy-allow-all",
        name: "",
        policy_id: "",
        scope: "global",
        applies_to: "all",
        resource_type: "domain",
        decision: "allow",
        resources: ["**"],
        origin: "local",
        status: "active",
        editable: false,
      },
    ]);
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={["/traffic?view=rules"]}>
          <ToastProvider>
            <TrafficPage />
          </ToastProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    fireEvent.click(await screen.findByRole("button", { name: "Remove" }));
    await waitFor(() =>
      expect(api.policyAction).toHaveBeenCalledWith({ action: "remove-id", id: "legacy-allow-all", sandbox_id: undefined }),
    );
  });

  it("scopes synthetic deny rules and pending count when filtering by sandbox", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter>
          <ToastProvider>
            <TrafficPage />
          </ToastProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(await screen.findByText("box-only.test")).toBeDefined();
    expect(screen.getByText("other-only.test")).toBeDefined();
    expect(within(screen.getByRole("tab", { name: /Review/ })).getByText("2")).toBeDefined();

    fireEvent.change(screen.getByRole("combobox", { name: "Sandbox" }), { target: { value: "box" } });

    await waitFor(() => {
      expect(screen.queryByText("other-only.test")).toBeNull();
    });
    expect(screen.getByText("box-only.test")).toBeDefined();
    expect(within(screen.getByRole("tab", { name: /Review/ })).getByText("1")).toBeDefined();
  });
});
