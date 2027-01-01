// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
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
