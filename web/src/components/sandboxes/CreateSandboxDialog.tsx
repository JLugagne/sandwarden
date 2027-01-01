import { useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/api/client";
import { useJob } from "@/hooks/useJob";
import { errorMessage } from "@/hooks/useApiMutation";
import { jobHub, newJobId } from "@/store/jobs";
import { queryKeys } from "@/store/realtime";
import { useStickToBottom, useToasts } from "@/components/Toaster";
import {
  Button,
  Checkbox,
  CheckboxField,
  Field,
  IconFolder,
  IconPlus,
  IconTrash,
  Input,
  LogView,
  MenuSelect,
  Modal,
  Select,
  Tabs,
  TextArea,
} from "@/components/ui";
import { cn } from "@/lib/cn";
import { splitLines, splitList } from "@/lib/format";
import { agentMenuGroups } from "@/lib/catalog";
import type { CreateSandboxRequest, KitItemView, Template, WorkspaceInput, WorkspaceSbxenv } from "@/types";

const AGENTS = [
  "claude",
  "codex",
  "copilot",
  "cursor",
  "devin",
  "docker-agent",
  "droid",
  "gemini",
  "kiro",
  "opencode",
  "shell",
];

const EMPTY_WORKSPACES: WorkspaceInput[] = [{ path: "", read_only: false }];

let nextKitArgId = 0;
function newKitArgId(): string {
  nextKitArgId += 1;
  return `kit-arg-${nextKitArgId}`;
}

/** One kit-argument row of the Advanced tab. An auto row is derived from a
 * selected kit's declared arguments and cannot outlive the selection. */
interface KitArgRow {
  id: string;
  key: string;
  value: string;
  required?: boolean;
  description?: string;
  auto?: boolean;
  /** Declared default of an auto row; an unchanged value is not submitted so
   * the kit keeps handling its own default (and required/enum/pattern checks). */
  defaultValue?: string;
}

const SKILLS_MODES = [
  { value: "", label: "sbx default" },
  { value: "off", label: "off" },
  { value: "readonly", label: "readonly" },
  { value: "readwrite", label: "readwrite" },
];

const NETWORK_POLICIES = [
  { value: "", label: "sbx default" },
  { value: "balanced", label: "Balanced" },
  { value: "open", label: "Open" },
  { value: "closed", label: "Closed" },
];

function templateReference(template: Template): string {
  if (!template.repository || !template.tag) return template.id;
  return `${template.repository}:${template.tag}`;
}

// Mirrors internal/app/secretguard.go: known credential prefixes first, then
// a conservative long high-entropy token rule. Keep the two in sync.
const SECRET_PREFIXES: { prefix: string; reason: string }[] = [
  { prefix: "sk-", reason: 'API key prefix "sk-"' },
  { prefix: "github_pat_", reason: 'GitHub token prefix "github_pat_"' },
  { prefix: "ghp_", reason: 'GitHub token prefix "ghp_"' },
  { prefix: "gho_", reason: 'GitHub token prefix "gho_"' },
  { prefix: "ghu_", reason: 'GitHub token prefix "ghu_"' },
  { prefix: "ghs_", reason: 'GitHub token prefix "ghs_"' },
  { prefix: "ghr_", reason: 'GitHub token prefix "ghr_"' },
  { prefix: "xoxa-", reason: 'Slack token prefix "xoxa-"' },
  { prefix: "xoxb-", reason: 'Slack token prefix "xoxb-"' },
  { prefix: "xoxp-", reason: 'Slack token prefix "xoxp-"' },
  { prefix: "xoxr-", reason: 'Slack token prefix "xoxr-"' },
  { prefix: "xoxs-", reason: 'Slack token prefix "xoxs-"' },
  { prefix: "xapp-", reason: 'Slack token prefix "xapp-"' },
  { prefix: "AKIA", reason: 'AWS access key id prefix "AKIA"' },
  { prefix: "ASIA", reason: 'AWS access key id prefix "ASIA"' },
  { prefix: "AIza", reason: 'Google API key prefix "AIza"' },
  { prefix: "glpat-", reason: 'GitLab token prefix "glpat-"' },
  { prefix: "gldt-", reason: 'GitLab token prefix "gldt-"' },
  { prefix: "glrt-", reason: 'GitLab token prefix "glrt-"' },
  { prefix: "npm_", reason: 'npm token prefix "npm_"' },
  { prefix: "pypi-", reason: 'PyPI token prefix "pypi-"' },
  { prefix: "dckr_pat_", reason: 'Docker token prefix "dckr_pat_"' },
];

const SECRET_MIN_TOKEN_LENGTH = 32;
const SECRET_MIN_ENTROPY = 3.5;

function shannonEntropy(value: string): number {
  const counts = new Map<string, number>();
  for (const char of value) counts.set(char, (counts.get(char) ?? 0) + 1);
  let entropy = 0;
  for (const count of counts.values()) {
    const p = count / value.length;
    entropy -= p * Math.log2(p);
  }
  return entropy;
}

export function secretValueReason(value: string): string {
  let candidate = value.trim();
  if (candidate.length >= 2 && (candidate[0] === '"' || candidate[0] === "'") && candidate.endsWith(candidate[0])) {
    candidate = candidate.slice(1, -1);
  }
  if (!candidate) return "";
  const lower = candidate.toLowerCase();
  if (lower.startsWith("-----begin ") && lower.includes("private key-----")) return "PEM private key block";
  for (const rule of SECRET_PREFIXES) {
    if (candidate.startsWith(rule.prefix)) return rule.reason;
  }
  if (candidate.length < SECRET_MIN_TOKEN_LENGTH || !/^[A-Za-z0-9_-]+$/.test(candidate)) return "";
  if (!/[A-Za-z]/.test(candidate) || !/[0-9]/.test(candidate)) return "";
  return shannonEntropy(candidate) >= SECRET_MIN_ENTROPY ? "long high-entropy token" : "";
}

export function firstSecretEnvEntry(env: string): { key: string; reason: string } | null {
  for (const raw of env.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line) continue;
    const separator = line.indexOf("=");
    const key = (separator === -1 ? line : line.slice(0, separator)).trim();
    if (!key) continue;
    const value = separator === -1 ? "" : line.slice(separator + 1);
    const reason = secretValueReason(value);
    if (reason) return { key, reason };
  }
  return null;
}

export function CreateSandboxDialog({
  open,
  onClose,
  initialTemplate = "",
}: {
  open: boolean;
  onClose: () => void;
  initialTemplate?: string;
}) {
  const toast = useToasts();
  const queryClient = useQueryClient();

  const [tab, setTab] = useState("general");
  const [agent, setAgent] = useState("claude");
  const [workspaces, setWorkspaces] = useState<WorkspaceInput[]>(EMPTY_WORKSPACES);
  const [name, setName] = useState("");
  const [cpus, setCPUs] = useState("");
  const [memory, setMemory] = useState("");
  const [profile, setProfile] = useState("");
  const [template, setTemplate] = useState(initialTemplate);
  const [kits, setKits] = useState("");
  const [publish, setPublish] = useState("");
  const [env, setEnv] = useState("");
  const [denyNetwork, setDenyNetwork] = useState("");
  const [networkPolicy, setNetworkPolicy] = useState("");
  const [clone, setClone] = useState(false);
  const [attachCaches, setAttachCaches] = useState(true);
  const [kitArgs, setKitArgs] = useState<KitArgRow[]>([]);
  const [envFiles, setEnvFiles] = useState("");
  const [skillsMode, setSkillsMode] = useState("");
  const [staticMcp, setStaticMcp] = useState("");
  const [sbxenvProbe, setSbxenvProbe] = useState<WorkspaceSbxenv | null>(null);
  const [loadedSbxenvPath, setLoadedSbxenvPath] = useState<string | null>(null);

  // The project folder that receives/loads sbxenv.yaml is the first writable
  // workspace, matching the backend's rule.
  const workspaceSbxenvFolder = useMemo(
    () => workspaces.find((workspace) => !workspace.read_only && workspace.path.trim() !== "")?.path.trim() ?? "",
    [workspaces],
  );

  const templates = useQuery({ queryKey: queryKeys.templates, queryFn: api.templates });
  const kitItems = useQuery({ queryKey: queryKeys.kitItems, queryFn: () => api.kitItems() });
  // Installed sbx capabilities: unsupported options are disabled with a hint
  // instead of letting `sbx create` fail on an unknown flag.
  const compatibility = useQuery({
    queryKey: queryKeys.sbxCompatibility,
    queryFn: api.sbxCompatibility,
    staleTime: 60_000,
    retry: 0,
  });
  const compatibilityInfo = compatibility.data;
  const featureSupported = (id: string) => {
    if (!compatibilityInfo?.known) return true;
    const feature = compatibilityInfo.features?.find((item) => item.id === id);
    return feature ? feature.supported : true;
  };
  const unsupportedHint = (id: string) => {
    if (!compatibilityInfo?.known) return undefined;
    const feature = compatibilityInfo.features?.find((item) => item.id === id);
    if (!feature || feature.supported) return undefined;
    return `Requires sbx ≥ ${feature.min_version} (installed ${compatibilityInfo.version})`;
  };
  const workspacesUnsupported = !featureSupported("create.workspaces");
  const staticMcpUnsupported = !featureSupported("create.staticMcp");
  const staticMcpNoneUnsupported = !featureSupported("create.staticMcp.none");
  const skillsUnsupported = !featureSupported("create.skills");
  const kitArgsUnsupported = !featureSupported("create.kitArgs");
  const envFilesUnsupported = !featureSupported("create.envFiles");
  const staticMcpNoneTyped = staticMcpNoneUnsupported && splitList(staticMcp).includes("none");
  const staticMcpNoneHint = staticMcpNoneTyped ? unsupportedHint("create.staticMcp.none") : undefined;
  const agentGroups = useMemo(() => agentMenuGroups(AGENTS, kitItems.data ?? []), [kitItems.data]);
  const mixinGroups = useMemo(() => {
    const groups = new Map<string, KitItemView[]>();
    for (const item of kitItems.data ?? []) {
      if (item.kind === "sandbox" || item.kind === "workload") continue;
      const store = item.store_name || "—";
      groups.set(store, [...(groups.get(store) ?? []), item]);
    }
    return [...groups.entries()].sort(([left], [right]) => left.localeCompare(right));
  }, [kitItems.data]);
  const selectedKits = useMemo(() => splitLines(kits), [kits]);
  // Catalogue kits whose declared arguments drive the pre-filled rows: the
  // selected mixins and the agent when it is itself a kit reference.
  const selectedKitItems = useMemo(() => {
    const refs = new Set(selectedKits);
    if (agent) refs.add(agent);
    return (kitItems.data ?? []).filter((item) => refs.has(item.ref));
  }, [kitItems.data, selectedKits, agent]);

  const [jobId, setJobId] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const reported = useRef<string | null>(null);
  const job = useJob(jobId);
  const created = jobId !== null && job.status === "done";
  const logRef = useStickToBottom<HTMLPreElement>(job.output);
  const envIssue = useMemo(() => firstSecretEnvEntry(env), [env]);
  // Required kit arguments must be filled before creating; when the installed
  // sbx cannot take kit arguments they are not sent at all, so they cannot
  // block the create either.
  const missingRequiredKitArgs = useMemo(
    () =>
      kitArgsUnsupported
        ? []
        : kitArgs.filter((row) => row.required && row.key.trim() !== "" && row.value.trim() === ""),
    [kitArgs, kitArgsUnsupported],
  );
  const missingRequiredKitArgKeys = missingRequiredKitArgs.map((row) => row.key.trim());

  // Prefill one row per argument the selected kits declare, scoped as
  // <kit>.<arg> so it applies to that kit only, and keep manually added rows.
  useEffect(() => {
    setKitArgs((current) => {
      const manual = current.filter((row) => !row.auto);
      const previous = new Map(current.map((row) => [row.key, row]));
      const auto: KitArgRow[] = [];
      for (const item of selectedKitItems) {
        for (const [name, arg] of Object.entries(item.spec?.arguments ?? {})) {
          const key = `${item.name}.${name}`;
          const existing = previous.get(key);
          auto.push({
            id: existing?.id ?? newKitArgId(),
            key,
            value: existing ? existing.value : arg.default ?? "",
            required: Boolean(arg.required),
            description: arg.description ?? "",
            auto: true,
            defaultValue: arg.default ?? "",
          });
        }
      }
      return [...auto, ...manual];
    });
  }, [selectedKitItems]);

  function updateKitArg(index: number, patch: Partial<KitArgRow>) {
    setKitArgs((current) => current.map((row, i) => (i === index ? { ...row, ...patch } : row)));
  }

  useEffect(() => {
    if (jobId) setTab("progress");
  }, [jobId]);

  useEffect(() => {
    setLoadedSbxenvPath((current) => (current && !current.startsWith(workspaceSbxenvFolder) ? null : current));
    if (!open || workspaceSbxenvFolder === "" || typeof api.inspectWorkspaceSbxenv !== "function") {
      setSbxenvProbe(null);
      return;
    }
    let active = true;
    setSbxenvProbe(null);
    const timer = window.setTimeout(() => {
      api
        .inspectWorkspaceSbxenv(workspaceSbxenvFolder)
        .then((result) => {
          if (active) setSbxenvProbe(result);
        })
        .catch(() => {
          if (active) setSbxenvProbe(null);
        });
    }, 250);
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [open, workspaceSbxenvFolder]);

  const seeded = useRef(false);
  useEffect(() => {
    if (!open) {
      seeded.current = false;
      return;
    }
    if (seeded.current) return;
    seeded.current = true;
    if (initialTemplate) {
      setTemplate(initialTemplate);
      setTab("general");
    }
  }, [open, initialTemplate]);

  useEffect(() => {
    if (!jobId || job.status === "running" || reported.current === jobId) return;
    reported.current = jobId;
    setBusy(false);
    if (job.status === "error") {
      toast.push({ tone: "danger", title: "Create failed", body: job.error ?? "sbx create failed" });
      return;
    }
    toast.push({ tone: "success", title: "Sandbox created", body: name.trim() || undefined });
    void queryClient.invalidateQueries({ queryKey: queryKeys.sandboxes });
  }, [job.status, jobId, job.error, name, queryClient, toast]);

  function reset() {
    setTab("general");
    setAgent("claude");
    setWorkspaces(EMPTY_WORKSPACES);
    setName("");
    setCPUs("");
    setMemory("");
    setProfile("");
    setTemplate("");
    setKits("");
    setPublish("");
    setEnv("");
    setDenyNetwork("");
    setNetworkPolicy("");
    setClone(false);
    setAttachCaches(true);
    setKitArgs([]);
    setEnvFiles("");
    setSkillsMode("");
    setStaticMcp("");
    setSbxenvProbe(null);
    setLoadedSbxenvPath(null);
    setJobId(null);
    setBusy(false);
  }

  function loadWorkspaceSbxenv() {
    const values = sbxenvProbe?.values;
    if (!sbxenvProbe || !values) return;
    setAgent(values.agent);
    setName(values.name ?? "");
    const loadedWorkspaces = (values.workspaces ?? []).map((workspace) => ({
      path: workspace.path,
      target: workspace.target || undefined,
      read_only: workspace.read_only,
    }));
    setWorkspaces(loadedWorkspaces.length > 0 ? loadedWorkspaces : EMPTY_WORKSPACES);
    setClone(Boolean(values.clone));
    setKits((values.kits ?? []).join("\n"));
    setEnv((values.env ?? []).join("\n"));
    setPublish((values.publish ?? []).join("\n"));
    const loadedArgs: KitArgRow[] = [];
    for (const raw of values.kit_args ?? []) {
      const separator = raw.indexOf("=");
      const key = (separator < 0 ? raw : raw.slice(0, separator)).trim();
      if (!key) continue;
      loadedArgs.push({
        id: newKitArgId(),
        key,
        value: separator < 0 ? "" : raw.slice(separator + 1),
        auto: false,
      });
    }
    setKitArgs(loadedArgs);
    setLoadedSbxenvPath(sbxenvProbe.path);
    setTab("general");
    toast.push({ tone: "success", title: "Loaded sbxenv.yaml", body: sbxenvProbe.path });
  }

  function close() {
    if (busy) return;
    reset();
    onClose();
  }

  function toggleKit(ref: string) {
    setKits((current) => {
      const refs = splitLines(current);
      const next = refs.includes(ref) ? refs.filter((item) => item !== ref) : [...refs, ref];
      return next.join("\n");
    });
  }

  async function pickFolder(index: number) {
    try {
      const { path } = await api.fsPick(workspaces[index]?.path || undefined);
      if (path) {
        setWorkspaces((current) => current.map((workspace, i) => (i === index ? { ...workspace, path } : workspace)));
      }
    } catch (error) {
      toast.push({ tone: "warning", title: "Folder picker unavailable", body: errorMessage(error) });
    }
  }

  async function submit() {
    if (busy || created || missingRequiredKitArgs.length > 0) return;
    setBusy(true);
    const id = newJobId();
    jobHub.reset(id);
    reported.current = null;
    setJobId(id);
    // A row is only submitted when the user actually provided something: empty
    // rows and auto rows left at the kit's declared default would override the
    // kit's own default handling (and fail its required/enum/pattern checks).
    const submittedKitArgs = kitArgs
      .map((row) => ({ key: row.key.trim(), value: row.value, auto: row.auto, defaultValue: row.defaultValue }))
      .filter((row) => row.key !== "" && row.value.trim() !== "")
      .filter((row) => !row.auto || row.value.trim() !== (row.defaultValue ?? "").trim())
      .map((row) => `${row.key}=${row.value}`);

    const payload: CreateSandboxRequest = {
      agent,
      workspaces: workspaces
        .map((workspace) => {
          const path = workspace.path.trim();
          const entry: WorkspaceInput = { path, read_only: workspace.read_only };
          // A disabled target cannot be changed, so never send a stale one.
          if (!workspacesUnsupported && workspace.target) entry.target = workspace.target.trim();
          return entry;
        })
        .filter((workspace) => workspace.path !== ""),
      name: name.trim() || undefined,
      cpus: Number(cpus) || 0,
      memory: memory.trim() || undefined,
      profile: profile.trim() || undefined,
      template: template.trim() || undefined,
      kits: splitLines(kits),
      publish: splitList(publish),
      env: splitLines(env),
      deny_network: splitList(denyNetwork),
      network_policy: networkPolicy || undefined,
      clone,
      attach_caches: attachCaches,
      job_id: id,
    };
    // Fields disabled by an unsupported installed sbx are omitted entirely so
    // the backend never refuses the create on a flag it cannot run.
    if (!kitArgsUnsupported) payload.kit_args = submittedKitArgs;
    if (!envFilesUnsupported) payload.env_files = splitLines(envFiles);
    if (!skillsUnsupported) payload.skills_mode = skillsMode || undefined;
    if (!staticMcpUnsupported) payload.static_mcp = splitList(staticMcp);

    try {
      await api.createSandbox(payload);
    } catch (error) {
      reported.current = id;
      const message = errorMessage(error);
      jobHub.dispatch(id, { kind: "done", error: message });
      setBusy(false);
      toast.push({ tone: "danger", title: "Create failed", body: message });
    }
  }

  return (
    <Modal
      open={open}
      onClose={close}
      title="New sandbox"
      description="Every `sbx create` option is one tab away; the output streams in the Progress tab."
      size="lg"
      footer={
        created ? (
          <Button variant="primary" onClick={close}>
            Close
          </Button>
        ) : (
          <>
            <Button variant="ghost" onClick={close} disabled={busy}>
              Cancel
            </Button>
            <Button
              variant="primary"
              onClick={submit}
              loading={busy}
              disabled={!agent || envIssue !== null || staticMcpNoneTyped || missingRequiredKitArgs.length > 0}
            >
              Create
            </Button>
          </>
        )
      }
    >
      <div className="flex flex-col gap-5">
        <Tabs
          tabs={[
            { id: "general", label: "General" },
            { id: "resources", label: "Resources" },
            { id: "network", label: "Network" },
            { id: "options", label: "Options" },
            { id: "advanced", label: "Advanced" },
            ...(jobId ? [{ id: "progress", label: "Progress" }] : []),
          ]}
          active={tab}
          onChange={setTab}
        />

        {tab === "general" ? (
          <div className="flex flex-col gap-5">
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="Agent" htmlFor="cs-agent" hint="A built-in agent or an agent kit from your repositories.">
                <MenuSelect
                  id="cs-agent"
                  groups={agentGroups}
                  value={agent}
                  onChange={setAgent}
                  placeholder="Choose an agent…"
                  searchPlaceholder="Search agents and kits…"
                  emptyLabel="No agent available."
                />
              </Field>
              <Field label="Name (optional)" htmlFor="cs-name" hint="Auto-generated when left empty.">
                <Input id="cs-name" value={name} onChange={(event) => setName(event.target.value)} placeholder="my-sandbox" />
              </Field>
              <Field label="Template (optional)" htmlFor="cs-template" hint="Base image for the sandbox; pick a local template or type any reference.">
                <Input
                  id="cs-template"
                  value={template}
                  onChange={(event) => setTemplate(event.target.value)}
                  placeholder="myimage:v1.0"
                />
              </Field>
              <Field label="Policy profile (optional)" htmlFor="cs-profile" hint="sbx --profile name, not the UI profiles.">
                <Input id="cs-profile" value={profile} onChange={(event) => setProfile(event.target.value)} />
              </Field>
            </div>

            {(templates.data ?? []).length > 0 ? (
              <div className="flex flex-col gap-2">
                <span className="text-xs font-medium text-muted">Local templates</span>
                <div className="flex flex-wrap gap-1.5">
                  {(templates.data ?? []).map((item) => {
                    const reference = templateReference(item);
                    const selected = template === reference;
                    return (
                      <button
                        key={item.id}
                        type="button"
                        aria-pressed={selected}
                        onClick={() => setTemplate(selected ? "" : reference)}
                        className={cn(
                          "rounded-sm border px-2 py-1 font-mono text-xs transition-colors",
                          selected
                            ? "border-accent/40 bg-accent-soft text-accent"
                            : "border-border bg-canvas text-muted hover:border-accent hover:text-accent",
                        )}
                      >
                        {reference}
                      </button>
                    );
                  })}
                </div>
              </div>
            ) : null}

            <div className="flex flex-col gap-2">
              <span className="text-xs font-medium text-muted">Workspaces</span>
              {workspaces.map((workspace, index) => (
                <div key={index} className="flex items-center gap-2">
                  <Input
                    aria-label="Host path"
                    value={workspace.path}
                    onChange={(event) =>
                      setWorkspaces((current) =>
                        current.map((item, i) => (i === index ? { ...item, path: event.target.value } : item)),
                      )
                    }
                    placeholder="/absolute/host/path"
                    className="min-w-0 flex-1 font-mono text-xs"
                  />
                  <Input
                    aria-label="Container target"
                    value={workspace.target ?? ""}
                    onChange={(event) =>
                      setWorkspaces((current) =>
                        current.map((item, i) => (i === index ? { ...item, target: event.target.value } : item)),
                      )
                    }
                    placeholder="container target (optional)"
                    className="min-w-0 shrink grow-0 basis-56 font-mono text-xs"
                    disabled={workspacesUnsupported}
                    title={workspacesUnsupported ? unsupportedHint("create.workspaces") : undefined}
                  />
                  <Button size="icon" variant="ghost" title="Choose folder…" onClick={() => void pickFolder(index)}>
                    <IconFolder className="size-3.5" />
                  </Button>
                  <CheckboxField
                    label="ro"
                    checked={workspace.read_only}
                    onChange={(read_only) =>
                      setWorkspaces((current) => current.map((item, i) => (i === index ? { ...item, read_only } : item)))
                    }
                  />
                  <Button
                    size="icon"
                    variant="ghost"
                    title="Remove workspace"
                    disabled={workspaces.length === 1}
                    onClick={() => setWorkspaces((current) => current.filter((_, i) => i !== index))}
                  >
                    <IconTrash className="size-3.5" />
                  </Button>
                </div>
              ))}
              <div>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => setWorkspaces((current) => [...current, { path: "", read_only: false }])}
                >
                  <IconPlus className="size-3.5" /> Add workspace
                </Button>
              </div>
              {sbxenvProbe?.exists ? (
                <div
                  role="status"
                  className="flex flex-wrap items-center gap-3 rounded-sm border border-warning/40 bg-warning-soft px-3 py-2 text-xs"
                >
                  <span className="flex-1 text-warning">
                    {sbxenvProbe.error
                      ? `sbxenv.yaml already exists in ${sbxenvProbe.folder} but could not be read: ${sbxenvProbe.error}`
                      : loadedSbxenvPath === sbxenvProbe.path
                        ? `Loaded ${sbxenvProbe.path}. The existing file will be left untouched.`
                        : `sbxenv.yaml already exists in ${sbxenvProbe.folder}. Load it instead of replacing it — creating the sandbox will not overwrite it.`}
                  </span>
                  {!sbxenvProbe.error && sbxenvProbe.values ? (
                    <Button size="sm" variant="outline" onClick={loadWorkspaceSbxenv}>
                      Load sbxenv.yaml
                    </Button>
                  ) : null}
                </div>
              ) : null}
              {workspacesUnsupported ? (
                <p className="text-2xs text-warning">{unsupportedHint("create.workspaces")}</p>
              ) : null}
            </div>

            <div className="flex flex-col gap-2">
              <Field
                label="Kit mixins (optional)"
                htmlFor="cs-kits"
                hint="One reference per line: git+https://…, a ZIP path, a directory or an OCI reference (`sbx create --kit`)."
              >
                <TextArea
                  id="cs-kits"
                  rows={4}
                  value={kits}
                  onChange={(event) => setKits(event.target.value)}
                  placeholder={"git+https://github.com/docker/sbx-kits-contrib#dir=code-server&ref=main"}
                />
              </Field>
              {mixinGroups.length > 0 ? (
                <div className="rounded-sm border border-border">
                  <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-3 py-1.5">
                    <span className="text-2xs font-medium tracking-wide text-faint uppercase">
                      From your repositories · {selectedKits.length} selected
                    </span>
                    <Link to="/kits" className="text-xs text-accent hover:underline">
                      Manage kits
                    </Link>
                  </div>
                  <div className="max-h-56 overflow-y-auto p-3">
                    {mixinGroups.map(([store, items]) => (
                      <div key={store} className="mb-3 last:mb-0">
                        <div className="mb-1.5 text-2xs font-semibold tracking-wide text-faint uppercase">{store}</div>
                        <div className="flex flex-col gap-1.5">
                          {items.map((item) => (
                            <Checkbox
                              key={item.ref}
                              checked={selectedKits.includes(item.ref)}
                              onChange={() => toggleKit(item.ref)}
                              label={
                                <span className="inline-flex items-center gap-2">
                                  <span>{item.display_name || item.name}</span>
                                  {item.version ? <span className="text-faint">v{item.version}</span> : null}
                                </span>
                              }
                            />
                          ))}
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              ) : null}
            </div>
          </div>
        ) : null}

        {tab === "resources" ? (
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="CPUs (optional)" htmlFor="cs-cpus" hint="0 = auto (all host CPUs).">
              <Input
                id="cs-cpus"
                type="number"
                min={0}
                value={cpus}
                onChange={(event) => setCPUs(event.target.value)}
                placeholder="0"
              />
            </Field>
            <Field label="Memory (optional)" htmlFor="cs-memory" hint="e.g. 4g. Defaults to 2 CPUs / 4 GiB.">
              <Input id="cs-memory" value={memory} onChange={(event) => setMemory(event.target.value)} placeholder="4g" />
            </Field>
          </div>
        ) : null}


        {tab === "network" ? (
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label="Network policy"
              htmlFor="cs-network-policy"
              hint="Open allows every host; Balanced keeps the sbx preset and kit rules; Closed denies all egress. Empty inherits the daemon preset."
            >
              <Select
                id="cs-network-policy"
                value={networkPolicy}
                onChange={(event) => setNetworkPolicy(event.target.value)}
              >
                {NETWORK_POLICIES.map((policy) => (
                  <option key={policy.value} value={policy.value}>
                    {policy.label}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="Published ports" htmlFor="cs-publish" hint="One per line, e.g. 8080:80 or 127.0.0.1:3000:3000/tcp.">
              <TextArea
                id="cs-publish"
                rows={4}
                value={publish}
                onChange={(event) => setPublish(event.target.value)}
                placeholder={"8080:80"}
              />
            </Field>
            <Field label="Denied network" htmlFor="cs-deny" hint="Egress host patterns denied at creation.">
              <TextArea
                id="cs-deny"
                rows={4}
                value={denyNetwork}
                onChange={(event) => setDenyNetwork(event.target.value)}
                placeholder={"telemetry.example.com"}
              />
            </Field>
          </div>
        ) : null}

        {tab === "options" ? (
          <div className="flex flex-col gap-4">
            <Field
              label="Environment"
              htmlFor="cs-env"
              hint="One KEY=VALUE per line. Values are written in clear to spec.yaml: keep secrets in the Secrets page and enter the bare KEY to read them from the host environment."
            >
              <TextArea
                id="cs-env"
                rows={4}
                value={env}
                onChange={(event) => setEnv(event.target.value)}
                placeholder={"NODE_ENV=development"}
                aria-invalid={envIssue ? true : undefined}
                className={envIssue ? "border-danger" : undefined}
              />
            </Field>
            {envIssue ? (
              <p className="text-xs text-danger">
                {envIssue.key} looks like a secret ({envIssue.reason}). Store it from the Secrets page and use the bare{" "}
                {envIssue.key} form instead.
              </p>
            ) : null}
            <div className="flex flex-col gap-3">
              <CheckboxField
                label="Clone the Git repository in-container"
                hint="Commits come back through the sandbox-<name> git remote."
                checked={clone}
                onChange={setClone}
              />
              <CheckboxField
                label="Attach shared caches"
                hint="Mounts caches flagged auto-attach in Settings, plus the caches defaulted by the assigned profiles."
                checked={attachCaches}
                onChange={setAttachCaches}
              />
            </div>
          </div>
        ) : null}

        {tab === "advanced" ? (
          <div className="flex flex-col gap-5">
            <div className="flex flex-col gap-2">
              <span className="text-xs font-medium text-muted">Kit arguments</span>
              <span className="text-2xs text-faint">
                One row per argument the kit declares. A bare name applies to every kit; kit.name targets one kit.
                Selecting a kit below pre-fills its declared arguments.
              </span>
              {kitArgsUnsupported ? (
                <p className="text-2xs text-warning">{unsupportedHint("create.kitArgs")}</p>
              ) : null}
              {kitArgs.length === 0 ? (
                <p className="text-xs text-faint">No kit argument. Select a kit mixin or add a row.</p>
              ) : null}
              {kitArgs.map((row, index) => (
                <div key={row.id} className="flex flex-col gap-1">
                  <div className="flex items-center gap-2">
                    <Input
                      value={row.key}
                      onChange={(event) => updateKitArg(index, { key: event.target.value })}
                      placeholder="name or kit.name"
                      aria-label={`Kit argument ${index + 1} name`}
                      className="flex-1 font-mono text-xs"
                      disabled={kitArgsUnsupported}
                    />
                    <Input
                      value={row.value}
                      onChange={(event) => updateKitArg(index, { value: event.target.value })}
                      placeholder="value"
                      aria-label={`Kit argument ${index + 1} value`}
                      className="flex-1 font-mono text-xs"
                      disabled={kitArgsUnsupported}
                    />
                    {row.required ? <span className="text-2xs text-danger">required</span> : null}
                    <Button
                      size="icon"
                      variant="ghost"
                      title="Remove kit argument"
                      onClick={() => setKitArgs((current) => current.filter((_, i) => i !== index))}
                    >
                      <IconTrash className="size-3.5" />
                    </Button>
                  </div>
                  {row.description ? <span className="pl-1 text-2xs text-faint">{row.description}</span> : null}
                </div>
              ))}
              {missingRequiredKitArgs.length > 0 ? (
                <p className="text-2xs text-danger" role="alert">
                  Fill the required kit argument{missingRequiredKitArgs.length === 1 ? "" : "s"}:{" "}
                  {missingRequiredKitArgKeys.join(", ")}
                </p>
              ) : null}
              <div>
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={kitArgsUnsupported}
                  onClick={() => setKitArgs((current) => [...current, { id: newKitArgId(), key: "", value: "", auto: false }])}
                >
                  <IconPlus className="size-3.5" /> Add argument
                </Button>
              </div>
            </div>

            <Field
              label="Environment files (optional)"
              htmlFor="cs-env-files"
              hint="One path per line. Env vars are read from these files at create, keeping secrets out of spec.yaml."
            >
              <TextArea
                id="cs-env-files"
                rows={3}
                value={envFiles}
                onChange={(event) => setEnvFiles(event.target.value)}
                placeholder={"/home/you/.env"}
                disabled={envFilesUnsupported}
              />
            </Field>
            {envFilesUnsupported ? (
              <p className="text-2xs text-warning">{unsupportedHint("create.envFiles")}</p>
            ) : null}

            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="Skills mode" htmlFor="cs-skills" hint="Shared skills store mount mode; sbx default when unset.">
                <Select
                  id="cs-skills"
                  value={skillsMode}
                  onChange={(event) => setSkillsMode(event.target.value)}
                  disabled={skillsUnsupported}
                >
                  {SKILLS_MODES.map((mode) => (
                    <option key={mode.value} value={mode.value}>
                      {mode.label}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field
                label="Static MCP servers (optional)"
                htmlFor="cs-static-mcp"
                hint="Comma-separated fixed MCP set chosen at creation; `none` is allowed."
              >
                <Input
                  id="cs-static-mcp"
                  value={staticMcp}
                  onChange={(event) => setStaticMcp(event.target.value)}
                  placeholder="notion, atlassian"
                  disabled={staticMcpUnsupported}
                  aria-invalid={staticMcpNoneTyped ? true : undefined}
                  className={staticMcpNoneTyped ? "border-warning" : undefined}
                />
              </Field>
            </div>
            {skillsUnsupported ? (
              <p className="text-2xs text-warning">{unsupportedHint("create.skills")}</p>
            ) : null}
            {staticMcpUnsupported ? (
              <p className="text-2xs text-warning">{unsupportedHint("create.staticMcp")}</p>
            ) : null}
            {staticMcpNoneHint ? <p className="text-2xs text-warning">{staticMcpNoneHint}</p> : null}
          </div>
        ) : null}

        {tab === "progress" && jobId ? (
          <div className="flex flex-col gap-1.5">
            <span className="text-xs font-medium text-muted">
              {job.status === "running" ? "Creating the sandbox…" : job.status === "error" ? "Creation failed." : "Done."}
            </span>
            <LogView text={job.output} empty="Waiting for output…" autoScrollRef={logRef} className="max-h-80" />
          </div>
        ) : null}
      </div>
    </Modal>
  );
}
