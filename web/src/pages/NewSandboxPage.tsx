import { useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/api/client";
import { errorMessage } from "@/hooks/useApiMutation";
import { useJob } from "@/hooks/useJob";
import { jobHub, newJobId } from "@/store/jobs";
import { queryKeys } from "@/store/realtime";
import { useStickToBottom, useToasts } from "@/components/Toaster";
import { SbxenvEditor, emptySbxenvForm, normalizeSbxenvForm } from "@/components/sbxenv/SbxenvEditor";
import {
  Button,
  Field,
  IconFolder,
  IconPlus,
  IconRefresh,
  Input,
  LogView,
  Modal,
  PageHeader,
  Panel,
  Spinner,
  Tabs,
  TextArea,
} from "@/components/ui";
import type { SbxenvFileView, SbxenvForm } from "@/types";

export function NewSandboxPage() {
  const navigate = useNavigate();
  const toast = useToasts();
  const queryClient = useQueryClient();
  const [searchParams] = useSearchParams();

  const [path, setPath] = useState("");
  const [folder, setFolder] = useState("");
  const [doc, setDoc] = useState<SbxenvForm>(() => emptySbxenvForm());
  const [exists, setExists] = useState(false);
  const [loading, setLoading] = useState(false);
  const [working, setWorking] = useState(false);
  const [creating, setCreating] = useState(false);
  const [jobId, setJobId] = useState<string | null>(null);
  const [envArgValues, setEnvArgValues] = useState<Record<string, string>>({});
  const [editorMode, setEditorMode] = useState<"form" | "yaml">("form");
  const [yamlText, setYamlText] = useState("");
  const [committedYaml, setCommittedYaml] = useState("");
  const [yamlDirty, setYamlDirty] = useState(false);
  const [yamlPrompt, setYamlPrompt] = useState(false);
  const reported = useRef<string | null>(null);
  const didInit = useRef(false);

  const kitItems = useQuery({ queryKey: queryKeys.kitItems, queryFn: () => api.kitItems() });
  const job = useJob(jobId);
  const created = jobId !== null && job.status === "done";
  const failed = jobId !== null && job.status === "error";
  const logRef = useStickToBottom<HTMLPreElement>(job.output);
  const busy = loading || working || creating;
  const declaredArgs = useMemo(
    () => (doc.args ?? []).filter((arg) => arg.name.trim() !== ""),
    [doc.args],
  );
  const missingRequiredArgs = declaredArgs.filter(
    (arg) => arg.required && arg.default === null && !(envArgValues[arg.name] ?? "").trim(),
  );

  function applyView(view: SbxenvFileView, resetArgValues = true, resetMode = true) {
    setPath(view.path);
    setFolder(view.folder);
    setExists(view.exists);
    setDoc(normalizeSbxenvForm(view.document));
    setYamlText(view.raw ?? "");
    setCommittedYaml(view.raw ?? "");
    setYamlDirty(false);
    if (resetMode) setEditorMode("form");
    if (resetArgValues) setEnvArgValues({});
  }

  async function switchToYaml() {
    if (editorMode === "yaml") return;
    setWorking(true);
    try {
      const patched = await api.patchSbxenvYAML(yamlText, doc);
      setYamlText(patched);
      setCommittedYaml(patched);
      setYamlDirty(false);
      setEditorMode("yaml");
    } catch (error) {
      toast.push({ tone: "danger", title: "Could not generate YAML", body: errorMessage(error) });
    } finally {
      setWorking(false);
    }
  }

  function switchToForm() {
    if (editorMode === "form") return;
    if (yamlDirty) {
      setYamlPrompt(true);
      return;
    }
    setEditorMode("form");
  }

  async function applyYamlToForm() {
    setWorking(true);
    try {
      const parsed = await api.parseSbxenvYAML(yamlText);
      setDoc(normalizeSbxenvForm(parsed));
      setCommittedYaml(yamlText);
      setYamlDirty(false);
      setYamlPrompt(false);
      setEditorMode("form");
      setEnvArgValues({});
      toast.push({ tone: "success", title: "YAML applied to the form" });
    } catch (error) {
      toast.push({ tone: "danger", title: "Invalid sbxenv.yaml", body: errorMessage(error) });
    } finally {
      setWorking(false);
    }
  }

  function discardYamlEdits() {
    setYamlText(committedYaml);
    setYamlDirty(false);
    setYamlPrompt(false);
    setEditorMode("form");
  }

  async function openPath(target: string) {
    const trimmed = target.trim();
    if (!trimmed) {
      toast.push({ tone: "warning", title: "File path required", body: "Choose or enter an sbxenv.yaml path." });
      return;
    }
    setLoading(true);
    try {
      const view = await api.openSbxenvFile(trimmed);
      applyView(view);
      if (view.exists) {
        toast.push({ tone: "success", title: "Opened sbxenv.yaml", body: view.path });
      } else {
        toast.push({ tone: "info", title: "New sbxenv.yaml", body: view.path });
      }
    } catch (error) {
      toast.push({ tone: "danger", title: "Could not open sbxenv.yaml", body: errorMessage(error) });
    } finally {
      setLoading(false);
    }
  }

  async function pickFile() {
    try {
      const { path: picked } = await api.fsPickFile(path || folder || "");
      if (picked) await openPath(picked);
    } catch (error) {
      toast.push({ tone: "warning", title: "File picker unavailable", body: errorMessage(error) });
    }
  }

  async function pickFolder() {
    try {
      const { path: picked } = await api.fsPick(folder || "");
      if (picked) await openPath(picked);
    } catch (error) {
      toast.push({ tone: "warning", title: "Folder picker unavailable", body: errorMessage(error) });
    }
  }

  async function persistForm(): Promise<SbxenvFileView> {
    if (!path.trim()) {
      throw new Error("Choose a target sbxenv.yaml path first.");
    }
    const saved = await api.saveSbxenvFile(path.trim(), doc);
    setPath(saved.path);
    setFolder(saved.folder);
    setExists(true);
    setDoc(normalizeSbxenvForm(saved.document));
    setYamlText(saved.raw);
    setCommittedYaml(saved.raw);
    setYamlDirty(false);
    return saved;
  }

  async function persistYaml(): Promise<SbxenvFileView> {
    if (!path.trim()) {
      throw new Error("Choose a target sbxenv.yaml path first.");
    }
    const saved = await api.saveSbxenvRaw(path.trim(), yamlText);
    setPath(saved.path);
    setFolder(saved.folder);
    setExists(true);
    setDoc(normalizeSbxenvForm(saved.document));
    setYamlText(saved.raw);
    setCommittedYaml(saved.raw);
    setYamlDirty(false);
    return saved;
  }

  async function persist(): Promise<SbxenvFileView> {
    return editorMode === "yaml" ? persistYaml() : persistForm();
  }

  async function save() {
    setWorking(true);
    try {
      const saved = await persist();
      toast.push({ tone: "success", title: "Saved sbxenv.yaml", body: saved.path });
    } catch (error) {
      toast.push({ tone: "danger", title: "Could not save sbxenv.yaml", body: errorMessage(error) });
    } finally {
      setWorking(false);
    }
  }

  async function validate() {
    setWorking(true);
    try {
      const saved = await persist();
      const result = await api.validateSbxenv(saved.path);
      toast.push({
        tone: result.ok ? "success" : "danger",
        title: result.ok ? "sbxenv.yaml is valid" : "sbxenv.yaml validation failed",
        body: result.output,
      });
    } catch (error) {
      toast.push({ tone: "danger", title: "Could not validate sbxenv.yaml", body: errorMessage(error) });
    } finally {
      setWorking(false);
    }
  }

  async function createSandbox() {
    if (busy || created) return;
    if (editorMode === "form" && missingRequiredArgs.length > 0) {
      toast.push({
        tone: "warning",
        title: "Missing required arguments",
        body: missingRequiredArgs.map((arg) => arg.name).join(", "),
      });
      return;
    }
    let saved: SbxenvFileView;
    setWorking(true);
    try {
      saved = await persist();
    } catch (error) {
      setWorking(false);
      toast.push({ tone: "danger", title: "Could not save sbxenv.yaml", body: errorMessage(error) });
      return;
    }
    setWorking(false);
    const savedDoc = normalizeSbxenvForm(saved.document);
    setDoc(savedDoc);
    const createArgs = (savedDoc.args ?? []).filter((arg) => arg.name.trim() !== "");
    const missing = createArgs.filter(
      (arg) => arg.required && arg.default === null && !(envArgValues[arg.name] ?? "").trim(),
    );
    if (missing.length > 0) {
      setEditorMode("form");
      toast.push({
        tone: "warning",
        title: "Missing required arguments",
        body: missing.map((arg) => arg.name).join(", "),
      });
      return;
    }
    const envArgs: string[] = [];
    for (const arg of createArgs) {
      const value = (envArgValues[arg.name] ?? "").trim();
      if (value !== "") envArgs.push(`${arg.name}=${value}`);
    }
    const id = newJobId();
    jobHub.reset(id);
    reported.current = null;
    setJobId(id);
    setCreating(true);
    try {
      await api.createSandboxFromSbxenv(saved.path, envArgs, id);
    } catch (error) {
      const message = errorMessage(error);
      jobHub.dispatch(id, { kind: "done", error: message });
      setCreating(false);
      toast.push({ tone: "danger", title: "Create failed", body: message });
    }
  }

  useEffect(() => {
    if (!jobId || job.status === "running" || reported.current === jobId) return;
    reported.current = jobId;
    setCreating(false);
    if (job.status === "error") {
      toast.push({ tone: "danger", title: "Create failed", body: job.error ?? "sbx env create failed" });
      return;
    }
    toast.push({ tone: "success", title: "Sandbox created", body: doc.name.trim() || undefined });
    void queryClient.invalidateQueries({ queryKey: queryKeys.sandboxes });
  }, [job.status, jobId, job.error, doc.name, queryClient, toast]);

  useEffect(() => {
    if (didInit.current) return;
    didInit.current = true;
    const initialTemplate = searchParams.get("template") ?? "";
    if (initialTemplate) {
      setDoc((current) =>
        normalizeSbxenvForm({
          ...current,
          sandboxOptions: { ...current.sandboxOptions!, template: initialTemplate },
        }),
      );
    }
    const initialPath = searchParams.get("path") ?? "";
    if (initialPath) {
      void openPath(initialPath);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <>
      <PageHeader
        title="New sandbox"
        subtitle="Two steps: create, open or edit sbxenv.yaml, then create the sandbox from that file with `sbx env create`."
        actions={
          <Button variant="ghost" size="md" onClick={() => navigate("/")}>
            Back to sandboxes
          </Button>
        }
      />

      <div className="flex flex-col gap-5">
        <Panel
          title="1. sbxenv.yaml"
          description="Open an existing sbxenv.yaml, or choose a project folder and configure every sbxenv feature."
          actions={
            <>
              <Button variant="outline" size="sm" loading={loading} onClick={() => void pickFile()}>
                Open sbxenv.yaml…
              </Button>
              <Button variant="ghost" size="sm" loading={loading} onClick={() => void pickFolder()}>
                <IconFolder className="size-3.5" /> Choose folder…
              </Button>
              <Button
                variant="ghost"
                size="sm"
                onClick={() => {
                  setPath("");
                  setFolder("");
                  setExists(false);
                  setDoc(emptySbxenvForm());
                  setEnvArgValues({});
                  setJobId(null);
                  setYamlText("");
                  setCommittedYaml("");
                  setYamlDirty(false);
                  setEditorMode("form");
                }}
              >
                <IconPlus className="size-3.5" /> New file
              </Button>
            </>
          }
        >
          <div className="flex flex-col gap-4">
            <div className="grid gap-3 sm:grid-cols-[1fr_auto_auto] sm:items-end">
              <Field
                label="sbxenv.yaml path"
                htmlFor="sbxenv-file-path"
                hint={folder ? `Project folder: ${folder}` : "A file path or a project folder; folders resolve to <folder>/sbxenv.yaml."}
              >
                <Input
                  id="sbxenv-file-path"
                  value={path}
                  onChange={(event) => {
                    setPath(event.target.value);
                    setExists(false);
                  }}
                  placeholder="/home/you/project/sbxenv.yaml"
                  className="font-mono text-xs"
                />
              </Field>
              <Button variant="outline" size="md" loading={loading} onClick={() => void openPath(path)}>
                Open
              </Button>
              <Button variant="ghost" size="md" loading={working} onClick={() => void save()}>
                Save
              </Button>
            </div>
            {exists ? (
              <p className="text-xs text-muted">
                Editing existing file <span className="font-mono">{path}</span>.
              </p>
            ) : path ? (
              <p className="text-xs text-muted">
                A new <span className="font-mono">sbxenv.yaml</span> will be created at{" "}
                <span className="font-mono">{path}</span>.
              </p>
            ) : null}
            <Tabs
              tabs={[
                { id: "form", label: "Form editor" },
                { id: "yaml", label: "YAML editor" },
              ]}
              active={editorMode}
              onChange={(id) => {
                if (id === "yaml") void switchToYaml();
                else switchToForm();
              }}
            />
            {loading ? (
              <div className="flex justify-center py-8">
                <Spinner />
              </div>
            ) : editorMode === "form" ? (
              <SbxenvEditor doc={doc} onChange={setDoc} knownKits={kitItems.data ?? []} />
            ) : (
              <div className="flex flex-col gap-2">
                <Field
                  label="sbxenv.yaml content"
                  htmlFor="sbxenv-yaml-editor"
                  hint="Raw YAML generated from the form, keeping your comments, ordering and quoting. Edits are written verbatim by Save; switching back to Form asks whether to apply or discard them."
                >
                  <TextArea
                    id="sbxenv-yaml-editor"
                    rows={26}
                    spellCheck={false}
                    value={yamlText}
                    onChange={(event) => {
                      const next = event.target.value;
                      setYamlText(next);
                      setYamlDirty(next !== committedYaml);
                    }}
                    className="font-mono text-xs"
                  />
                </Field>
                {yamlDirty ? (
                  <p className="text-xs text-warning">
                    Manual YAML changes are pending. Save writes them verbatim; switching to Form asks whether to apply
                    or discard them.
                  </p>
                ) : null}
              </div>
            )}
          </div>
        </Panel>

        <Panel
          title="2. Create sandbox"
          description="Saves the current editor state and runs `sbx env create` against that sbxenv.yaml."
        >
          <div className="flex flex-col gap-4">
            {declaredArgs.length > 0 ? (
              <div className="flex flex-col gap-2">
                <h3 className="text-xs font-semibold tracking-wide text-faint uppercase">Environment arguments</h3>
                <div className="grid gap-3 sm:grid-cols-2">
                  {declaredArgs.map((arg) => (
                    <Field
                      key={arg.name}
                      label={
                        <span>
                          {arg.name}
                          {arg.required ? <span className="text-danger"> *</span> : null}
                        </span>
                      }
                      htmlFor={`env-arg-value-${arg.name}`}
                      hint={arg.description || (arg.default !== null ? `Default: ${arg.default || "empty string"}` : undefined)}
                    >
                      <Input
                        id={`env-arg-value-${arg.name}`}
                        value={envArgValues[arg.name] ?? ""}
                        onChange={(event) =>
                          setEnvArgValues((current) => ({ ...current, [arg.name]: event.target.value }))
                        }
                        placeholder={arg.default ?? ""}
                      />
                    </Field>
                  ))}
                </div>
              </div>
            ) : null}

            <div className="flex flex-wrap items-center gap-2">
              <Button
                variant="primary"
                size="md"
                loading={creating || (jobId !== null && job.status === "running")}
                disabled={
                  busy ||
                  created ||
                  (editorMode === "form" && (missingRequiredArgs.length > 0 || !doc.agent.trim()))
                }
                onClick={() => void createSandbox()}
              >
                Create sandbox
              </Button>
              <Button variant="outline" size="md" loading={working} disabled={busy} onClick={() => void validate()}>
                Validate (sbx env plan)
              </Button>
              {editorMode === "form" && missingRequiredArgs.length > 0 ? (
                <span className="text-xs text-warning">
                  Fill required argument(s): {missingRequiredArgs.map((arg) => arg.name).join(", ")}
                </span>
              ) : null}
            </div>

            {jobId ? (
              <div className="flex flex-col gap-2">
                <div className="flex items-center gap-2 text-xs">
                  <span className="font-medium text-muted">Job {job.status}</span>
                  {job.status === "running" ? <Spinner className="size-3.5" /> : null}
                  {created ? (
                    <Button size="sm" variant="ghost" onClick={() => navigate("/")}>
                      <IconRefresh className="size-3.5" /> Open sandboxes
                    </Button>
                  ) : null}
                  {failed ? (
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => {
                        setJobId(null);
                        setCreating(false);
                      }}
                    >
                      Back to editor
                    </Button>
                  ) : null}
                </div>
                <LogView text={job.output} autoScrollRef={logRef} />
                {failed && job.error ? <p className="text-xs text-danger">{job.error}</p> : null}
                {created && doc.name.trim() ? (
                  <p className="text-xs text-success">Sandbox {doc.name.trim()} created.</p>
                ) : null}
              </div>
            ) : null}
          </div>
        </Panel>
      </div>

      <Modal
        open={yamlPrompt}
        onClose={() => setYamlPrompt(false)}
        title="Apply YAML changes to the form?"
        size="sm"
        footer={
          <>
            <Button variant="ghost" onClick={() => setYamlPrompt(false)} disabled={working}>
              Cancel
            </Button>
            <Button variant="outline" onClick={discardYamlEdits} disabled={working}>
              Discard changes
            </Button>
            <Button variant="primary" onClick={() => void applyYamlToForm()} loading={working}>
              Apply updates
            </Button>
          </>
        }
      >
        <p className="text-sm text-muted">
          You edited the YAML manually. Apply those updates to the visual form, or discard them and keep the last applied
          values?
        </p>
      </Modal>
    </>
  );
}
