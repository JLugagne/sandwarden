// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "@/api/client";
import { ToastProvider } from "@/components/Toaster";
import { jobHub } from "@/store/jobs";
import type { KitItemView } from "@/types";
import { CreateSandboxDialog, firstSecretEnvEntry, secretValueReason } from "./CreateSandboxDialog";

afterEach(cleanup);

const agentKitRef = "git+https://github.com/acme/kits#dir=go-agent";
const linterKitRef = "git+https://github.com/acme/kits#dir=go-linter";
const formatterKitRef = "git+https://github.com/acme/kits#dir=go-formatter";

const kitItem = (overrides: Partial<KitItemView>): KitItemView => ({
  store: "acme/kits",
  store_name: "acme/kits",
  kind: "mixin",
  name: "kit",
  display_name: "",
  description: "",
  version: "",
  image: "",
  requires_agent: "",
  rel_path: "",
  ref: "",
  spec: { schemaVersion: "1", kind: "mixin", name: "kit" },
  ...overrides,
});

const kitItems: KitItemView[] = [
  kitItem({ kind: "sandbox", name: "go-agent", display_name: "Go Agent Kit", ref: agentKitRef }),
  kitItem({ kind: "mixin", name: "go-linter", display_name: "Go Linter", ref: linterKitRef }),
  kitItem({ kind: "mixin", name: "go-formatter", display_name: "Go Formatter", ref: formatterKitRef }),
];

vi.mock("@/api/client", () => ({
  api: {
    templates: vi.fn(async () => []),
    kitItems: vi.fn(async () => []),
    fsPick: vi.fn(async () => ({ path: "/picked/folder" })),
    inspectWorkspaceSbxenv: vi.fn(async (folder: string) => ({
      folder,
      path: `${folder}/sbxenv.yaml`,
      exists: false,
    })),
    createSandbox: vi.fn(async () => ({ job_id: "job-1" })),
    sbxCompatibility: vi.fn(async () => ({ version: "v0.54.0", known: true, features: [] })),
  },
}));

function renderDialog(onClose: () => void = () => {}, initialTemplate?: string) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>
        <ToastProvider>
          <CreateSandboxDialog open onClose={onClose} initialTemplate={initialTemplate} />
        </ToastProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const localTemplates = [
  {
    id: "tpl-1",
    repository: "docker.io/docker/sandbox-templates",
    tag: "opencode-docker",
    flavor: "opencode-docker",
    created_at: "2026-09-15T22:07:00Z",
    size: 1839288240,
  },
];

describe("new sandbox dialog", () => {
  it("splits the options across tabs instead of one long form", async () => {
    renderDialog();

    for (const label of ["General", "Resources", "Network", "Options"]) {
      expect(screen.getByRole("tab", { name: new RegExp(label) })).toBeDefined();
    }
    expect(screen.getByLabelText(/^Agent/)).toBeDefined();
    expect(screen.getByLabelText(/^Name \(optional\)/)).toBeDefined();
    expect(screen.getByLabelText(/^Template \(optional\)/)).toBeDefined();
    expect(screen.getByLabelText(/^Policy profile \(optional\)/)).toBeDefined();
    expect(screen.getByPlaceholderText("/absolute/host/path")).toBeDefined();
    expect(screen.getByLabelText(/^Kit mixins/)).toBeDefined();

    fireEvent.click(screen.getByRole("tab", { name: /Resources/ }));
    expect(screen.getByLabelText(/^CPUs/)).toBeDefined();
    expect(screen.getByLabelText(/^Memory/)).toBeDefined();

    fireEvent.click(screen.getByRole("tab", { name: /Network/ }));
    expect(screen.getByLabelText(/^Network policy/)).toBeDefined();
    expect(screen.getByLabelText(/^Published ports/)).toBeDefined();
    expect(screen.getByLabelText(/^Denied network/)).toBeDefined();

    fireEvent.click(screen.getByRole("tab", { name: /Options/ }));
    expect(screen.getByLabelText(/^Environment/)).toBeDefined();
    expect(screen.getByText("Attach shared caches")).toBeDefined();
  });

  it("lists the local templates as base images and fills the field when one is picked", async () => {
    vi.mocked(api.templates).mockResolvedValue(localTemplates);
    renderDialog();

    const pick = await screen.findByRole("button", {
      name: "docker.io/docker/sandbox-templates:opencode-docker",
    });
    fireEvent.click(pick);

    expect((screen.getByLabelText(/^Template \(optional\)/) as HTMLInputElement).value).toBe(
      "docker.io/docker/sandbox-templates:opencode-docker",
    );
  });

  it("starts with the base image handed by the caller", () => {
    renderDialog(undefined, "myimage:v1");

    expect((screen.getByLabelText(/^Template \(optional\)/) as HTMLInputElement).value).toBe("myimage:v1");
  });

  it("offers the sandbox kits of the repositories as agents", async () => {
    vi.mocked(api.kitItems).mockResolvedValue(kitItems);
    renderDialog();

    fireEvent.click(await screen.findByLabelText(/^Agent/));
    fireEvent.click(await screen.findByRole("option", { name: /Go Agent Kit/ }));

    expect(screen.getByLabelText(/^Agent/).textContent).toContain("Go Agent Kit");

    fireEvent.click(screen.getByRole("button", { name: "Create" }));

    await waitFor(() => {
      expect(api.createSandbox).toHaveBeenCalledWith(expect.objectContaining({ agent: agentKitRef }));
    });
  });

  it("selects more than one kit mixin from the repositories", async () => {
    vi.mocked(api.kitItems).mockResolvedValue(kitItems);
    renderDialog();

    fireEvent.click(await screen.findByLabelText("Go Linter"));
    fireEvent.click(screen.getByLabelText("Go Formatter"));

    // Toggling off removes the reference again.
    fireEvent.click(screen.getByLabelText("Go Linter"));
    expect(screen.getByText(/1 selected/)).toBeDefined();
    fireEvent.click(screen.getByLabelText("Go Linter"));

    fireEvent.click(screen.getByRole("button", { name: "Create" }));

    await waitFor(() => {
      expect(api.createSandbox).toHaveBeenCalledWith(
        expect.objectContaining({ kits: [formatterKitRef, linterKitRef] }),
      );
    });
  });

  it("submits values collected from every tab and streams in the progress tab", async () => {
    renderDialog();

    fireEvent.change(screen.getByLabelText(/^Name \(optional\)/), { target: { value: "my-sandbox" } });
    fireEvent.change(screen.getByPlaceholderText("/absolute/host/path"), { target: { value: "/host/project" } });

    fireEvent.click(screen.getByRole("tab", { name: /Resources/ }));
    fireEvent.change(screen.getByLabelText(/^CPUs/), { target: { value: "4" } });

    fireEvent.click(screen.getByRole("tab", { name: /Network/ }));
    fireEvent.change(screen.getByLabelText(/^Network policy/), { target: { value: "closed" } });
    fireEvent.change(screen.getByLabelText(/^Published ports/), { target: { value: "8080:80" } });

    fireEvent.click(screen.getByRole("tab", { name: /Options/ }));
    fireEvent.change(screen.getByLabelText(/^Environment/), { target: { value: "NODE_ENV=development" } });

    fireEvent.click(screen.getByRole("button", { name: "Create" }));

    await waitFor(() => {
      expect(api.createSandbox).toHaveBeenCalledWith(
        expect.objectContaining({
          agent: "claude",
          name: "my-sandbox",
          workspaces: [{ path: "/host/project", read_only: false }],
          cpus: 4,
          publish: ["8080:80"],
          env: ["NODE_ENV=development"],
          network_policy: "closed",
          attach_caches: true,
        }),
      );
    });

    const progress = await screen.findByRole("tab", { name: /Progress/ });
    expect(progress.getAttribute("aria-selected")).toBe("true");
    expect(screen.getByText("Waiting for output…")).toBeDefined();
  });

  it("replaces Create with Close after a successful creation so no duplicate can be started", async () => {
    const onClose = vi.fn();
    renderDialog(onClose);

    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await waitFor(() => expect(api.createSandbox).toHaveBeenCalled());
    const jobId = vi.mocked(api.createSandbox).mock.calls.at(-1)?.[0].job_id ?? "";
    act(() => jobHub.dispatch(jobId, { kind: "done" }));

    const footerClose = (await screen.findAllByRole("button", { name: "Close" })).find(
      (button) => button.textContent === "Close",
    );
    expect(footerClose).toBeDefined();
    expect(screen.queryByRole("button", { name: "Create" })).toBeNull();

    fireEvent.click(footerClose!);
    expect(onClose).toHaveBeenCalled();
  });

  it("adds and removes workspace rows from General", () => {
    renderDialog();

    fireEvent.click(screen.getByRole("button", { name: /Add workspace/ }));
    expect(screen.getAllByPlaceholderText("/absolute/host/path")).toHaveLength(2);

    fireEvent.click(screen.getAllByTitle("Remove workspace")[1]);
    expect(screen.getAllByPlaceholderText("/absolute/host/path")).toHaveLength(1);
  });

  it("keeps bare KEY env entries submittable and warns that values are written in clear", async () => {
    vi.mocked(api.createSandbox).mockClear();
    renderDialog();

    fireEvent.click(screen.getByRole("tab", { name: /Options/ }));
    expect(screen.getByText(/written in clear/)).toBeDefined();

    fireEvent.change(screen.getByLabelText(/^Environment/), { target: { value: "ANTHROPIC_API_KEY" } });
    const create = screen.getByRole("button", { name: "Create" });
    expect(create.hasAttribute("disabled")).toBe(false);

    fireEvent.click(create);
    await waitFor(() => {
      expect(api.createSandbox).toHaveBeenCalledWith(expect.objectContaining({ env: ["ANTHROPIC_API_KEY"] }));
    });
  });

  it("refuses to submit an env value that looks like a secret", async () => {
    vi.mocked(api.createSandbox).mockClear();
    renderDialog();

    fireEvent.click(screen.getByRole("tab", { name: /Options/ }));
    fireEvent.change(screen.getByLabelText(/^Environment/), {
      target: { value: "ANTHROPIC_API_KEY=sk-ant-api03-AAAABBBBCCCCDDDDEEEEFFFFGGGGHHHH" },
    });

    expect(await screen.findByText(/ANTHROPIC_API_KEY looks like a secret/)).toBeDefined();
    const create = screen.getByRole("button", { name: "Create" });
    expect(create.hasAttribute("disabled")).toBe(true);
    fireEvent.click(create);
    expect(api.createSandbox).not.toHaveBeenCalled();
  });

  it("collects the advanced create options", async () => {
    vi.mocked(api.createSandbox).mockClear();
    renderDialog();

    fireEvent.click(screen.getByRole("tab", { name: /Advanced/ }));
    fireEvent.change(screen.getByLabelText(/^Environment files/), { target: { value: "/tmp/api.env" } });
    fireEvent.change(screen.getByLabelText(/^Skills mode/), { target: { value: "readonly" } });
    fireEvent.change(screen.getByLabelText(/^Static MCP servers/), {
      target: { value: "notion, atlassian" },
    });

    fireEvent.click(screen.getByRole("button", { name: /Add argument/ }));
    fireEvent.change(screen.getByLabelText("Kit argument 1 name"), { target: { value: "repo" } });
    fireEvent.change(screen.getByLabelText("Kit argument 1 value"), { target: { value: "acme/app" } });

    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await waitFor(() => {
      expect(api.createSandbox).toHaveBeenCalledWith(
        expect.objectContaining({
          kit_args: ["repo=acme/app"],
          env_files: ["/tmp/api.env"],
          skills_mode: "readonly",
          static_mcp: ["notion", "atlassian"],
        }),
      );
    });
  });

  it("pre-fills the arguments a selected kit declares and marks required ones", async () => {
    vi.mocked(api.kitItems).mockResolvedValue([
      kitItem({
        kind: "mixin",
        name: "postgres",
        display_name: "Postgres",
        ref: "git+https://github.com/acme/kits#dir=postgres",
        spec: {
          schemaVersion: "1",
          kind: "mixin",
          name: "postgres",
          arguments: {
            repo: { required: true, description: "Repository to sync" },
            version: { default: "1.0" },
          },
        },
      }),
    ]);
    renderDialog();

    fireEvent.click(await screen.findByLabelText("Postgres"));
    fireEvent.click(screen.getByRole("tab", { name: /Advanced/ }));

    expect(await screen.findByDisplayValue("postgres.repo")).toBeDefined();
    expect(screen.getByDisplayValue("1.0")).toBeDefined();
    expect(screen.getByText("required")).toBeDefined();
    expect(screen.getByText("Repository to sync")).toBeDefined();
  });

  const argumentKit = kitItem({
    kind: "mixin",
    name: "postgres",
    display_name: "Postgres",
    ref: "git+https://github.com/acme/kits#dir=postgres",
    spec: {
      schemaVersion: "1",
      kind: "mixin",
      name: "postgres",
      arguments: {
        repo: { required: true, description: "Repository to sync" },
        version: { default: "1.0" },
      },
    },
  });

  it("submits only kit arguments the user actually filled or changed", async () => {
    vi.mocked(api.kitItems).mockResolvedValue([argumentKit]);
    vi.mocked(api.createSandbox).mockClear();
    renderDialog();

    fireEvent.click(await screen.findByLabelText("Postgres"));
    fireEvent.click(screen.getByRole("tab", { name: /Advanced/ }));

    // The required argument starts empty and the optional one at its default.
    fireEvent.change(screen.getByLabelText("Kit argument 1 value"), { target: { value: "acme/app" } });

    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await waitFor(() => {
      expect(api.createSandbox).toHaveBeenCalledWith(
        expect.objectContaining({ kit_args: ["postgres.repo=acme/app"] }),
      );
    });
  });

  it("blocks create while a required kit argument is empty", async () => {
    vi.mocked(api.kitItems).mockResolvedValue([argumentKit]);
    renderDialog();

    fireEvent.click(await screen.findByLabelText("Postgres"));
    fireEvent.click(screen.getByRole("tab", { name: /Advanced/ }));

    expect(await screen.findByText(/Fill the required kit argument/)).toBeDefined();
    expect((screen.getByRole("button", { name: "Create" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("drops a manually added kit argument left without a value", async () => {
    vi.mocked(api.createSandbox).mockClear();
    renderDialog();

    fireEvent.click(screen.getByRole("tab", { name: /Advanced/ }));
    fireEvent.click(screen.getByRole("button", { name: /Add argument/ }));
    fireEvent.change(screen.getByLabelText("Kit argument 1 name"), { target: { value: "repo" } });

    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await waitFor(() => expect(api.createSandbox).toHaveBeenCalled());
    const payload = vi.mocked(api.createSandbox).mock.calls.at(-1)?.[0];
    expect(payload?.kit_args).toEqual([]);
  });

  it("omits create fields whose features the installed sbx does not support", async () => {
    vi.mocked(api.sbxCompatibility).mockResolvedValueOnce({
      version: "v0.40.0",
      client_version: "v0.40.0",
      daemon_version: "v0.40.0",
      known: true,
      daemon_restart_required: false,
      features: [
        { id: "create.workspaces", label: "workspace mount target", min_version: "v0.40.0", supported: true },
        { id: "create.kitArgs", label: "kit arguments", min_version: "v0.99.0", supported: false },
        { id: "create.envFiles", label: "environment files", min_version: "v0.99.0", supported: false },
        { id: "create.skills", label: "skills mode", min_version: "v0.99.0", supported: false },
        { id: "create.staticMcp", label: "static MCP servers", min_version: "v0.99.0", supported: false },
      ],
    });
    vi.mocked(api.kitItems).mockResolvedValue([argumentKit]);
    vi.mocked(api.createSandbox).mockClear();
    renderDialog();

    fireEvent.click(await screen.findByLabelText("Postgres"));
    fireEvent.click(await screen.findByRole("button", { name: "Create" }));

    await waitFor(() => expect(api.createSandbox).toHaveBeenCalled());
    const payload = vi.mocked(api.createSandbox).mock.calls.at(-1)?.[0];
    expect(payload?.kit_args).toBeUndefined();
    expect(payload?.env_files).toBeUndefined();
    expect(payload?.skills_mode).toBeUndefined();
    expect(payload?.static_mcp).toBeUndefined();
  });

  it("lays out the workspace host path as the flexible field before the container target", () => {
    renderDialog();

    const host = screen.getByLabelText("Host path");
    const target = screen.getByLabelText("Container target");
    expect(host.getAttribute("placeholder")).toBe("/absolute/host/path");
    expect(target.getAttribute("placeholder")).toBe("container target (optional)");
    expect(host.className).toContain("flex-1");
    expect(host.className).toContain("min-w-0");
    expect(target.className).toContain("basis-56");
    expect(host.compareDocumentPosition(target) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("passes a workspace container target", async () => {
    vi.mocked(api.createSandbox).mockClear();
    renderDialog();

    fireEvent.change(screen.getByPlaceholderText("/absolute/host/path"), {
      target: { value: "/host/project" },
    });
    fireEvent.change(screen.getByPlaceholderText("container target (optional)"), {
      target: { value: "/srv/project" },
    });

    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await waitFor(() => {
      expect(api.createSandbox).toHaveBeenCalledWith(
        expect.objectContaining({
          workspaces: [{ path: "/host/project", target: "/srv/project", read_only: false }],
        }),
      );
    });
  });

  it("disables create options the installed sbx cannot run and explains the minimum version", async () => {
    vi.mocked(api.sbxCompatibility).mockResolvedValueOnce({
      version: "v0.43.0",
      client_version: "v0.43.0",
      daemon_version: "v0.43.0",
      known: true,
      daemon_restart_required: false,
      features: [
        { id: "create.workspaces", label: "workspace mount target", min_version: "v0.51.0", supported: false },
        { id: "create.skills", label: "skills mode", min_version: "v0.43.0", supported: true },
        { id: "create.kitArgs", label: "kit arguments", min_version: "v0.43.0", supported: true },
        { id: "create.envFiles", label: "environment files", min_version: "v0.43.0", supported: true },
        { id: "create.staticMcp", label: "static MCP servers", min_version: "v0.43.0", supported: true },
        { id: "create.staticMcp.none", label: "static MCP `none`", min_version: "v0.51.0", supported: false },
      ],
    });
    renderDialog();

    const target = screen.getByPlaceholderText("container target (optional)") as HTMLInputElement;
    await waitFor(() => expect(target.disabled).toBe(true));
    expect(screen.getAllByText(/Requires sbx ≥ v0.51.0 \(installed v0.43.0\)/).length).toBeGreaterThan(0);

    fireEvent.click(screen.getByRole("tab", { name: /Advanced/ }));
    fireEvent.change(screen.getByLabelText(/^Static MCP servers/), { target: { value: "none" } });
    expect(await screen.findByText(/Requires sbx ≥ v0.51.0/)).toBeDefined();
    expect((screen.getByRole("button", { name: "Create" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("shows no restriction when the installed sbx version is unknown", async () => {
    vi.mocked(api.sbxCompatibility).mockResolvedValueOnce({
      version: "dev-abc",
      client_version: "dev-abc",
      daemon_version: "unknown",
      known: false,
      daemon_restart_required: false,
      features: null,
    });
    renderDialog();

    const target = screen.getByPlaceholderText("container target (optional)") as HTMLInputElement;
    expect(target.disabled).toBe(false);
    expect(screen.queryByText(/Requires sbx/)).toBeNull();
  });
});

describe("secret env heuristic", () => {
  it("accepts empty, short and structured values", () => {
    for (const value of [
      "",
      "true",
      "debug",
      "8g",
      "/usr/local/go",
      "https://proxy:8080",
      "some.long.domain.name.example.com",
      "this_is_a_long_value_with_underscores",
      "550e8400-e29b-41d4-a716-446655440000",
    ]) {
      expect(secretValueReason(value)).toBe("");
    }
  });

  it("rejects known prefixes and long high-entropy tokens", () => {
    for (const value of [
      "sk-ant-api03-AAAABBBBCCCCDDDDEEEEFFFFGGGGHHHH",
      "ghp_AAAABBBBCCCCDDDDEEEEFFFFGGGGHHHHIIII",
      "gho_AAAABBBBCCCCDDDDEEEEFFFFGGGGHHHHIIII",
      "xoxb-" + "123456789012-abcdefghijklmnop",
      "xoxp-" + "123456789012-abcdefghijklmnop",
      "AKIAIOSFODNN7EXAMPLE",
      "AIzaSyA1234567890abcdefghijklmnopqrst",
      "glpat-xxxxxxxxxxxxxxxxxxxx",
      "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA",
      "9f8a7b6c5d4e3f2a1b0c9d8e7f6a5b4c3d2e1f0a",
      "aB3dE5fG7hI9jK1lM3nO5pQ7rS9tU1vW3xY5zA7bC9dE1fG3h",
    ]) {
      expect(secretValueReason(value)).not.toBe("");
    }
  });

  it("finds the first offending entry and ignores bare keys", () => {
    expect(firstSecretEnvEntry("NODE_ENV=development\nANTHROPIC_API_KEY")).toBeNull();
    expect(firstSecretEnvEntry("ANTHROPIC_API_KEY=\nNODE_ENV=development")).toBeNull();
    expect(firstSecretEnvEntry("NODE_ENV=development\nGITHUB_TOKEN=ghp_AAAABBBBCCCCDDDDEEEEFFFFGGGGHHHHIIII")).toEqual({
      key: "GITHUB_TOKEN",
      reason: 'GitHub token prefix "ghp_"',
    });
    // Commas inside an env value must not be split into a separate entry.
    expect(firstSecretEnvEntry("ALLOWED_ORIGINS=a.com,GITHUB_TOKEN=ghp_AAAABBBBCCCCDDDDEEEEFFFFGGGGHHHHIIII")).toBeNull();
  });
});

describe("CreateSandboxDialog bug fixes", () => {
  it("keeps focus on a manual kit argument input while typing its name", async () => {
    renderDialog();

    fireEvent.click(screen.getByRole("tab", { name: /Advanced/ }));
    fireEvent.click(screen.getByRole("button", { name: /Add argument/ }));
    const nameInput = screen.getByLabelText("Kit argument 1 name") as HTMLInputElement;
    nameInput.focus();
    fireEvent.change(nameInput, { target: { value: "r" } });
    expect(document.activeElement).toBe(nameInput);
    fireEvent.change(nameInput, { target: { value: "re" } });
    expect(document.activeElement).toBe(nameInput);
    expect(nameInput.value).toBe("re");
  });

  it("keeps existing workspace path when folder picker is canceled", async () => {
    vi.mocked(api.fsPick).mockResolvedValueOnce({ path: "" });
    renderDialog();

    const host = screen.getByPlaceholderText("/absolute/host/path") as HTMLInputElement;
    fireEvent.change(host, { target: { value: "/existing/path" } });
    fireEvent.click(screen.getByTitle("Choose folder…"));

    await waitFor(() => expect(api.fsPick).toHaveBeenCalled());
    expect(host.value).toBe("/existing/path");
  });

  it("resets agent back to claude when closed and reopened", async () => {
    vi.mocked(api.kitItems).mockResolvedValue(kitItems);
    const { rerender } = renderDialog();

    fireEvent.click(await screen.findByLabelText(/^Agent/));
    fireEvent.click(await screen.findByRole("option", { name: /Go Agent Kit/ }));
    expect(screen.getByLabelText(/^Agent/).textContent).toContain("Go Agent Kit");

    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    rerender(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <MemoryRouter>
          <ToastProvider>
            <CreateSandboxDialog open onClose={() => {}} />
          </ToastProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(screen.getByLabelText(/^Agent/).textContent).toContain("claude");
  });

  it("splits env, kits, and env_files only on newlines (preserving commas)", async () => {
    vi.mocked(api.createSandbox).mockClear();
    renderDialog();

    fireEvent.change(screen.getByLabelText(/^Kit mixins/), {
      target: { value: "git+https://example.com/kit#a=1,2\ngit+https://example.com/kit2" },
    });
    fireEvent.click(screen.getByRole("tab", { name: /Options/ }));
    fireEvent.change(screen.getByLabelText(/^Environment/), {
      target: { value: "HOSTS=a.com,b.com\nMODE=dev" },
    });
    fireEvent.click(screen.getByRole("tab", { name: /Advanced/ }));
    fireEvent.change(screen.getByLabelText(/^Environment files/), {
      target: { value: "/tmp/a,b.env\n/tmp/c.env" },
    });

    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await waitFor(() => {
      expect(api.createSandbox).toHaveBeenCalledWith(
        expect.objectContaining({
          kits: ["git+https://example.com/kit#a=1,2", "git+https://example.com/kit2"],
          env: ["HOSTS=a.com,b.com", "MODE=dev"],
          env_files: ["/tmp/a,b.env", "/tmp/c.env"],
        }),
      );
    });
  });

  it("marks create job as error instead of stuck running when createSandbox rejects", async () => {
    vi.mocked(api.createSandbox).mockRejectedValueOnce(new Error("daemon boom"));
    renderDialog();

    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    expect(await screen.findByText("Creation failed.")).toBeDefined();
    expect(screen.queryByText("Creating the sandbox…")).toBeNull();
    expect(screen.getAllByText(/Create failed/)).toHaveLength(1);
  });

  it("suggests loading an existing workspace sbxenv.yaml instead of replacing it", async () => {
    vi.mocked(api.kitItems).mockResolvedValue([]);
    vi.mocked(api.inspectWorkspaceSbxenv).mockResolvedValueOnce({
      folder: "/work/project",
      path: "/work/project/sbxenv.yaml",
      exists: true,
      values: {
        name: "loaded-box",
        agent: "codex",
        workspaces: [{ path: "/work/project", target: "", read_only: false }],
        clone: true,
        kits: ["./my-kit"],
        kit_args: ["my-kit.version=1.2.3"],
        env: ["NODE_ENV=development"],
        publish: ["8080:80"],
      },
    });
    renderDialog();

    fireEvent.change(screen.getByLabelText("Host path"), { target: { value: "/work/project" } });
    expect(await screen.findByText(/sbxenv.yaml already exists in \/work\/project/)).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Load sbxenv.yaml" }));

    expect((screen.getByLabelText(/^Name \(optional\)/) as HTMLInputElement).value).toBe("loaded-box");
    expect(screen.getByLabelText(/^Agent/).textContent).toContain("codex");
    expect(await screen.findByText(/Loaded \/work\/project\/sbxenv\.yaml/)).toBeDefined();
  });

  it("offers v3 workload kits as agents and keeps them out of the mixin picker", async () => {
    vi.mocked(api.kitItems).mockResolvedValue([
      kitItem({
        kind: "workload",
        name: "claude-v3",
        display_name: "Claude V3",
        ref: "/kits/claude-v3",
        spec: { schemaVersion: "3", kind: "workload", name: "claude-v3" },
      }),
      kitItem({ kind: "mixin", name: "linter", display_name: "Linter", ref: "/kits/linter" }),
    ]);
    renderDialog();

    fireEvent.click(await screen.findByLabelText(/^Agent/));
    expect(await screen.findByRole("option", { name: /Claude V3/ })).toBeDefined();
    expect(screen.queryByLabelText("Claude V3")).toBeNull();
    expect(screen.getByLabelText("Linter")).toBeDefined();
  });
});
