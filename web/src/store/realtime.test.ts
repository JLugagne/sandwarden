import { QueryClient } from "@tanstack/react-query";
import { describe, expect, it } from "vitest";
import { applyEvent, queryKeys } from "./realtime";
import type { SandboxSummary } from "@/types";

function sandbox(name: string): SandboxSummary {
  return {
    name,
    id: name,
    status: "running",
    running: true,
    workspace: "/w",
    mount_policy_denied: false,
    profiles: [],
    run_args: "",
    connect: { run: `sbx run --name ${name}`, shell: `sbx exec -it ${name} bash` },
    cpu_percent: 0,
    memory_used_bytes: 0,
    memory_total_bytes: 0,
  };
}

function client(): QueryClient {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

describe("applyEvent", () => {
  it("stores sandbox list snapshots", () => {
    const qc = client();
    applyEvent(qc, { topic: "sandboxes", data: [sandbox("a")], ts: "t" });
    expect(qc.getQueryData(queryKeys.sandboxes)).toEqual([sandbox("a")]);
  });

  it("stores per-sandbox detail snapshots", () => {
    const qc = client();
    const detail = { sandbox: sandbox("a") };
    applyEvent(qc, { topic: "sandbox:a", data: detail, ts: "t" });
    expect(qc.getQueryData(queryKeys.sandbox("a"))).toEqual(detail);
  });

  it("prunes detail caches for sandboxes that disappeared", () => {
    const qc = client();
    qc.setQueryData(queryKeys.sandbox("a"), { sandbox: sandbox("a") });
    qc.setQueryData(queryKeys.sandbox("b"), { sandbox: sandbox("b") });
    applyEvent(qc, { topic: "sandboxes", data: [sandbox("b")], ts: "t" });
    expect(qc.getQueryData(queryKeys.sandbox("a"))).toBeUndefined();
    expect(qc.getQueryData(queryKeys.sandbox("b"))).toBeDefined();
  });

  it("ignores a malformed sandboxes payload instead of pruning detail caches", () => {
    const qc = client();
    qc.setQueryData(queryKeys.sandbox("a"), { sandbox: sandbox("a") });
    applyEvent(qc, { topic: "sandboxes", data: null, ts: "t" });
    expect(qc.getQueryData(queryKeys.sandboxes)).toBeUndefined();
    expect(qc.getQueryData(queryKeys.sandbox("a"))).toBeDefined();
  });

  it("stores profiles, secrets and traffic snapshots", () => {
    const qc = client();
    applyEvent(qc, { topic: "profiles", data: [{ slug: "p", name: "p" }], ts: "t" });
    applyEvent(qc, { topic: "secrets", data: { stored: [], custom: [] }, ts: "t" });
    applyEvent(qc, { topic: "traffic", data: { blocked_hosts: [], allowed_hosts: [] }, ts: "t" });
    expect(qc.getQueryData(queryKeys.profiles)).toEqual([{ slug: "p", name: "p" }]);
    expect(qc.getQueryData(queryKeys.secrets)).toEqual({ stored: [], custom: [] });
    expect(qc.getQueryData(queryKeys.traffic)).toEqual({ blocked_hosts: [], allowed_hosts: [] });
  });

  it("flattens the raw fleet.Cache shape into CacheView before storing a caches snapshot", () => {
    const qc = client();
    applyEvent(qc, {
      topic: "caches",
      data: [
        {
          Slug: "go-mod",
          Dir: "go-mod",
          App: {
            name: "go-mod",
            description: "",
            host_path: "/home/jlugagne/go/pkg/mod",
            target_path: "/home/agent/go/pkg/mod",
            read_only: false,
            auto_attach: true,
            enabled: true,
          },
        },
      ],
      ts: "t",
    });
    expect(qc.getQueryData(queryKeys.caches)).toEqual([
      {
        slug: "go-mod",
        dir: "go-mod",
        name: "go-mod",
        description: "",
        host_path: "/home/jlugagne/go/pkg/mod",
        target_path: "/home/agent/go/pkg/mod",
        read_only: false,
        auto_attach: true,
        enabled: true,
      },
    ]);
  });

  it("updates kitStores and invalidates kitItems on kits events", () => {
    const qc = client();
    qc.setQueryData(queryKeys.kitItems, [{ name: "old" }]);
    const stores = [{ slug: "repo", name: "Repo" }];
    applyEvent(qc, { topic: "kits", data: stores, ts: "t" });
    expect(qc.getQueryData(queryKeys.kitStores)).toEqual(stores);
    expect(qc.getQueryState(queryKeys.kitItems)?.isInvalidated).toBe(true);
  });

  it("ignores malformed or null payloads for list and object topics", () => {
    const qc = client();
    qc.setQueryData(queryKeys.profiles, [{ slug: "p" }]);
    qc.setQueryData(queryKeys.policyRules, [{ id: "r" }]);
    qc.setQueryData(queryKeys.kitStores, [{ slug: "k" }]);
    qc.setQueryData(queryKeys.caches, [{ slug: "c" }]);
    qc.setQueryData(queryKeys.secrets, { stored: [], custom: [] });
    qc.setQueryData(queryKeys.traffic, { blocked_hosts: [], allowed_hosts: [] });
    qc.setQueryData(queryKeys.sandbox("a"), { sandbox: sandbox("a") });

    applyEvent(qc, { topic: "profiles", data: null, ts: "t" });
    applyEvent(qc, { topic: "policy-rules", data: "bad", ts: "t" });
    applyEvent(qc, { topic: "kits", data: { not: "array" }, ts: "t" });
    applyEvent(qc, { topic: "caches", data: null, ts: "t" });
    applyEvent(qc, { topic: "secrets", data: null, ts: "t" });
    applyEvent(qc, { topic: "traffic", data: [], ts: "t" });
    applyEvent(qc, { topic: "sandbox:a", data: null, ts: "t" });

    expect(qc.getQueryData(queryKeys.profiles)).toEqual([{ slug: "p" }]);
    expect(qc.getQueryData(queryKeys.policyRules)).toEqual([{ id: "r" }]);
    expect(qc.getQueryData(queryKeys.kitStores)).toEqual([{ slug: "k" }]);
    expect(qc.getQueryData(queryKeys.caches)).toEqual([{ slug: "c" }]);
    expect(qc.getQueryData(queryKeys.secrets)).toEqual({ stored: [], custom: [] });
    expect(qc.getQueryData(queryKeys.traffic)).toEqual({ blocked_hosts: [], allowed_hosts: [] });
    expect(qc.getQueryData(queryKeys.sandbox("a"))).toEqual({ sandbox: sandbox("a") });
  });

  it("ignores blocked and job topics", () => {
    const qc = client();
    applyEvent(qc, { topic: "blocked", data: { host: "x" }, ts: "t" });
    applyEvent(qc, { topic: "jobs:1", data: { kind: "output", chunk: "hi" }, ts: "t" });
    expect(qc.getQueryData(["blocked"])).toBeUndefined();
    expect(qc.getQueryData(["jobs:1"])).toBeUndefined();
  });
});
