import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { api } from "@/api/client";
import { errorMessage } from "@/hooks/useApiMutation";
import { useApiMutation } from "@/hooks/useApiMutation";
import { queryKeys } from "@/store/realtime";
import { useToasts } from "@/components/Toaster";
import { ImportSandboxesDialog } from "@/components/sandboxes/ImportSandboxesDialog";
import { SandboxCard } from "@/components/sandboxes/SandboxCard";
import { Button, EmptyState, ErrorNote, IconPlus, IconSearch, Input, PageHeader, Spinner } from "@/components/ui";
import type { SandboxSummary } from "@/types";

export function SandboxesPage() {
  const navigate = useNavigate();
  const toast = useToasts();
  const [importing, setImporting] = useState(false);
  const [search, setSearch] = useState("");
  const sandboxes = useQuery({ queryKey: queryKeys.sandboxes, queryFn: api.listSandboxes });
  const health = useQuery({
    queryKey: queryKeys.health,
    queryFn: api.health,
    retry: 0,
    staleTime: 5_000,
    refetchInterval: (query) => (query.state.data?.daemon_running ? false : 5_000),
  });

  const startDaemon = useApiMutation({
    mutationFn: () => api.startDaemon(),
    success: "sandboxd started",
    invalidate: [queryKeys.health, queryKeys.sandboxes],
  });

  const rows = sandboxes.data ?? [];
  const query = search.trim().toLowerCase();
  const filtered = query
    ? rows.filter((sandbox) =>
        [sandbox.name, sandbox.workspace, sandbox.agent ?? "", sandbox.daemon_profile ?? ""].some((value) =>
          value.toLowerCase().includes(query),
        ),
      )
    : rows;
  const started = filtered.filter((sandbox) => sandbox.running);
  const stopped = filtered.filter((sandbox) => !sandbox.running);

  return (
    <>
      <PageHeader
        title="Sandboxes"
        subtitle={
          health.data ? (
            <span className="font-mono text-xs">
              daemon {health.data.socket} · cli {health.data.sbx_binary}
            </span>
          ) : undefined
        }
        actions={
          <>
            <Button variant="outline" size="md" onClick={() => setImporting(true)}>
              Import existing
            </Button>
            <Button
              variant="outline"
              size="md"
              onClick={async () => {
                try {
                  const { path } = await api.fsPickFile("");
                  if (path) navigate(`/sandboxes/new?path=${encodeURIComponent(path)}`);
                } catch (error) {
                  toast.push({ tone: "warning", title: "File picker unavailable", body: errorMessage(error) });
                }
              }}
            >
              Open sbxenv.yaml
            </Button>
            <Button variant="primary" size="md" onClick={() => navigate("/sandboxes/new")}>
              <IconPlus /> New sandbox
            </Button>
          </>
        }
      />

      {health.data && !health.data.daemon_running ? (
        <div className="mb-4 flex flex-wrap items-center gap-3 rounded-md border border-warning/40 bg-warning-soft px-3 py-2 text-sm">
          <span className="flex-1 text-warning">
            {health.data.daemon_status && health.data.daemon_status !== "stopped"
              ? health.data.daemon_status
              : "sandboxd is not running."}
          </span>
          <Button variant="primary" size="sm" loading={startDaemon.isPending} onClick={() => startDaemon.mutate()}>
            Start sandboxd
          </Button>
        </div>
      ) : null}

      <ErrorNote error={sandboxes.error} className="mb-4" />

      {rows.length > 0 ? (
        <div className="mb-4 max-w-sm">
          <div className="relative">
            <IconSearch className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-faint" />
            <Input
              aria-label="Search sandboxes"
              placeholder="Search sandboxes…"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              className="pl-8"
            />
          </div>
        </div>
      ) : null}

      {sandboxes.isLoading ? (
        <div className="flex justify-center py-16">
          <Spinner />
        </div>
      ) : rows.length === 0 ? (
        <EmptyState
          title="No sandboxes yet"
          description="Create one to get started; every sbx create option is exposed in the form."
          action={
            <Button variant="primary" onClick={() => navigate("/sandboxes/new")}>
              <IconPlus /> New sandbox
            </Button>
          }
        />
      ) : filtered.length === 0 ? (
        <p className="py-10 text-center text-sm text-muted">No sandbox matches “{search.trim()}”.</p>
      ) : (
        <div className="flex flex-col gap-6">
          <SandboxSection title="Started" sandboxes={started} />
          <SandboxSection title="Stopped" sandboxes={stopped} />
        </div>
      )}

      <ImportSandboxesDialog open={importing} onClose={() => setImporting(false)} />
    </>
  );
}

/**
 * One run-state group of sandbox cards. An empty group renders nothing, so a
 * page of only-running sandboxes does not carry a bare "Stopped" heading.
 */
function SandboxSection({ title, sandboxes }: { title: string; sandboxes: SandboxSummary[] }) {
  if (sandboxes.length === 0) {
    return null;
  }
  return (
    <section>
      <h2 className="mb-2 text-xs font-semibold tracking-wide text-faint uppercase">
        {title} <span className="text-faint tabular-nums">({sandboxes.length})</span>
      </h2>
      <div className="grid gap-4 lg:grid-cols-2">
        {sandboxes.map((sandbox) => (
          <SandboxCard key={sandbox.name} sandbox={sandbox} />
        ))}
      </div>
    </section>
  );
}
