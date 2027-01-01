// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "@/api/client";
import { ToastProvider } from "@/components/Toaster";
import type { SandboxSummary } from "@/types";
import { SandboxesPage } from "./SandboxesPage";

afterEach(cleanup);

function sandbox(name: string, running: boolean): SandboxSummary {
  return {
    name,
    id: name,
    status: running ? "running" : "stopped",
    running,
    workspace: `/w/${name}`,
    mount_policy_denied: false,
    incomplete: false,
    profiles: [],
    run_args: "",
    connect: { run: `sbx run ${name}`, shell: `sbx exec ${name} bash` },
    cpu_percent: 0,
    memory_used_bytes: 0,
    memory_total_bytes: 0,
  };
}

const listSandboxes = vi.fn(async () => [
  sandbox("alpha", true),
  sandbox("bravo", false),
  sandbox("charlie", true),
]);

vi.mock("@/api/client", () => ({
  api: {
    listSandboxes: () => listSandboxes(),
    health: vi.fn(async () => ({
      socket: "/run/sandboxd.sock",
      sbx_binary: "/usr/bin/sbx",
      daemon_running: true,
      daemon_status: "running",
    })),
    startDaemon: vi.fn(),
    startSandbox: vi.fn(),
    stopSandbox: vi.fn(),
    deleteSandbox: vi.fn(),
    importSandboxes: vi.fn(async () => ({ results: [], created: 0, configured: 0, failed: 0 })),
    configStaleness: vi.fn(async () => ({ stale: false, changed: [] })),
    fsPickFile: vi.fn(async () => ({ path: "/work/project/sbxenv.yaml" })),
  },
}));

function LocationProbe() {
  const location = useLocation();
  return <output data-testid="location">{location.pathname + location.search}</output>;
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={["/sandboxes"]}>
        <ToastProvider>
          <SandboxesPage />
          <LocationProbe />
        </ToastProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

/** Reads the card names listed under each run-state section, in page order. */
function sectionNames(container: HTMLElement) {
  return Array.from(container.querySelectorAll("section")).map((section) => ({
    heading: section.querySelector("h2")?.textContent?.trim(),
    names: Array.from(section.querySelectorAll('[role="link"]')).map((card) =>
      card.getAttribute("aria-label")?.replace(/^Open | settings$/g, ""),
    ),
  }));
}

describe("sandboxes page", () => {
  it("groups the cards into a started and a stopped section", async () => {
    const { container } = renderPage();

    expect(await screen.findByText("Started")).toBeDefined();
    expect(sectionNames(container)).toEqual([
      { heading: "Started (2)", names: ["alpha", "charlie"] },
      { heading: "Stopped (1)", names: ["bravo"] },
    ]);
  });

  it("filters the cards by name, workspace or agent", async () => {
    const { container } = renderPage();
    await screen.findByText("Started");

    const input = screen.getByLabelText("Search sandboxes");
    fireEvent.change(input, { target: { value: "brav" } });
    expect(screen.queryByText("Started")).toBeNull();
    expect(sectionNames(container)).toEqual([{ heading: "Stopped (1)", names: ["bravo"] }]);

    fireEvent.change(input, { target: { value: "/w/charlie" } });
    expect(sectionNames(container)).toEqual([{ heading: "Started (1)", names: ["charlie"] }]);

    fireEvent.change(input, { target: { value: "nope" } });
    expect(screen.getByText(/No sandbox matches/)).toBeDefined();
  });

  it("leaves out a section that has no sandboxes", async () => {
    listSandboxes.mockResolvedValueOnce([sandbox("alpha", true)]);
    const { container } = renderPage();

    expect(await screen.findByText("Started")).toBeDefined();
    expect(sectionNames(container)).toEqual([{ heading: "Started (1)", names: ["alpha"] }]);
    expect(screen.queryByText("Stopped")).toBeNull();
  });

  it("drops the daemon banner after the daemon starts", async () => {
    vi.mocked(api.health)
      .mockResolvedValueOnce({
        ok: false,
        socket: "/run/sandboxd.sock",
        sbx_binary: "/usr/bin/sbx",
        daemon_running: false,
        daemon_status: "stopped",
      })
      .mockResolvedValue({
        ok: true,
        socket: "/run/sandboxd.sock",
        sbx_binary: "/usr/bin/sbx",
        daemon_running: true,
        daemon_status: "running",
      });
    renderPage();

    expect(await screen.findByText("sandboxd is not running.")).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Start sandboxd" }));

    await waitFor(() => expect(screen.queryByText("sandboxd is not running.")).toBeNull());
  });

  it("opens the sbxenv editor from New sandbox and Open sbxenv.yaml", async () => {
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: /New sandbox/ }));
    expect(screen.getByTestId("location").textContent).toBe("/sandboxes/new");

    fireEvent.click(screen.getByRole("button", { name: "Open sbxenv.yaml" }));
    await waitFor(() => expect(api.fsPickFile).toHaveBeenCalledWith(""));
    await waitFor(() =>
      expect(screen.getByTestId("location").textContent).toBe(
        "/sandboxes/new?path=%2Fwork%2Fproject%2Fsbxenv.yaml",
      ),
    );
  });

  it("imports existing daemon sandboxes and reports the outcomes", async () => {
    vi.mocked(api.importSandboxes).mockResolvedValueOnce({
      created: 1,
      configured: 1,
      failed: 0,
      results: [
        { name: "alpha", status: "created", incomplete: true },
        { name: "bravo", status: "already configured", incomplete: false },
      ],
    });
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "Import existing" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Import" }));

    expect(await within(dialog).findByText(/1 created/)).toBeDefined();
    expect(within(dialog).getByText("incomplete")).toBeDefined();
    expect(within(dialog).getByText("already configured")).toBeDefined();
    expect(vi.mocked(api.importSandboxes)).toHaveBeenCalledWith([]);
  });
});
