// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "@/api/client";
import { ToastProvider } from "@/components/Toaster";
import { jobHub } from "@/store/jobs";
import type { SbxenvFileView, SbxenvForm } from "@/types";
import { NewSandboxPage } from "./NewSandboxPage";

afterEach(cleanup);

const baseDoc: SbxenvForm = {
  schemaVersion: 1,
  name: "",
  args: [],
  agent: "claude",
  entrypoint: [],
  entrypointPresent: false,
  cmd: [],
  cmdPresent: false,
  kits: [],
  workspace: { path: ".", clone: false },
  additionalWorkspaces: [],
  mounts: [],
  env: [],
  sandboxOptions: {
    template: "",
    memory: "",
    cpus: 0,
    rootSize: "",
    dockerSize: "",
    clonedWorkspaceSize: "",
    pullPolicy: "",
    skills: "",
    display: null,
    gpu: null,
    fuse: null,
    nested: null,
    usb: [],
    writableEnvFiles: null,
  },
  secrets: [],
  bindings: [],
  registries: [],
  mcp: { servers: [] },
  ports: [],
  lifecycle: { initialize: [], postCreate: [], preRemove: [] },
};

const fullDoc: SbxenvForm = {
  ...baseDoc,
  name: "full-box",
  agent: "codex",
  args: [
    { name: "token", description: "Required token", default: null, required: true, pattern: "", enum: ["alpha", "beta"] },
    { name: "model", description: "Model", default: "gpt-6", required: false, pattern: "^[a-z0-9-]+$", enum: [] },
  ],
  entrypoint: ["/bin/sh", "-lc"],
  entrypointPresent: true,
  cmd: [],
  cmdPresent: true,
  kits: [
    { source: "sbx/codex:1.2.3", args: [] },
    { source: "docker/sbx-kit-gh:2.0.0", args: [{ name: "version", value: "2.1.0" }] },
  ],
  additionalWorkspaces: [{ path: "./docs", target: "/docs", readOnly: true }],
  mounts: [{ target: "/host/data", hostPath: "/var/lib/data" }],
  env: [{ key: "NODE_ENV", value: "development" }],
  sandboxOptions: {
    ...baseDoc.sandboxOptions!,
    template: "ubuntu:24.04",
    memory: "8g",
    cpus: 4,
    pullPolicy: "always",
    skills: "readonly",
    display: true,
    gpu: false,
  },
  secrets: [
    { service: "github", ref: "", command: "gh auth token", value: "", noVerify: true, refresh: "55m", backend: "cli", snapshot: false },
  ],
  bindings: [
    { service: "github", apiKeyDomains: ["api.github.com", "github.com"], oauthDomains: [] },
  ],
  registries: [
    {
      host: "ghcr.io",
      secret: { ref: "", command: "gh auth token", value: "", noVerify: false, refresh: "", backend: "", snapshot: false },
      username: null,
    },
  ],
  mcp: { servers: [{ name: "docs", url: "https://mcp.example.com", command: "", args: [] }] },
  ports: [{ sandbox: 8080, host: 18080, protocol: "tcp4", hostIP: "127.0.0.1" }],
  lifecycle: {
    initialize: [{ name: "fixtures", command: "./fetch.sh", workdir: ".", timeout: "5m" }],
    postCreate: [],
    preRemove: [],
  },
};

const openFile = vi.fn(async (path: string): Promise<SbxenvFileView> => ({
  path: path.endsWith(".yaml") ? path : `${path}/sbxenv.yaml`,
  folder: path.endsWith(".yaml") ? path.slice(0, path.lastIndexOf("/")) : path,
  exists: true,
  raw: "",
  document: fullDoc,
}));

const saveFile = vi.fn(async (path: string, form: SbxenvForm): Promise<SbxenvFileView> => ({
  path,
  folder: path.slice(0, path.lastIndexOf("/")),
  exists: true,
  raw: "",
  document: form,
}));

const createFromSbxenv = vi.fn(async (_path: string, _envArgs: string[], jobID: string) => ({ job_id: jobID }));
const patchYaml = vi.fn(async (raw: string, form: SbxenvForm) =>
  raw || `schemaVersion: "1"\nname: ${form.name || "new-box"}\nagent: ${form.agent}\n`,
);
const parseYaml = vi.fn(async (_raw: string): Promise<SbxenvForm> => ({ ...baseDoc, name: "parsed-box", agent: "codex" }));
const saveRaw = vi.fn(async (path: string, raw: string): Promise<SbxenvFileView> => ({
  path,
  folder: path.slice(0, path.lastIndexOf("/")),
  exists: true,
  raw,
  document: { ...baseDoc, name: "yaml-box", agent: "claude" },
}));

const knownKits = [
  {
    store: "contrib",
    store_name: "Contrib",
    kind: "mixin",
    name: "code-server",
    display_name: "Code Server",
    description: "Browser VS Code",
    version: "1.0.0",
    image: "",
    requires_agent: "",
    rel_path: "code-server",
    ref: "/home/you/.local/share/sandwarden/kit-stores/contrib/code-server",
    spec: { schemaVersion: "3", kind: "mixin", name: "code-server" },
  },
  {
    store: "contrib",
    store_name: "Contrib",
    kind: "workload",
    name: "neovim",
    display_name: "Neovim",
    description: "Neovim editor",
    version: "0.12.5",
    image: "",
    requires_agent: "",
    rel_path: "neovim",
    ref: "/home/you/.local/share/sandwarden/kit-stores/contrib/neovim",
    spec: { schemaVersion: "3", kind: "workload", name: "neovim" },
  },
];

vi.mock("@/api/client", () => ({
  api: {
    kitItems: vi.fn(async () => knownKits),
    fsPickFile: vi.fn(async () => ({ path: "/work/project/sbxenv.yaml" })),
    fsPick: vi.fn(async () => ({ path: "/work/project" })),
    openSbxenvFile: (path: string) => openFile(path),
    saveSbxenvFile: (path: string, form: SbxenvForm) => saveFile(path, form),
    patchSbxenvYAML: (raw: string, form: SbxenvForm) => patchYaml(raw, form),
    parseSbxenvYAML: (raw: string) => parseYaml(raw),
    saveSbxenvRaw: (path: string, raw: string) => saveRaw(path, raw),
    validateSbxenv: vi.fn(async () => ({ ok: true, output: "ENV PLAN OK" })),
    createSandboxFromSbxenv: (path: string, envArgs: string[], jobID: string) =>
      createFromSbxenv(path, envArgs, jobID),
  },
}));

function LocationProbe() {
  const location = useLocation();
  return <output data-testid="location">{location.pathname + location.search}</output>;
}

function renderPage(entry = "/sandboxes/new") {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[entry]}>
        <ToastProvider>
          <NewSandboxPage />
          <LocationProbe />
        </ToastProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("new sandbox page", () => {
  it("shows the full sbxenv editor in the two-step layout", () => {
    renderPage();

    expect(screen.getByRole("heading", { name: "New sandbox" })).toBeDefined();
    expect(screen.getByText("1. sbxenv.yaml")).toBeDefined();
    expect(screen.getByText("2. Create sandbox")).toBeDefined();
    expect(screen.getByLabelText(/^Name/)).toBeDefined();
    expect(screen.getByLabelText(/^Agent/)).toBeDefined();
    expect(screen.getByLabelText("Workspace path")).toBeDefined();

    fireEvent.click(screen.getByRole("tab", { name: /Kits & args/ }));
    expect(screen.getByRole("button", { name: /Add kit/ })).toBeDefined();
    expect(screen.getByRole("button", { name: /Add environment argument/ })).toBeDefined();

    fireEvent.click(screen.getByRole("tab", { name: /Environment & options/ }));
    expect(screen.getByLabelText("Template")).toBeDefined();
    expect(screen.getByLabelText("Memory")).toBeDefined();
    expect(screen.getByLabelText("Pull policy")).toBeDefined();
    expect(screen.getByLabelText("Skills mode")).toBeDefined();
    expect(screen.getByRole("button", { name: /Add port/ })).toBeDefined();

    fireEvent.click(screen.getByRole("tab", { name: /Credentials & MCP/ }));
    expect(screen.getByRole("button", { name: /Add secret/ })).toBeDefined();
    expect(screen.getByRole("button", { name: /Add binding/ })).toBeDefined();
    expect(screen.getByRole("button", { name: /Add registry/ })).toBeDefined();
    expect(screen.getByRole("button", { name: /Add MCP server/ })).toBeDefined();

    fireEvent.click(screen.getByRole("tab", { name: /Lifecycle/ }));
    expect(screen.getByText("Initialize")).toBeDefined();
    expect(screen.getByText("PostCreate")).toBeDefined();
    expect(screen.getByText("PreRemove")).toBeDefined();
  });

  it("offers known kits in the kit source combobox and still accepts free text", async () => {
    renderPage();
    fireEvent.change(screen.getByLabelText(/^sbxenv\.yaml path/), {
      target: { value: "/work/kits/sbxenv.yaml" },
    });
    fireEvent.click(screen.getByRole("tab", { name: /Kits & args/ }));
    fireEvent.click(screen.getByRole("button", { name: "Add kit" }));

    const source = screen.getByLabelText(/^Kit source/) as HTMLInputElement;
    fireEvent.focus(source);
    expect(await screen.findByRole("option", { name: /Code Server/ })).toBeDefined();
    expect(screen.getByRole("option", { name: /Neovim/ })).toBeDefined();

    fireEvent.change(source, { target: { value: "neovim" } });
    expect(screen.queryByRole("option", { name: /Code Server/ })).toBeNull();
    fireEvent.click(screen.getByRole("option", { name: /Neovim/ }));
    expect(source.value).toBe("/home/you/.local/share/sandwarden/kit-stores/contrib/neovim");

    // Free text remains editable and is saved verbatim.
    fireEvent.change(source, { target: { value: "docker.io/my-org/custom-kit:9.9.9" } });
    expect(screen.getByText(/free text is kept/)).toBeDefined();

    saveFile.mockClear();
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(saveFile).toHaveBeenCalled());
    const [, form] = saveFile.mock.calls.at(-1)!;
    expect(form.kits?.[0]?.source).toBe("docker.io/my-org/custom-kit:9.9.9");
  });

  it("offers built-in sbx agents in the agent combobox and accepts free text", async () => {
    renderPage();
    const agent = screen.getByLabelText(/^Agent/) as HTMLInputElement;
    fireEvent.focus(agent);
    expect(await screen.findByRole("option", { name: /claude/ })).toBeDefined();
    expect(screen.getByRole("option", { name: /codex/ })).toBeDefined();
    expect(screen.getByRole("option", { name: /opencode/ })).toBeDefined();

    fireEvent.change(agent, { target: { value: "my-custom-agent" } });
    expect(agent.value).toBe("my-custom-agent");
    expect(screen.getByText(/free text is kept/)).toBeDefined();
  });

  it("enforces a single secret source choice (command or secret or value)", () => {
    renderPage();
    fireEvent.click(screen.getByRole("tab", { name: /Credentials & MCP/ }));
    fireEvent.click(screen.getByRole("button", { name: "Add secret" }));
    fireEvent.change(screen.getByLabelText("Secret service"), { target: { value: "github" } });

    expect(screen.getByLabelText(/^Secret source/)).toBeDefined();
    expect(screen.getByLabelText(/^Ref[^r]/)).toBeDefined();
    expect(screen.queryByLabelText(/^Command/)).toBeNull();
    expect(screen.queryByLabelText(/^Value/)).toBeNull();

    fireEvent.change(screen.getByLabelText(/^Secret source/), { target: { value: "command" } });
    expect(screen.getByLabelText(/^Command/)).toBeDefined();
    expect(screen.queryByLabelText(/^Ref[^r]/)).toBeNull();
    fireEvent.change(screen.getByLabelText(/^Command/), { target: { value: "gh auth token" } });

    fireEvent.change(screen.getByLabelText(/^Secret source/), { target: { value: "ref" } });
    expect(screen.getByLabelText(/^Ref[^r]/)).toBeDefined();
    expect(screen.queryByLabelText(/^Command/)).toBeNull();
    expect((screen.getByLabelText(/^Secret source/) as HTMLSelectElement).value).toBe("ref");
  });

  it("generates YAML from the form and saves manual YAML edits verbatim", async () => {
    renderPage();
    fireEvent.change(screen.getByLabelText(/^sbxenv\.yaml path/), {
      target: { value: "/work/yaml/sbxenv.yaml" },
    });
    fireEvent.change(screen.getByLabelText(/^Name/), { target: { value: "form-box" } });

    patchYaml.mockClear();
    patchYaml.mockResolvedValueOnce('# keep this comment\nschemaVersion: "1"\nname: "kept"\nagent: claude\n');
    fireEvent.click(screen.getByRole("tab", { name: "YAML editor" }));
    await waitFor(() => expect(patchYaml).toHaveBeenCalled());
    const [rawArg, formArg] = patchYaml.mock.calls.at(-1)!;
    expect(rawArg).toBe("");
    expect(formArg.name).toBe("form-box");

    const yamlArea = (await screen.findByLabelText(/^sbxenv\.yaml content/)) as HTMLTextAreaElement;
    expect(yamlArea.value).toContain("# keep this comment");
    expect(yamlArea.value).toContain('name: "kept"');

    const edited = '# manual edit\nschemaVersion: "1"\nname: manual-box\nagent: claude\n';
    fireEvent.change(yamlArea, { target: { value: edited } });
    expect(screen.getByText(/Manual YAML changes are pending/)).toBeDefined();

    saveRaw.mockClear();
    saveFile.mockClear();
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(saveRaw).toHaveBeenCalledWith("/work/yaml/sbxenv.yaml", edited));
    expect(saveFile).not.toHaveBeenCalled();
  });

  it("asks apply or discard when switching back to the form after a YAML edit", async () => {
    renderPage();
    patchYaml.mockResolvedValueOnce('schemaVersion: "1"\nname: initial-box\nagent: claude\n');
    fireEvent.click(screen.getByRole("tab", { name: "YAML editor" }));
    const yamlArea = (await screen.findByLabelText(/^sbxenv\.yaml content/)) as HTMLTextAreaElement;
    fireEvent.change(yamlArea, {
      target: { value: 'schemaVersion: "1"\nname: discarded-box\nagent: claude\n' },
    });

    fireEvent.click(screen.getByRole("tab", { name: "Form editor" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText(/Apply YAML changes to the form/)).toBeDefined();
    fireEvent.click(within(dialog).getByRole("button", { name: "Discard changes" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByRole("tab", { name: "Form editor" }).getAttribute("aria-selected")).toBe("true");
    expect((screen.getByLabelText(/^Name/) as HTMLInputElement).value).toBe("");

    // Edit again and apply updates to the form.
    patchYaml.mockResolvedValueOnce('schemaVersion: "1"\nname: applied-yaml\nagent: codex\n');
    fireEvent.click(screen.getByRole("tab", { name: "YAML editor" }));
    const secondArea = (await screen.findByLabelText(/^sbxenv\.yaml content/)) as HTMLTextAreaElement;
    fireEvent.change(secondArea, {
      target: { value: 'schemaVersion: "1"\nname: applied-yaml-edited\nagent: codex\n' },
    });
    parseYaml.mockResolvedValueOnce({ ...baseDoc, name: "yaml-applied-box", agent: "codex" });
    fireEvent.click(screen.getByRole("tab", { name: "Form editor" }));
    const dialog2 = await screen.findByRole("dialog");
    fireEvent.click(within(dialog2).getByRole("button", { name: "Apply updates" }));
    await waitFor(() => expect(parseYaml).toHaveBeenCalled());
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect((screen.getByLabelText(/^Name/) as HTMLInputElement).value).toBe("yaml-applied-box");
    expect((screen.getByLabelText(/^Agent/) as HTMLInputElement).value).toBe("codex");
  });

  it("opens an sbxenv.yaml file directly and loads all features into the editor", async () => {
    renderPage();
    fireEvent.click(screen.getByRole("button", { name: "Open sbxenv.yaml…" }));

    await waitFor(() => expect(openFile).toHaveBeenCalledWith("/work/project/sbxenv.yaml"));
    await waitFor(() =>
      expect((screen.getByLabelText(/^sbxenv\.yaml path/) as HTMLInputElement).value).toBe(
        "/work/project/sbxenv.yaml",
      ),
    );
    expect((screen.getByLabelText(/^Name/) as HTMLInputElement).value).toBe("full-box");
    expect((screen.getByLabelText(/^Agent/) as HTMLInputElement).value).toBe("codex");

    fireEvent.click(screen.getByRole("tab", { name: /Kits & args/ }));
    expect((screen.getAllByLabelText(/^Kit source/)[0] as HTMLInputElement).value).toBe("sbx/codex:1.2.3");
    expect((screen.getAllByLabelText(/^Kit source/)[1] as HTMLInputElement).value).toBe(
      "docker/sbx-kit-gh:2.0.0",
    );
    expect(screen.getAllByText("Kit arguments")).toHaveLength(2);

    fireEvent.click(screen.getByRole("tab", { name: /Environment & options/ }));
    expect((screen.getByLabelText("Template") as HTMLInputElement).value).toBe("ubuntu:24.04");
    expect((screen.getByLabelText("Sandbox port") as HTMLInputElement).value).toBe("8080");

    fireEvent.click(screen.getByRole("tab", { name: /Credentials & MCP/ }));
    expect((screen.getByLabelText("Secret service") as HTMLInputElement).value).toBe("github");
    expect((screen.getByLabelText("Binding service") as HTMLInputElement).value).toBe("github");
    expect((screen.getByLabelText("Registry host") as HTMLInputElement).value).toBe("ghcr.io");
    expect((screen.getByLabelText("MCP server name") as HTMLInputElement).value).toBe("docs");

    fireEvent.click(screen.getByRole("tab", { name: /Lifecycle/ }));
    expect((screen.getByLabelText("Lifecycle command") as HTMLInputElement).value).toBe("./fetch.sh");
  });

  it("saves the edited sbxenv.yaml", async () => {
    renderPage();
    fireEvent.change(screen.getByLabelText(/^sbxenv\.yaml path/), {
      target: { value: "/work/new/sbxenv.yaml" },
    });
    fireEvent.change(screen.getByLabelText(/^Name/), { target: { value: "my-box" } });
    fireEvent.change(screen.getByLabelText(/^Agent/), { target: { value: "opencode" } });

    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(saveFile).toHaveBeenCalled());
    const [path, form] = saveFile.mock.calls.at(-1)!;
    expect(path).toBe("/work/new/sbxenv.yaml");
    expect(form.name).toBe("my-box");
    expect(form.agent).toBe("opencode");
    expect(await screen.findByText(/Editing existing file/)).toBeDefined();
  });

  it("edits all sbxenv sections and saves the complete document", async () => {
    renderPage();
    fireEvent.change(screen.getByLabelText(/^sbxenv\.yaml path/), {
      target: { value: "/work/all/sbxenv.yaml" },
    });

    fireEvent.click(screen.getByRole("tab", { name: /Kits & args/ }));
    fireEvent.click(screen.getByRole("button", { name: "Add kit" }));
    fireEvent.change(screen.getAllByLabelText(/^Kit source/)[0], { target: { value: "sbx/codex:1.2.3" } });
    fireEvent.click(screen.getByRole("button", { name: "Add kit argument" }));
    fireEvent.change(screen.getByLabelText("Kit argument name"), { target: { value: "model" } });
    fireEvent.change(screen.getByLabelText("Kit argument value"), { target: { value: "gpt-6" } });
    fireEvent.click(screen.getByRole("button", { name: "Add environment argument" }));
    fireEvent.change(screen.getByLabelText("Argument name"), { target: { value: "token" } });
    fireEvent.click(screen.getByLabelText("Required"));

    fireEvent.click(screen.getByRole("tab", { name: /Environment & options/ }));
    fireEvent.click(screen.getByRole("button", { name: "Add environment variable" }));
    fireEvent.change(screen.getByLabelText("Environment variable"), { target: { value: "NODE_ENV" } });
    fireEvent.change(screen.getByLabelText("Environment value"), { target: { value: "development" } });
    fireEvent.change(screen.getByLabelText("Template"), { target: { value: "ubuntu:24.04" } });
    fireEvent.change(screen.getByLabelText("Memory"), { target: { value: "8g" } });
    fireEvent.change(screen.getByLabelText("Pull policy"), { target: { value: "always" } });
    fireEvent.change(screen.getByLabelText("Skills mode"), { target: { value: "readonly" } });
    fireEvent.change(screen.getByLabelText("Display"), { target: { value: "true" } });
    fireEvent.click(screen.getByRole("button", { name: "Add port" }));
    fireEvent.change(screen.getByLabelText("Sandbox port"), { target: { value: "8080" } });
    fireEvent.change(screen.getByLabelText("Host port"), { target: { value: "18080" } });

    fireEvent.click(screen.getByRole("tab", { name: /Credentials & MCP/ }));
    fireEvent.click(screen.getByRole("button", { name: "Add secret" }));
    fireEvent.change(screen.getByLabelText("Secret service"), { target: { value: "github" } });
    fireEvent.change(screen.getByLabelText(/^Secret source/), { target: { value: "command" } });
    fireEvent.change(screen.getByLabelText(/^Command/), { target: { value: "gh auth token" } });
    fireEvent.click(screen.getByRole("button", { name: "Add binding" }));
    fireEvent.change(screen.getByLabelText("Binding service"), { target: { value: "github" } });
    fireEvent.change(screen.getByLabelText(/^API key domains/), {
      target: { value: "api.github.com\ngithub.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Add registry" }));
    fireEvent.change(screen.getByLabelText("Registry host"), { target: { value: "ghcr.io" } });
    const registryRef = screen
      .getAllByLabelText(/^Ref/)
      .find((element) => element.id === "registry-secret-0-ref");
    expect(registryRef).toBeDefined();
    fireEvent.change(registryRef!, { target: { value: "op://Vault/registry/token" } });
    fireEvent.click(screen.getByRole("button", { name: "Add MCP server" }));
    fireEvent.change(screen.getByLabelText("MCP server name"), { target: { value: "docs" } });
    fireEvent.change(screen.getByLabelText("MCP URL"), { target: { value: "https://mcp.example.com" } });

    fireEvent.click(screen.getByRole("tab", { name: /Lifecycle/ }));
    fireEvent.click(screen.getByRole("button", { name: "Add initialize command" }));
    fireEvent.change(screen.getByLabelText("Lifecycle command"), { target: { value: "./fetch.sh" } });
    fireEvent.change(screen.getByLabelText(/^Timeout/), { target: { value: "5m" } });

    saveFile.mockClear();
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(saveFile).toHaveBeenCalled());
    const [, form] = saveFile.mock.calls.at(-1)!;
    expect(form.kits?.[0]).toEqual({ source: "sbx/codex:1.2.3", args: [{ name: "model", value: "gpt-6" }] });
    expect(form.args?.[0]).toEqual(
      expect.objectContaining({ name: "token", required: true, default: null }),
    );
    expect(form.env?.[0]).toEqual({ key: "NODE_ENV", value: "development" });
    expect(form.sandboxOptions).toEqual(
      expect.objectContaining({ template: "ubuntu:24.04", memory: "8g", pullPolicy: "always", skills: "readonly", display: true }),
    );
    expect(form.ports?.[0]).toEqual(expect.objectContaining({ sandbox: 8080, host: 18080 }));
    expect(form.secrets?.[0]).toEqual(expect.objectContaining({ service: "github", command: "gh auth token" }));
    expect(form.bindings?.[0]).toEqual(
      expect.objectContaining({ service: "github", apiKeyDomains: ["api.github.com", "github.com"] }),
    );
    expect(form.registries?.[0]).toEqual(
      expect.objectContaining({
        host: "ghcr.io",
        secret: expect.objectContaining({ ref: "op://Vault/registry/token" }),
      }),
    );
    expect(form.mcp?.servers?.[0]).toEqual(
      expect.objectContaining({ name: "docs", url: "https://mcp.example.com" }),
    );
    expect(form.lifecycle?.initialize?.[0]).toEqual(
      expect.objectContaining({ command: "./fetch.sh", timeout: "5m" }),
    );
  });

  it("persists before creating and passes required environment arguments", async () => {
    renderPage();
    fireEvent.click(screen.getByRole("button", { name: "Open sbxenv.yaml…" }));
    await waitFor(() =>
      expect((screen.getByLabelText(/^sbxenv\.yaml path/) as HTMLInputElement).value).toBe(
        "/work/project/sbxenv.yaml",
      ),
    );

    // Required token has no default, so create is blocked until it is filled.
    expect((screen.getByRole("button", { name: "Create sandbox" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByLabelText(/token/), { target: { value: "alpha" } });

    saveFile.mockClear();
    createFromSbxenv.mockClear();
    fireEvent.click(screen.getByRole("button", { name: "Create sandbox" }));

    await waitFor(() => expect(saveFile).toHaveBeenCalled());
    await waitFor(() => expect(createFromSbxenv).toHaveBeenCalled());
    const [path, args, jobID] = createFromSbxenv.mock.calls.at(-1)!;
    expect(path).toBe("/work/project/sbxenv.yaml");
    expect(args).toEqual(["token=alpha"]);
    expect(jobID).toBeTruthy();

    act(() => {
      jobHub.dispatch(jobID, { kind: "output", chunk: "created\n" });
      jobHub.dispatch(jobID, { kind: "done" });
    });
    expect(await screen.findByText("Sandbox created")).toBeDefined();
    expect(screen.getByRole("button", { name: /Open sandboxes/ })).toBeDefined();
  });

  it("runs sbx env plan from the validate button", async () => {
    renderPage();
    fireEvent.change(screen.getByLabelText(/^sbxenv\.yaml path/), {
      target: { value: "/work/plan/sbxenv.yaml" },
    });
    vi.mocked(api.validateSbxenv).mockClear();
    fireEvent.click(screen.getByRole("button", { name: /Validate/ }));

    await waitFor(() => expect(saveFile).toHaveBeenCalled());
    await waitFor(() => expect(api.validateSbxenv).toHaveBeenCalledWith("/work/plan/sbxenv.yaml"));
    expect(await screen.findByText("sbxenv.yaml is valid")).toBeDefined();
  });

  it("prefills the template from the query string", async () => {
    renderPage(`/sandboxes/new?template=${encodeURIComponent("docker.io/docker/sandbox-templates:opencode-docker")}`);
    fireEvent.click(screen.getByRole("tab", { name: /Environment & options/ }));
    expect((screen.getByLabelText("Template") as HTMLInputElement).value).toBe(
      "docker.io/docker/sandbox-templates:opencode-docker",
    );
  });

  it("opens the file passed in the path query string", async () => {
    renderPage(`/sandboxes/new?path=${encodeURIComponent("/work/query/sbxenv.yaml")}`);
    await waitFor(() => expect(openFile).toHaveBeenCalled());
    expect(openFile.mock.calls.some(([path]) => path === "/work/query/sbxenv.yaml")).toBe(true);
  });
});
