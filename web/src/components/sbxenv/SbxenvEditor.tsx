import { useEffect, useMemo, useState } from "react";
import type {
  KitItemView,
  SbxenvArgForm,
  SbxenvBindingForm,
  SbxenvForm,
  SbxenvKitForm,
  SbxenvLifecycleCommandForm,
  SbxenvLifecycleForm,
  SbxenvMCPServerForm,
  SbxenvPortForm,
  SbxenvRegistryForm,
  SbxenvSecretForm,
  SbxenvSecretSourceForm,
} from "@/types";
import { Button, Checkbox, ComboBox, Field, IconPlus, IconTrash, Input, Select, Tabs, TextArea } from "@/components/ui";
import { splitLines } from "@/lib/format";

export function emptySbxenvForm(): SbxenvForm {
  return {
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
}

export function normalizeSbxenvForm(input: SbxenvForm): SbxenvForm {
  const base = emptySbxenvForm();
  return {
    ...base,
    ...input,
    args: input.args ?? [],
    entrypoint: input.entrypoint ?? [],
    cmd: input.cmd ?? [],
    kits: (input.kits ?? []).map((kit) => ({ ...kit, args: kit.args ?? [] })),
    workspace: input.workspace ?? null,
    additionalWorkspaces: input.additionalWorkspaces ?? [],
    mounts: input.mounts ?? [],
    env: input.env ?? [],
    sandboxOptions: { ...base.sandboxOptions!, ...(input.sandboxOptions ?? {}) },
    secrets: (input.secrets ?? []).map((secret) => ({ ...secret })),
    bindings: (input.bindings ?? []).map((binding) => ({
      ...binding,
      apiKeyDomains: binding.apiKeyDomains ?? [],
      oauthDomains: binding.oauthDomains ?? [],
    })),
    registries: (input.registries ?? []).map((registry) => ({
      ...registry,
      secret: { ...emptySecretSource(), ...registry.secret },
      username: registry.username ? { ...emptySecretSource(), ...registry.username } : null,
    })),
    mcp: { servers: (input.mcp?.servers ?? []).map((server) => ({ ...server, args: server.args ?? [] })) },
    ports: input.ports ?? [],
    lifecycle: {
      initialize: input.lifecycle?.initialize ?? [],
      postCreate: input.lifecycle?.postCreate ?? [],
      preRemove: input.lifecycle?.preRemove ?? [],
    },
  };
}

export const KNOWN_SBX_AGENTS = [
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
  "aider",
  "amp",
  "crush",
  "goose",
];

function emptySecretSource(): SbxenvSecretSourceForm {
  return { ref: "", command: "", value: "", noVerify: false, refresh: "", backend: "", snapshot: false };
}

function emptyKit(): SbxenvKitForm {
  return { source: "", args: [] };
}

function emptyArg(): SbxenvArgForm {
  return { name: "", description: "", default: null, required: false, pattern: "", enum: [] };
}

function emptySecret(): SbxenvSecretForm {
  return { service: "", ...emptySecretSource() };
}

function emptyBinding(): SbxenvBindingForm {
  return { service: "", apiKeyDomains: [], oauthDomains: [] };
}

function emptyRegistry(): SbxenvRegistryForm {
  return { host: "", secret: emptySecretSource(), username: null };
}

function emptyMCP(): SbxenvMCPServerForm {
  return { name: "", url: "", command: "", args: [] };
}

function emptyPort(): SbxenvPortForm {
  return { sandbox: 0, host: 0, protocol: "", hostIP: "" };
}

function emptyLifecycleCommand(): SbxenvLifecycleCommandForm {
  return { name: "", command: "", workdir: "", timeout: "" };
}

function updateAt<T>(list: T[] | null | undefined, index: number, patch: Partial<T>): T[] {
  const copy = [...(list ?? [])];
  copy[index] = { ...copy[index], ...patch };
  return copy;
}

function removeAt<T>(list: T[] | null | undefined, index: number): T[] {
  return (list ?? []).filter((_, i) => i !== index);
}

function append<T>(list: T[] | null | undefined, item: T): T[] {
  return [...(list ?? []), item];
}

function boolValue(value: boolean | null | undefined): string {
  if (value === null || value === undefined) return "";
  return value ? "true" : "false";
}

function parseBoolValue(value: string): boolean | null {
  if (value === "true") return true;
  if (value === "false") return false;
  return null;
}

function RemoveButton({ onClick, label }: { onClick: () => void; label?: string }) {
  return (
    <Button size="icon" variant="ghost" title={label ?? "Remove"} aria-label={label ?? "Remove"} onClick={onClick}>
      <IconTrash className="size-3.5 text-danger" />
    </Button>
  );
}

function AddRowButton({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <div>
      <Button size="sm" variant="ghost" onClick={onClick}>
        <IconPlus className="size-3.5" /> {label}
      </Button>
    </div>
  );
}

function RowCard({ children, onRemove }: { children: React.ReactNode; onRemove: () => void }) {
  return (
    <div className="flex items-start gap-2 rounded-sm border border-border bg-canvas/40 p-2.5">
      <div className="grid min-w-0 flex-1 gap-2">{children}</div>
      <RemoveButton onClick={onRemove} />
    </div>
  );
}

type SecretSourceMode = "ref" | "command" | "value";

function secretSourceMode(value: SbxenvSecretSourceForm): SecretSourceMode {
  if (value.command.trim() !== "") return "command";
  if (value.ref.trim() !== "") return "ref";
  if (value.value !== "") return "value";
  return "ref";
}

function SecretSourceFields({
  value,
  prefix,
  onChange,
}: {
  value: SbxenvSecretSourceForm;
  prefix: string;
  onChange: (patch: Partial<SbxenvSecretSourceForm>) => void;
}) {
  const [mode, setMode] = useState<SecretSourceMode>(() => secretSourceMode(value));
  useEffect(() => {
    if (value.command.trim() !== "") setMode("command");
    else if (value.ref.trim() !== "") setMode("ref");
    else if (value.value !== "") setMode("value");
  }, [value.command, value.ref, value.value]);
  function chooseMode(next: SecretSourceMode) {
    if (next === mode) return;
    setMode(next);
    onChange({
      ref: next === "ref" ? value.ref : "",
      command: next === "command" ? value.command : "",
      value: next === "value" ? value.value : "",
      noVerify: next === "value" ? false : value.noVerify,
      refresh: next === "value" ? "" : value.refresh,
      backend: next === "value" ? "" : value.backend,
      snapshot: next === "value" ? false : value.snapshot,
    });
  }
  return (
    <div className="grid gap-2 sm:grid-cols-2">
      <Field label="Secret source" htmlFor={`${prefix}-mode`} hint="Choose one source: command or secret, never both.">
        <Select
          id={`${prefix}-mode`}
          value={mode}
          onChange={(e) => chooseMode(e.target.value as SecretSourceMode)}
        >
          <option value="ref">Secret (ref)</option>
          <option value="command">Command</option>
          <option value="value">Value (literal)</option>
        </Select>
      </Field>
      {mode === "ref" ? (
        <Field label="Ref" htmlFor={`${prefix}-ref`} hint="Vault/cloud reference resolved at use time.">
          <Input
            id={`${prefix}-ref`}
            value={value.ref}
            onChange={(e) => onChange({ ref: e.target.value })}
            placeholder="op://Vault/item/field"
          />
        </Field>
      ) : null}
      {mode === "command" ? (
        <Field label="Command" htmlFor={`${prefix}-command`} hint="Host command whose stdout is the secret.">
          <Input
            id={`${prefix}-command`}
            value={value.command}
            onChange={(e) => onChange({ command: e.target.value })}
            placeholder="gh auth token"
          />
        </Field>
      ) : null}
      {mode === "value" ? (
        <Field label="Value" htmlFor={`${prefix}-value`} hint="Literal value — avoid committing real secrets.">
          <Input
            id={`${prefix}-value`}
            type="password"
            value={value.value}
            onChange={(e) => onChange({ value: e.target.value })}
          />
        </Field>
      ) : null}
      {mode !== "value" ? (
        <>
          <Field label="Refresh" htmlFor={`${prefix}-refresh`} hint="Re-resolution policy, e.g. on-demand or 55m.">
            <Input
              id={`${prefix}-refresh`}
              value={value.refresh}
              onChange={(e) => onChange({ refresh: e.target.value })}
            />
          </Field>
          <Field label="Backend" htmlFor={`${prefix}-backend`}>
            <Select
              id={`${prefix}-backend`}
              value={value.backend}
              onChange={(e) => onChange({ backend: e.target.value })}
            >
              <option value="">default</option>
              <option value="sdk">sdk</option>
              <option value="cli">cli</option>
            </Select>
          </Field>
          <div className="flex items-center gap-4 pt-5">
            <Checkbox label="No verify" checked={value.noVerify} onChange={(checked) => onChange({ noVerify: checked })} />
            <Checkbox label="Snapshot" checked={value.snapshot} onChange={(checked) => onChange({ snapshot: checked })} />
          </div>
        </>
      ) : null}
    </div>
  );
}

function LifecyclePhase({
  title,
  rows,
  onChange,
}: {
  title: string;
  rows: SbxenvLifecycleCommandForm[] | null | undefined;
  onChange: (rows: SbxenvLifecycleCommandForm[]) => void;
}) {
  const list = rows ?? [];
  return (
    <div className="flex flex-col gap-2">
      <h3 className="text-xs font-semibold tracking-wide text-faint uppercase">{title}</h3>
      {list.map((cmd, index) => (
        <RowCard key={index} onRemove={() => onChange(removeAt(list, index))}>
          <div className="grid gap-2 sm:grid-cols-2">
            <Field label="Lifecycle name" htmlFor={`life-${title}-${index}-name`}>
              <Input
                id={`life-${title}-${index}-name`}
                value={cmd.name}
                onChange={(e) => onChange(updateAt(list, index, { name: e.target.value }))}
                placeholder="Fetch fixtures"
              />
            </Field>
            <Field label="Workdir" htmlFor={`life-${title}-${index}-workdir`} hint="Default: project directory.">
              <Input
                id={`life-${title}-${index}-workdir`}
                value={cmd.workdir}
                onChange={(e) => onChange(updateAt(list, index, { workdir: e.target.value }))}
                placeholder="."
              />
            </Field>
            <Field label="Lifecycle command" htmlFor={`life-${title}-${index}-command`} className="sm:col-span-2">
              <Input
                id={`life-${title}-${index}-command`}
                value={cmd.command}
                onChange={(e) => onChange(updateAt(list, index, { command: e.target.value }))}
                placeholder="echo ready"
              />
            </Field>
            <Field label="Timeout" htmlFor={`life-${title}-${index}-timeout`} hint="e.g. 5m; empty = unbounded.">
              <Input
                id={`life-${title}-${index}-timeout`}
                value={cmd.timeout}
                onChange={(e) => onChange(updateAt(list, index, { timeout: e.target.value }))}
              />
            </Field>
          </div>
        </RowCard>
      ))}
      <AddRowButton
        label={`Add ${title.toLowerCase()} command`}
        onClick={() => onChange(append(list, emptyLifecycleCommand()))}
      />
    </div>
  );
}

export function SbxenvEditor({
  doc,
  onChange,
  knownKits = [],
}: {
  doc: SbxenvForm;
  onChange: (next: SbxenvForm) => void;
  knownKits?: KitItemView[];
}) {
  const [tab, setTab] = useState("general");
  const kitOptions = useMemo(() => {
    const rows = new Map<string, { value: string; label: string; description?: string; keywords?: string }>();
    for (const item of knownKits) {
      if (!item.ref || rows.has(item.ref)) continue;
      rows.set(item.ref, {
        value: item.ref,
        label: item.display_name || item.name,
        description: [item.kind, item.store_name, item.version ? `v${item.version}` : ""]
          .filter(Boolean)
          .join(" · "),
        keywords: [
          item.store,
          item.store_name,
          item.kind,
          item.name,
          item.display_name,
          item.description,
          item.requires_agent,
          item.ref,
        ].join(" "),
      });
    }
    return [...rows.values()];
  }, [knownKits]);
  const agentOptions = useMemo(() => {
    const rows = new Map<string, { value: string; label: string; description?: string; keywords?: string }>();
    for (const agent of KNOWN_SBX_AGENTS) {
      rows.set(agent, { value: agent, label: agent, description: "Built-in sbx agent", keywords: `agent sbx ${agent}` });
    }
    for (const item of knownKits) {
      if (item.kind !== "sandbox" && item.kind !== "workload") continue;
      const handle = item.name.trim();
      if (!handle || rows.has(handle)) continue;
      rows.set(handle, {
        value: handle,
        label: item.display_name || handle,
        description: ["Workload kit", item.store_name].filter(Boolean).join(" · "),
        keywords: `${item.name} ${item.display_name} ${item.store_name} ${item.description} workload agent`,
      });
    }
    return [...rows.values()];
  }, [knownKits]);
  const patch = (partial: Partial<SbxenvForm>) => onChange({ ...doc, ...partial });
  const options = doc.sandboxOptions ?? emptySbxenvForm().sandboxOptions!;
  const patchOptions = (partial: Partial<typeof options>) => patch({ sandboxOptions: { ...options, ...partial } });
  const lifecycle: SbxenvLifecycleForm = doc.lifecycle ?? { initialize: [], postCreate: [], preRemove: [] };

  return (
    <div className="flex flex-col gap-4">
      <Tabs
        tabs={[
          { id: "general", label: "General" },
          { id: "kits", label: "Kits & args", count: (doc.kits ?? []).length + (doc.args ?? []).length },
          { id: "environment", label: "Environment & options" },
          { id: "credentials", label: "Credentials & MCP" },
          { id: "lifecycle", label: "Lifecycle" },
        ]}
        active={tab}
        onChange={setTab}
      />

      {tab === "general" ? (
        <div className="flex flex-col gap-5">
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Name" htmlFor="sbx-name" hint="Sandbox name and secret scope. Empty lets sbx derive one.">
              <Input id="sbx-name" value={doc.name} onChange={(e) => patch({ name: e.target.value })} placeholder="my-sandbox" />
            </Field>
            <Field label="Agent" htmlFor="sbx-agent" hint="Pick a built-in/workload agent or type any custom handle.">
              <ComboBox
                id="sbx-agent"
                value={doc.agent}
                options={agentOptions}
                onChange={(next) => patch({ agent: next })}
                placeholder="claude"
                emptyLabel="No matching agent. You can type any handle."
                freeTextHint="No matching known agent — free text is kept as the agent."
              />
            </Field>
            <Field label="Entrypoint (one arg per line)" htmlFor="sbx-entrypoint" hint="Replaces the agent entrypoint; empty uses its default.">
              <TextArea
                id="sbx-entrypoint"
                rows={2}
                value={(doc.entrypoint ?? []).join("\n")}
                onChange={(e) => patch({ entrypoint: splitLines(e.target.value), entrypointPresent: true })}
              />
            </Field>
            <Field label="Cmd (one arg per line)" htmlFor="sbx-cmd" hint="Replaces the default command; empty uses its default.">
              <TextArea
                id="sbx-cmd"
                rows={2}
                value={(doc.cmd ?? []).join("\n")}
                onChange={(e) => patch({ cmd: splitLines(e.target.value), cmdPresent: true })}
              />
            </Field>
          </div>

          <div className="flex flex-col gap-2">
            <h3 className="text-xs font-semibold tracking-wide text-faint uppercase">Primary workspace</h3>
            <div className="grid gap-3 sm:grid-cols-[1fr_auto]">
              <Field label="Workspace path" htmlFor="sbx-workspace">
                <Input
                  id="sbx-workspace"
                  value={doc.workspace?.path ?? ""}
                  onChange={(e) =>
                    patch({ workspace: { path: e.target.value, clone: doc.workspace?.clone ?? false } })
                  }
                  placeholder="."
                />
              </Field>
              <div className="pt-6">
                <Checkbox
                  label="Clone workspace"
                  checked={doc.workspace?.clone ?? false}
                  onChange={(checked) => patch({ workspace: { path: doc.workspace?.path ?? ".", clone: checked } })}
                />
              </div>
            </div>
          </div>

          <div className="flex flex-col gap-2">
            <h3 className="text-xs font-semibold tracking-wide text-faint uppercase">Additional workspaces</h3>
            {(doc.additionalWorkspaces ?? []).map((ws, index) => (
              <RowCard key={index} onRemove={() => patch({ additionalWorkspaces: removeAt(doc.additionalWorkspaces, index) })}>
                <div className="grid gap-2 sm:grid-cols-3">
                  <Field label="Workspace path" htmlFor={`add-ws-path-${index}`}>
                    <Input
                      id={`add-ws-path-${index}`}
                      value={ws.path}
                      onChange={(e) => patch({ additionalWorkspaces: updateAt(doc.additionalWorkspaces, index, { path: e.target.value }) })}
                      placeholder="./docs"
                    />
                  </Field>
                  <Field label="Target" htmlFor={`add-ws-target-${index}`}>
                    <Input
                      id={`add-ws-target-${index}`}
                      value={ws.target}
                      onChange={(e) => patch({ additionalWorkspaces: updateAt(doc.additionalWorkspaces, index, { target: e.target.value }) })}
                      placeholder="/docs"
                    />
                  </Field>
                  <div className="pt-6">
                    <Checkbox
                      label="Read-only"
                      checked={ws.readOnly}
                      onChange={(checked) =>
                        patch({ additionalWorkspaces: updateAt(doc.additionalWorkspaces, index, { readOnly: checked }) })
                      }
                    />
                  </div>
                </div>
              </RowCard>
            ))}
            <AddRowButton
              label="Add workspace"
              onClick={() =>
                patch({ additionalWorkspaces: append(doc.additionalWorkspaces, { path: "", target: "", readOnly: false }) })
              }
            />
          </div>

          <div className="flex flex-col gap-2">
            <h3 className="text-xs font-semibold tracking-wide text-faint uppercase">Mounts (sandbox path → host directory)</h3>
            {(doc.mounts ?? []).map((mount, index) => (
              <RowCard key={index} onRemove={() => patch({ mounts: removeAt(doc.mounts, index) })}>
                <div className="grid gap-2 sm:grid-cols-2">
                  <Field label="Sandbox path" htmlFor={`mount-target-${index}`}>
                    <Input
                      id={`mount-target-${index}`}
                      value={mount.target}
                      onChange={(e) => patch({ mounts: updateAt(doc.mounts, index, { target: e.target.value }) })}
                      placeholder="/var/lib/data"
                    />
                  </Field>
                  <Field label="Host directory" htmlFor={`mount-host-${index}`}>
                    <Input
                      id={`mount-host-${index}`}
                      value={mount.hostPath}
                      onChange={(e) => patch({ mounts: updateAt(doc.mounts, index, { hostPath: e.target.value }) })}
                      placeholder="/home/you/data"
                    />
                  </Field>
                </div>
              </RowCard>
            ))}
            <AddRowButton label="Add mount" onClick={() => patch({ mounts: append(doc.mounts, { target: "", hostPath: "" }) })} />
          </div>
        </div>
      ) : null}

      {tab === "kits" ? (
        <div className="flex flex-col gap-5">
          <div className="flex flex-col gap-2">
            <h3 className="text-xs font-semibold tracking-wide text-faint uppercase">Kits</h3>
            {(doc.kits ?? []).map((kit, index) => (
              <RowCard key={index} onRemove={() => patch({ kits: removeAt(doc.kits, index) })}>
                <Field label="Kit source" htmlFor={`kit-source-${index}`} hint="Pick a known kit or type any OCI/./local/.zip/git+ reference.">
                  <ComboBox
                    id={`kit-source-${index}`}
                    value={kit.source}
                    options={kitOptions}
                    onChange={(next) => patch({ kits: updateAt(doc.kits, index, { source: next }) })}
                    placeholder="sbx/codex:1.2.3"
                    emptyLabel="No matching known kit. You can type any reference."
                    freeTextHint="No matching known kit — free text is kept as the kit source."
                  />
                </Field>
                <div className="flex flex-col gap-1.5">
                  <span className="text-2xs font-medium tracking-wide text-faint uppercase">Kit arguments</span>
                  {(kit.args ?? []).map((arg, argIndex) => (
                    <div key={argIndex} className="flex items-center gap-2">
                      <Input
                        aria-label="Kit argument name"
                        value={arg.name}
                        onChange={(e) =>
                          patch({
                            kits: updateAt(doc.kits, index, {
                              args: updateAt(kit.args, argIndex, { name: e.target.value }),
                            }),
                          })
                        }
                        placeholder="name"
                      />
                      <Input
                        aria-label="Kit argument value"
                        value={arg.value}
                        onChange={(e) =>
                          patch({
                            kits: updateAt(doc.kits, index, {
                              args: updateAt(kit.args, argIndex, { value: e.target.value }),
                            }),
                          })
                        }
                        placeholder="value"
                      />
                      <RemoveButton
                        onClick={() =>
                          patch({
                            kits: updateAt(doc.kits, index, { args: removeAt(kit.args, argIndex) }),
                          })
                        }
                      />
                    </div>
                  ))}
                  <div>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() =>
                        patch({
                          kits: updateAt(doc.kits, index, { args: append(kit.args, { name: "", value: "" }) }),
                        })
                      }
                    >
                      <IconPlus className="size-3.5" /> Add kit argument
                    </Button>
                  </div>
                </div>
              </RowCard>
            ))}
            <AddRowButton label="Add kit" onClick={() => patch({ kits: append(doc.kits, emptyKit()) })} />
          </div>

          <div className="flex flex-col gap-2">
            <h3 className="text-xs font-semibold tracking-wide text-faint uppercase">Environment arguments</h3>
            <p className="text-xs text-muted">
              Declared as <code>args:</code> and referenced as <code>{"${{ env.args.name }}"}</code>. Required arguments
              are filled when creating the sandbox.
            </p>
            {(doc.args ?? []).map((arg, index) => (
              <RowCard key={index} onRemove={() => patch({ args: removeAt(doc.args, index) })}>
                <div className="grid gap-2 sm:grid-cols-2">
                  <Field label="Argument name" htmlFor={`env-arg-name-${index}`}>
                    <Input
                      id={`env-arg-name-${index}`}
                      value={arg.name}
                      onChange={(e) => patch({ args: updateAt(doc.args, index, { name: e.target.value }) })}
                      placeholder="model"
                    />
                  </Field>
                  <Field label="Argument description" htmlFor={`env-arg-desc-${index}`}>
                    <Input
                      id={`env-arg-desc-${index}`}
                      value={arg.description}
                      onChange={(e) => patch({ args: updateAt(doc.args, index, { description: e.target.value }) })}
                    />
                  </Field>
                  <Field label="Argument default" htmlFor={`env-arg-default-${index}`}>
                    <Input
                      id={`env-arg-default-${index}`}
                      value={arg.default ?? ""}
                      onChange={(e) =>
                        patch({ args: updateAt(doc.args, index, { default: e.target.value === "" && arg.default === null ? null : e.target.value }) })
                      }
                      placeholder={arg.default === null ? "(no default)" : ""}
                    />
                  </Field>
                  <Field label="Argument pattern" htmlFor={`env-arg-pattern-${index}`} hint="RE2 regexp; exclusive with enum.">
                    <Input
                      id={`env-arg-pattern-${index}`}
                      value={arg.pattern}
                      onChange={(e) => patch({ args: updateAt(doc.args, index, { pattern: e.target.value }) })}
                    />
                  </Field>
                  <Field label="Argument enum" htmlFor={`env-arg-enum-${index}`} hint="Comma or newline separated values." className="sm:col-span-2">
                    <Input
                      id={`env-arg-enum-${index}`}
                      value={(arg.enum ?? []).join(", ")}
                      onChange={(e) =>
                        patch({
                          args: updateAt(doc.args, index, {
                            enum: e.target.value.split(",").map((item) => item.trim()).filter(Boolean),
                          }),
                        })
                      }
                    />
                  </Field>
                  <div className="pt-1">
                    <Checkbox
                      label="Required"
                      checked={arg.required}
                      onChange={(checked) => patch({ args: updateAt(doc.args, index, { required: checked }) })}
                    />
                  </div>
                </div>
              </RowCard>
            ))}
            <AddRowButton label="Add environment argument" onClick={() => patch({ args: append(doc.args, emptyArg()) })} />
          </div>
        </div>
      ) : null}

      {tab === "environment" ? (
        <div className="flex flex-col gap-5">
          <div className="flex flex-col gap-2">
            <h3 className="text-xs font-semibold tracking-wide text-faint uppercase">Environment variables</h3>
            {(doc.env ?? []).map((row, index) => (
              <div key={index} className="flex items-center gap-2">
                <Input
                  aria-label="Environment variable"
                  value={row.key}
                  onChange={(e) => patch({ env: updateAt(doc.env, index, { key: e.target.value }) })}
                  placeholder="KEY"
                  className="font-mono text-xs"
                />
                <Input
                  aria-label="Environment value"
                  value={row.value}
                  onChange={(e) => patch({ env: updateAt(doc.env, index, { value: e.target.value }) })}
                  placeholder="value"
                  className="font-mono text-xs"
                />
                <RemoveButton onClick={() => patch({ env: removeAt(doc.env, index) })} />
              </div>
            ))}
            <AddRowButton label="Add environment variable" onClick={() => patch({ env: append(doc.env, { key: "", value: "" }) })} />
          </div>

          <div className="flex flex-col gap-2">
            <h3 className="text-xs font-semibold tracking-wide text-faint uppercase">Sandbox options</h3>
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              <Field label="Template" htmlFor="opt-template">
                <Input id="opt-template" value={options.template} onChange={(e) => patchOptions({ template: e.target.value })} placeholder="ubuntu:24.04" />
              </Field>
              <Field label="Memory" htmlFor="opt-memory">
                <Input id="opt-memory" value={options.memory} onChange={(e) => patchOptions({ memory: e.target.value })} placeholder="8g" />
              </Field>
              <Field label="CPUs" htmlFor="opt-cpus">
                <Input id="opt-cpus" type="number" min={0} value={options.cpus} onChange={(e) => patchOptions({ cpus: Number(e.target.value) || 0 })} />
              </Field>
              <Field label="Root size" htmlFor="opt-root-size">
                <Input id="opt-root-size" value={options.rootSize} onChange={(e) => patchOptions({ rootSize: e.target.value })} placeholder="40g" />
              </Field>
              <Field label="Docker size" htmlFor="opt-docker-size">
                <Input id="opt-docker-size" value={options.dockerSize} onChange={(e) => patchOptions({ dockerSize: e.target.value })} placeholder="20g" />
              </Field>
              <Field label="Cloned workspace size" htmlFor="opt-cloned-size">
                <Input id="opt-cloned-size" value={options.clonedWorkspaceSize} onChange={(e) => patchOptions({ clonedWorkspaceSize: e.target.value })} placeholder="10g" />
              </Field>
              <Field label="Pull policy" htmlFor="opt-pull-policy">
                <Select id="opt-pull-policy" value={options.pullPolicy} onChange={(e) => patchOptions({ pullPolicy: e.target.value })}>
                  <option value="">default</option>
                  <option value="always">always</option>
                  <option value="missing">missing</option>
                  <option value="never">never</option>
                </Select>
              </Field>
              <Field label="Skills mode" htmlFor="opt-skills">
                <Select id="opt-skills" value={options.skills} onChange={(e) => patchOptions({ skills: e.target.value })}>
                  <option value="">default</option>
                  <option value="off">off</option>
                  <option value="readonly">readonly</option>
                  <option value="readwrite">readwrite</option>
                </Select>
              </Field>
              <Field label="Display" htmlFor="opt-display">
                <Select id="opt-display" value={boolValue(options.display)} onChange={(e) => patchOptions({ display: parseBoolValue(e.target.value) })}>
                  <option value="">unset</option>
                  <option value="true">true</option>
                  <option value="false">false</option>
                </Select>
              </Field>
              <Field label="GPU" htmlFor="opt-gpu">
                <Select id="opt-gpu" value={boolValue(options.gpu)} onChange={(e) => patchOptions({ gpu: parseBoolValue(e.target.value) })}>
                  <option value="">unset</option>
                  <option value="true">true</option>
                  <option value="false">false</option>
                </Select>
              </Field>
              <Field label="FUSE" htmlFor="opt-fuse">
                <Select id="opt-fuse" value={boolValue(options.fuse)} onChange={(e) => patchOptions({ fuse: parseBoolValue(e.target.value) })}>
                  <option value="">unset</option>
                  <option value="true">true</option>
                  <option value="false">false</option>
                </Select>
              </Field>
              <Field label="Nested virtualization" htmlFor="opt-nested">
                <Select id="opt-nested" value={boolValue(options.nested)} onChange={(e) => patchOptions({ nested: parseBoolValue(e.target.value) })}>
                  <option value="">unset</option>
                  <option value="true">true</option>
                  <option value="false">false</option>
                </Select>
              </Field>
              <Field label="Writable env files" htmlFor="opt-writable-env">
                <Select id="opt-writable-env" value={boolValue(options.writableEnvFiles)} onChange={(e) => patchOptions({ writableEnvFiles: parseBoolValue(e.target.value) })}>
                  <option value="">unset</option>
                  <option value="true">true</option>
                  <option value="false">false</option>
                </Select>
              </Field>
              <Field label="USB devices" htmlFor="opt-usb" hint="One selector per line." className="sm:col-span-2">
                <TextArea id="opt-usb" rows={2} value={(options.usb ?? []).join("\n")} onChange={(e) => patchOptions({ usb: splitLines(e.target.value) })} />
              </Field>
            </div>
          </div>

          <div className="flex flex-col gap-2">
            <h3 className="text-xs font-semibold tracking-wide text-faint uppercase">Published ports</h3>
            {(doc.ports ?? []).map((port, index) => (
              <div key={index} className="grid gap-2 sm:grid-cols-[1fr_1fr_1fr_1fr_auto] sm:items-end">
                <Field label="Sandbox port" htmlFor={`port-sandbox-${index}`}>
                  <Input
                    id={`port-sandbox-${index}`}
                    type="number"
                    value={port.sandbox}
                    onChange={(e) => patch({ ports: updateAt(doc.ports, index, { sandbox: Number(e.target.value) || 0 }) })}
                  />
                </Field>
                <Field label="Host port" htmlFor={`port-host-${index}`}>
                  <Input
                    id={`port-host-${index}`}
                    type="number"
                    value={port.host}
                    onChange={(e) => patch({ ports: updateAt(doc.ports, index, { host: Number(e.target.value) || 0 }) })}
                  />
                </Field>
                <Field label="Protocol" htmlFor={`port-protocol-${index}`}>
                  <Select
                    id={`port-protocol-${index}`}
                    value={port.protocol}
                    onChange={(e) => patch({ ports: updateAt(doc.ports, index, { protocol: e.target.value }) })}
                  >
                    <option value="">default (tcp4)</option>
                    <option value="tcp">tcp</option>
                    <option value="tcp4">tcp4</option>
                    <option value="tcp6">tcp6</option>
                    <option value="udp">udp</option>
                    <option value="udp4">udp4</option>
                    <option value="udp6">udp6</option>
                  </Select>
                </Field>
                <Field label="Host IP" htmlFor={`port-hostip-${index}`}>
                  <Input
                    id={`port-hostip-${index}`}
                    value={port.hostIP}
                    onChange={(e) => patch({ ports: updateAt(doc.ports, index, { hostIP: e.target.value }) })}
                    placeholder="127.0.0.1"
                  />
                </Field>
                <RemoveButton onClick={() => patch({ ports: removeAt(doc.ports, index) })} />
              </div>
            ))}
            <AddRowButton label="Add port" onClick={() => patch({ ports: append(doc.ports, emptyPort()) })} />
          </div>
        </div>
      ) : null}

      {tab === "credentials" ? (
        <div className="flex flex-col gap-5">
          <div className="flex flex-col gap-2">
            <h3 className="text-xs font-semibold tracking-wide text-faint uppercase">Secrets</h3>
            {(doc.secrets ?? []).map((secret, index) => (
              <RowCard key={index} onRemove={() => patch({ secrets: removeAt(doc.secrets, index) })}>
                <Field label="Secret service" htmlFor={`secret-service-${index}`}>
                  <Input
                    id={`secret-service-${index}`}
                    value={secret.service}
                    onChange={(e) => patch({ secrets: updateAt(doc.secrets, index, { service: e.target.value }) })}
                    placeholder="github"
                  />
                </Field>
                <SecretSourceFields
                  prefix={`secret-${index}`}
                  value={secret}
                  onChange={(partial) =>
                    patch({
                      secrets: (doc.secrets ?? []).map((item, i) => (i === index ? { ...item, ...partial } : item)),
                    })
                  }
                />
              </RowCard>
            ))}
            <AddRowButton label="Add secret" onClick={() => patch({ secrets: append(doc.secrets, emptySecret()) })} />
          </div>

          <div className="flex flex-col gap-2">
            <h3 className="text-xs font-semibold tracking-wide text-faint uppercase">Credential bindings</h3>
            {(doc.bindings ?? []).map((binding, index) => (
              <RowCard key={index} onRemove={() => patch({ bindings: removeAt(doc.bindings, index) })}>
                <Field label="Binding service" htmlFor={`binding-service-${index}`}>
                  <Input
                    id={`binding-service-${index}`}
                    value={binding.service}
                    onChange={(e) => patch({ bindings: updateAt(doc.bindings, index, { service: e.target.value }) })}
                    placeholder="github"
                  />
                </Field>
                <div className="grid gap-2 sm:grid-cols-2">
                  <Field label="API key domains" htmlFor={`binding-apikey-${index}`} hint="One domain per line.">
                    <TextArea
                      id={`binding-apikey-${index}`}
                      rows={2}
                      value={(binding.apiKeyDomains ?? []).join("\n")}
                      onChange={(e) => patch({ bindings: updateAt(doc.bindings, index, { apiKeyDomains: splitLines(e.target.value) }) })}
                    />
                  </Field>
                  <Field label="OAuth domains" htmlFor={`binding-oauth-${index}`} hint="One domain per line.">
                    <TextArea
                      id={`binding-oauth-${index}`}
                      rows={2}
                      value={(binding.oauthDomains ?? []).join("\n")}
                      onChange={(e) => patch({ bindings: updateAt(doc.bindings, index, { oauthDomains: splitLines(e.target.value) }) })}
                    />
                  </Field>
                </div>
              </RowCard>
            ))}
            <AddRowButton label="Add binding" onClick={() => patch({ bindings: append(doc.bindings, emptyBinding()) })} />
          </div>

          <div className="flex flex-col gap-2">
            <h3 className="text-xs font-semibold tracking-wide text-faint uppercase">Registries</h3>
            {(doc.registries ?? []).map((registry, index) => (
              <RowCard key={index} onRemove={() => patch({ registries: removeAt(doc.registries, index) })}>
                <Field label="Registry host" htmlFor={`registry-host-${index}`}>
                  <Input
                    id={`registry-host-${index}`}
                    value={registry.host}
                    onChange={(e) => patch({ registries: updateAt(doc.registries, index, { host: e.target.value }) })}
                    placeholder="ghcr.io"
                  />
                </Field>
                <div className="text-2xs font-medium tracking-wide text-faint uppercase">Secret</div>
                <SecretSourceFields
                  prefix={`registry-secret-${index}`}
                  value={registry.secret}
                  onChange={(partial) => patch({ registries: updateAt(doc.registries, index, { secret: { ...registry.secret, ...partial } }) })}
                />
                <Checkbox
                  label="Username (optional)"
                  checked={registry.username != null}
                  onChange={(checked) =>
                    patch({
                      registries: updateAt(doc.registries, index, {
                        username: checked ? emptySecretSource() : null,
                      }),
                    })
                  }
                />
                {registry.username ? (
                  <SecretSourceFields
                    prefix={`registry-user-${index}`}
                    value={registry.username}
                    onChange={(partial) =>
                      patch({
                        registries: updateAt(doc.registries, index, {
                          username: { ...(registry.username ?? emptySecretSource()), ...partial },
                        }),
                      })
                    }
                  />
                ) : null}
              </RowCard>
            ))}
            <AddRowButton label="Add registry" onClick={() => patch({ registries: append(doc.registries, emptyRegistry()) })} />
          </div>

          <div className="flex flex-col gap-2">
            <h3 className="text-xs font-semibold tracking-wide text-faint uppercase">MCP servers</h3>
            {(doc.mcp?.servers ?? []).map((server, index) => (
              <RowCard
                key={index}
                onRemove={() =>
                  patch({ mcp: { servers: removeAt(doc.mcp?.servers, index) } })
                }
              >
                <div className="grid gap-2 sm:grid-cols-3">
                  <Field label="MCP server name" htmlFor={`mcp-name-${index}`}>
                    <Input
                      id={`mcp-name-${index}`}
                      value={server.name}
                      onChange={(e) =>
                        patch({ mcp: { servers: updateAt(doc.mcp?.servers, index, { name: e.target.value }) } })
                      }
                    />
                  </Field>
                  <Field label="MCP URL" htmlFor={`mcp-url-${index}`}>
                    <Input
                      id={`mcp-url-${index}`}
                      value={server.url}
                      onChange={(e) =>
                        patch({ mcp: { servers: updateAt(doc.mcp?.servers, index, { url: e.target.value }) } })
                      }
                      placeholder="https://mcp.example.com"
                    />
                  </Field>
                  <Field label="MCP command" htmlFor={`mcp-command-${index}`}>
                    <Input
                      id={`mcp-command-${index}`}
                      value={server.command}
                      onChange={(e) =>
                        patch({ mcp: { servers: updateAt(doc.mcp?.servers, index, { command: e.target.value }) } })
                      }
                      placeholder="npx"
                    />
                  </Field>
                  <Field label="MCP args" htmlFor={`mcp-args-${index}`} hint="One arg per line." className="sm:col-span-3">
                    <TextArea
                      id={`mcp-args-${index}`}
                      rows={2}
                      value={(server.args ?? []).join("\n")}
                      onChange={(e) =>
                        patch({ mcp: { servers: updateAt(doc.mcp?.servers, index, { args: splitLines(e.target.value) }) } })
                      }
                    />
                  </Field>
                </div>
              </RowCard>
            ))}
            <AddRowButton
              label="Add MCP server"
              onClick={() => patch({ mcp: { servers: append(doc.mcp?.servers, emptyMCP()) } })}
            />
          </div>
        </div>
      ) : null}

      {tab === "lifecycle" ? (
        <div className="flex flex-col gap-6">
          <p className="text-xs text-muted">
            Lifecycle commands run on the host as your user, outside the sandbox. Initialize runs on create and attach.
          </p>
          <LifecyclePhase
            title="Initialize"
            rows={lifecycle.initialize}
            onChange={(initialize) => patch({ lifecycle: { ...lifecycle, initialize } })}
          />
          <LifecyclePhase
            title="PostCreate"
            rows={lifecycle.postCreate}
            onChange={(postCreate) => patch({ lifecycle: { ...lifecycle, postCreate } })}
          />
          <LifecyclePhase
            title="PreRemove"
            rows={lifecycle.preRemove}
            onChange={(preRemove) => patch({ lifecycle: { ...lifecycle, preRemove } })}
          />
        </div>
      ) : null}
    </div>
  );
}
