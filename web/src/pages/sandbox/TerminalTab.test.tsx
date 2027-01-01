// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "@/api/client";
import { ToastProvider } from "@/components/Toaster";
import { TerminalTab } from "./TerminalTab";

vi.mock("@/api/client", () => ({
  api: {
    exec: vi.fn(async () => ({ job_id: "job-1" })),
    cancelJob: vi.fn(async () => undefined),
  },
}));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("TerminalTab", () => {
  it("guards run() while a previous exec call is still starting", async () => {
    let resolveExec!: () => void;
    vi.mocked(api.exec).mockImplementationOnce(
      (() =>
        new Promise((resolve) => {
          resolveExec = () => resolve({ job_id: "job-1" });
        })) as unknown as typeof api.exec,
    );

    render(
      <ToastProvider>
        <TerminalTab name="alpha" running />
      </ToastProvider>,
    );

    const input = screen.getByPlaceholderText("ls -la");
    fireEvent.change(input, { target: { value: "echo hi" } });
    fireEvent.keyDown(input, { key: "Enter" });
    fireEvent.keyDown(input, { key: "Enter" });

    expect(api.exec).toHaveBeenCalledTimes(1);
    resolveExec();
    await waitFor(() => expect(api.exec).toHaveBeenCalledTimes(1));
  });

  it("marks the job as error instead of leaving it running when exec fails to start", async () => {
    vi.mocked(api.exec).mockRejectedValueOnce(new Error("daemon down"));

    render(
      <ToastProvider>
        <TerminalTab name="alpha" running />
      </ToastProvider>,
    );

    const input = screen.getByPlaceholderText("ls -la");
    fireEvent.change(input, { target: { value: "ls" } });
    fireEvent.click(screen.getByRole("button", { name: "Run" }));

    expect(await screen.findByText(/Command failed to start/)).toBeDefined();
    expect(screen.getByText(/error: daemon down/)).toBeDefined();
    expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull();
  });
});
