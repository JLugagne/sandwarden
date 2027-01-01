import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "@/api/client";
import { useApiMutation } from "@/hooks/useApiMutation";
import { queryKeys } from "@/store/realtime";
import { useToasts } from "@/components/Toaster";
import {
  Badge,
  Button,
  CheckboxField,
  ConfirmDialog,
  EmptyState,
  Field,
  IconPlus,
  IconRefresh,
  Input,
  Modal,
  PageHeader,
  Panel,
  Spinner,
  TableWrap,
  TD,
  TH,
  TRow,
} from "@/components/ui";
import type { NativeSkill } from "@/types";

export function SkillsPage() {
  const skills = useQuery({ queryKey: queryKeys.skills, queryFn: api.skills });
  const toast = useToasts();
  const [adding, setAdding] = useState(false);
  const [importing, setImporting] = useState(false);
  const [importOutput, setImportOutput] = useState<string | null>(null);
  const [removing, setRemoving] = useState<NativeSkill | null>(null);

  const add = useApiMutation({
    mutationFn: ({ repo, names, force }: { repo: string; names: string[]; force: boolean }) =>
      api.addSkills(repo, names, force),
    success: "Skills installed",
    invalidate: [queryKeys.skills],
    onSuccess: () => setAdding(false),
  });
  const importSkills = useApiMutation({
    mutationFn: ({ dryRun, force }: { dryRun: boolean; force: boolean }) => api.importSkills(dryRun, force),
    success: (_output, variables) => (variables.dryRun ? "Dry run complete" : "Skills imported"),
    invalidate: [queryKeys.skills],
    onSuccess: (output) => setImportOutput(output || "No output."),
  });
  const update = useApiMutation({
    mutationFn: (names: string[]) => api.updateSkills(names),
    success: (_result, names) => (names.length === 0 ? "All skills updated" : `Updated ${names.join(", ")}`),
    invalidate: [queryKeys.skills],
  });
  const remove = useApiMutation({
    mutationFn: (names: string[]) => api.removeSkills(names),
    success: (_result, names) => `Removed ${names.join(", ")}`,
    invalidate: [queryKeys.skills],
    onSuccess: () => setRemoving(null),
  });

  const rows = skills.data ?? [];

  return (
    <>
      <PageHeader
        title="Skills"
        subtitle="Global skills managed via sbx skills and shared across sandboxes according to each sandbox's skills mode."
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <Button
              variant="ghost"
              loading={update.isPending && (update.variables?.length ?? 0) === 0}
              disabled={rows.length === 0}
              onClick={() => update.mutate([])}
            >
              <IconRefresh /> Update all
            </Button>
            <Button
              variant="ghost"
              onClick={() => {
                setImportOutput(null);
                setImporting(true);
              }}
            >
              Import local
            </Button>
            <Button variant="primary" onClick={() => setAdding(true)}>
              <IconPlus /> Add skills
            </Button>
          </div>
        }
      />

      <Panel
        title="Installed skills"
        description={rows.length > 0 ? `${rows.length} skill(s) installed in the global sbx skills store.` : undefined}
        bodyClassName="p-0"
      >
        {skills.isLoading ? (
          <div className="flex justify-center p-6">
            <Spinner />
          </div>
        ) : skills.error ? (
          <p className="p-4 text-sm text-danger">
            {skills.error instanceof Error ? skills.error.message : String(skills.error)}
          </p>
        ) : rows.length === 0 ? (
          <EmptyState
            title="No skills installed"
            description="Install skills from a git repository or GitHub owner/repo shorthand, or import them from local coding agent directories."
            action={
              <div className="flex flex-wrap justify-center gap-2">
                <Button
                  variant="ghost"
                  onClick={() => {
                    setImportOutput(null);
                    setImporting(true);
                  }}
                >
                  Import local
                </Button>
                <Button variant="primary" onClick={() => setAdding(true)}>
                  <IconPlus /> Add skills
                </Button>
              </div>
            }
            className="rounded-none border-0"
          />
        ) : (
          <TableWrap className="border-0">
            <thead>
              <tr>
                <TH>Name</TH>
                <TH>Description</TH>
                <TH>Source</TH>
                <TH className="w-36" />
              </tr>
            </thead>
            <tbody>
              {rows.map((skill) => {
                const updatingOne =
                  update.isPending &&
                  update.variables?.length === 1 &&
                  update.variables[0] === skill.name;
                return (
                  <TRow key={skill.name}>
                    <TD className="font-medium">
                      <span className="inline-flex items-center gap-2">
                        {skill.name}
                        {skill.path ? (
                          <span title={skill.path}>
                            <Badge tone="neutral">local</Badge>
                          </span>
                        ) : null}
                      </span>
                    </TD>
                    <TD className="text-muted">{skill.description || "—"}</TD>
                    <TD className="font-mono text-xs text-muted">{skill.source || "—"}</TD>
                    <TD className="text-right">
                      <span className="inline-flex gap-1">
                        <Button
                          size="sm"
                          variant="ghost"
                          loading={updatingOne}
                          onClick={() => update.mutate([skill.name])}
                        >
                          Update
                        </Button>
                        <Button size="sm" variant="ghost" onClick={() => setRemoving(skill)}>
                          <span className="text-danger">Remove</span>
                        </Button>
                      </span>
                    </TD>
                  </TRow>
                );
              })}
            </tbody>
          </TableWrap>
        )}
      </Panel>

      <AddSkillsDialog
        open={adding}
        busy={add.isPending}
        onClose={() => setAdding(false)}
        onSubmit={(repo, names, force) => {
          if (!repo.trim()) {
            toast.push({ tone: "warning", title: "Repository required" });
            return;
          }
          add.mutate({ repo: repo.trim(), names, force });
        }}
      />

      <ImportSkillsDialog
        open={importing}
        busy={importSkills.isPending}
        output={importOutput}
        onClose={() => setImporting(false)}
        onRun={(dryRun, force) => importSkills.mutate({ dryRun, force })}
      />

      <ConfirmDialog
        open={removing !== null}
        title={`Remove skill ${removing?.name ?? ""}?`}
        body="Removes the skill from the global sbx skills store."
        confirmLabel="Remove"
        busy={remove.isPending}
        onConfirm={() => removing && remove.mutate([removing.name])}
        onClose={() => setRemoving(null)}
      />
    </>
  );
}

function AddSkillsDialog({
  open,
  busy,
  onSubmit,
  onClose,
}: {
  open: boolean;
  busy: boolean;
  onSubmit: (repo: string, names: string[], force: boolean) => void;
  onClose: () => void;
}) {
  const [repo, setRepo] = useState("");
  const [namesRaw, setNamesRaw] = useState("");
  const [force, setForce] = useState(false);
  const [wasOpen, setWasOpen] = useState(false);

  if (open && !wasOpen) {
    setWasOpen(true);
    setRepo("");
    setNamesRaw("");
    setForce(false);
  }
  if (!open && wasOpen) {
    setWasOpen(false);
  }

  const names = namesRaw
    .split(/[,\s]+/)
    .map((entry) => entry.trim())
    .filter(Boolean);

  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Add skills"
      description="Install skills from a git repository URL or GitHub owner/repo shorthand using sbx skills add."
      size="md"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button
            variant="primary"
            disabled={!repo.trim()}
            loading={busy}
            onClick={() => onSubmit(repo, names, force)}
          >
            Install
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Field label="Repository" hint="Git URL or GitHub owner/repo shorthand (e.g. anthropics/skills).">
          <Input
            value={repo}
            onChange={(event) => setRepo(event.target.value)}
            placeholder="owner/repo or https://github.com/owner/repo"
            className="font-mono text-xs"
          />
        </Field>
        <Field label="Skill names (optional)" hint="Comma- or space-separated names to install. Leave empty for all.">
          <Input
            value={namesRaw}
            onChange={(event) => setNamesRaw(event.target.value)}
            placeholder="skill-one, skill-two"
            className="font-mono text-xs"
          />
        </Field>
        <CheckboxField
          label="Force overwrite"
          hint="Replace existing skills with the same name."
          checked={force}
          onChange={setForce}
        />
      </div>
    </Modal>
  );
}

function ImportSkillsDialog({
  open,
  busy,
  output,
  onRun,
  onClose,
}: {
  open: boolean;
  busy: boolean;
  output: string | null;
  onRun: (dryRun: boolean, force: boolean) => void;
  onClose: () => void;
}) {
  const [dryRun, setDryRun] = useState(true);
  const [force, setForce] = useState(false);

  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Import local skills"
      description="Import skills discovered in supported local coding agent directories via sbx skills import."
      size="md"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Close
          </Button>
          <Button variant="primary" loading={busy} onClick={() => onRun(dryRun, force)}>
            {dryRun ? "Preview import" : "Import"}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <CheckboxField
          label="Dry run"
          hint="Preview which skills would be imported without changing the store."
          checked={dryRun}
          onChange={setDryRun}
        />
        <CheckboxField
          label="Force overwrite"
          hint="Replace existing skills with the same name."
          checked={force}
          onChange={setForce}
        />
        {output !== null ? (
          <pre className="max-h-60 overflow-auto rounded-sm border border-border bg-canvas p-3 font-mono text-xs whitespace-pre-wrap">
            {output}
          </pre>
        ) : null}
      </div>
    </Modal>
  );
}
