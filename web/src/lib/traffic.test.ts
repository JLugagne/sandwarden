import { describe, expect, it } from "vitest";
import {
  bareHost,
  canonicalTrafficLog,
  classifyTraffic,
  conflictingExactRules,
  entryMatchesSandbox,
  groupBySandbox,
  hostMatches,
  isUrlPathResource,
  resolveTrafficSandbox,
  trafficKey,
} from "@/lib/traffic";
import type { LogEntry, PolicyRule } from "@/types";

function entry(host: string, vm = "box"): LogEntry {
  return { host, vm_name: vm, proxy_type: "https", rule: "", last_seen: "", since: "", count_since: 1 };
}

function rule(decision: string, resources: string[], sandbox = ""): PolicyRule {
  return {
    id: `${decision}-${resources.join()}-${sandbox}`,
    name: "",
    policy_id: "",
    scope: sandbox ? "local" : "global",
    applies_to: "",
    sandbox_id: sandbox || undefined,
    resource_type: "domain",
    decision,
    resources,
    origin: "",
    status: "",
    editable: true,
  };
}

describe("canonicalTrafficLog", () => {
  it("resolves sandbox ids to canonical names and drops orphaned log rows", () => {
    const sandboxes = [{ name: "My Box", id: "sbx-123" }];
    const log = {
      blocked_hosts: [
        entry("by-id.test", "sbx-123"),
        entry("by-name.test", "my-box"),
        entry("orphan.test", ""),
        entry("stale.test", "deleted-box"),
      ],
      allowed_hosts: [entry("allowed-by-id.test", "sbx-123")],
    };

    const canonical = canonicalTrafficLog(log, sandboxes);

    expect(canonical?.blocked_hosts?.map((e) => [e.host, e.vm_name])).toEqual([
      ["by-id.test", "My Box"],
      ["by-name.test", "My Box"],
    ]);
    expect(canonical?.allowed_hosts?.map((e) => [e.host, e.vm_name])).toEqual([
      ["allowed-by-id.test", "My Box"],
    ]);
    expect(resolveTrafficSandbox("orphan", sandboxes)).toBeUndefined();
    expect(entryMatchesSandbox(entry("by-id.test", "sbx-123"), sandboxes[0])).toBe(true);
  });

  it("leaves the log untouched before the sandbox list is available", () => {
    const log = { blocked_hosts: [entry("x.test", "box")], allowed_hosts: [] };
    expect(canonicalTrafficLog(log, undefined)).toBe(log);
  });
});

describe("hostMatches", () => {
  it("matches exact hosts, wildcards and ignores case and ports", () => {
    expect(hostMatches("api.example.com", "API.example.com:443")).toBe(true);
    expect(hostMatches("*.example.com", "a.b.example.com")).toBe(true);
    expect(hostMatches("*.example.com", "example.com")).toBe(false);
    expect(hostMatches("**.example.com", "cdn.example.com")).toBe(true);
    expect(hostMatches("*", "anything.test")).toBe(true);
    expect(hostMatches("example.com", "notexample.com")).toBe(false);
  });

  it("preserves unbracketed IPv6 addresses and strips ports only on single-colon or bracketed hosts", () => {
    expect(bareHost("::1")).toBe("::1");
    expect(bareHost("2001:db8::1")).toBe("2001:db8::1");
    expect(bareHost("[::1]:8080")).toBe("[::1]");
    expect(bareHost("[2001:db8::1]:443")).toBe("[2001:db8::1]");
    expect(bareHost("127.0.0.1:8080")).toBe("127.0.0.1");
    expect(bareHost("api.example.com:443")).toBe("api.example.com");
  });
});

describe("isUrlPathResource", () => {
  it("treats a lone trailing slash after the origin as no path", () => {
    expect(isUrlPathResource("https://api.example.com/")).toBe(false);
    expect(isUrlPathResource("api.example.com/")).toBe(false);
    expect(isUrlPathResource("https://api.example.com/admin")).toBe(true);
    expect(isUrlPathResource("api.example.com/v1")).toBe(true);
  });
});

describe("classifyTraffic", () => {
  it("moves blocked hosts covered by a rule out of pending", () => {
    const log = {
      blocked_hosts: [entry("new.test"), entry("allowed.test"), entry("denied.test"), entry("other.test", "box-2")],
      allowed_hosts: [entry("seen.test")],
    };
    const rules = [rule("allow", ["allowed.test"], "box"), rule("deny", ["denied.test"]), rule("allow", ["other.test"], "box")];

    const view = classifyTraffic(log, rules);

    expect(view.pending.map(trafficKey)).toEqual(["box\u0000new.test", "box-2\u0000other.test"]);
    expect(view.denied.map((e) => e.host)).toEqual(["denied.test"]);
    expect(view.allowed.map((e) => e.host).sort()).toEqual(["allowed.test", "seen.test"]);
  });

  it("lets a deny rule win over an allow rule", () => {
    const view = classifyTraffic({ blocked_hosts: [entry("x.test")], allowed_hosts: [] }, [
      rule("allow", ["x.test"]),
      rule("deny", ["*.test"]),
    ]);
    expect(view.denied).toHaveLength(1);
    expect(view.pending).toHaveLength(0);
  });

  it("does not list a host twice when it is both logged allowed and newly allowed", () => {
    const view = classifyTraffic({ blocked_hosts: [entry("x.test")], allowed_hosts: [entry("x.test")] }, [rule("allow", ["x.test"])]);
    expect(view.allowed).toHaveLength(1);
  });

  it("only lists deny rules scoped to the viewed sandbox plus global rules", () => {
    const rules = [rule("deny", ["a.test"], "box"), rule("deny", ["b.test"], "box-2"), rule("deny", ["global.test"])];

    const view = classifyTraffic(undefined, rules, "box");

    expect(view.denied.map((e) => e.host).sort()).toEqual(["a.test", "global.test"]);
  });

  it("keeps every deny rule when the view is not sandbox-scoped", () => {
    const rules = [rule("deny", ["a.test"], "box"), rule("deny", ["b.test"], "box-2"), rule("deny", ["global.test"])];

    const view = classifyTraffic(undefined, rules);

    expect(view.denied.map((e) => e.host).sort()).toEqual(["a.test", "b.test", "global.test"]);
  });

  it("does not render wildcard deny patterns as concrete hosts", () => {
    const view = classifyTraffic(undefined, [rule("deny", ["*.example.com", "exact.test"], "box")], "box");

    expect(view.denied.map((e) => e.host)).toEqual(["exact.test"]);
  });

  it("keeps blocked hosts pending when only catch-all wildcard rules match", () => {
    const log = {
      blocked_hosts: [entry("new.test"), entry("ok.test")],
      allowed_hosts: [],
    };
    const rules = [
      rule("deny", ["**"], "box"),
      rule("allow", ["*"], "box"),
      rule("allow", ["ok.test"], "box"),
    ];

    const view = classifyTraffic(log, rules, "box");

    expect(view.pending.map((e) => e.host)).toEqual(["new.test"]);
    expect(view.allowed.map((e) => e.host)).toEqual(["ok.test"]);
    expect(view.allowed[0].rule).toBe("allow-ok.test-box");
    expect(view.denied).toHaveLength(0);
  });

  it("ignores http-level and URL-path rules for host classification", () => {
    const httpDeny: PolicyRule = {
      ...rule("http-deny", ["https://api.test/admin"], "box"),
      resource_type: "http",
    };
    const pathAllow: PolicyRule = rule("allow", ["https://docs.test/public"], "box");
    const log = {
      blocked_hosts: [entry("api.test"), entry("docs.test")],
      allowed_hosts: [],
    };

    const view = classifyTraffic(log, [httpDeny, pathAllow], "box");

    expect(view.pending.map((e) => e.host)).toEqual(["api.test", "docs.test"]);
    expect(view.denied).toHaveLength(0);
    expect(view.allowed).toHaveLength(0);
  });

  it("respects applies_to when sandbox_id is absent on non-global rules", () => {
    const scopedRule: PolicyRule = {
      ...rule("deny", ["secret.test"]),
      scope: "local",
      applies_to: "box-2",
      sandbox_id: undefined,
    };
    const log = { blocked_hosts: [entry("secret.test", "box")], allowed_hosts: [] };

    const viewForBox = classifyTraffic(log, [scopedRule], "box");
    expect(viewForBox.pending.map((e) => e.host)).toEqual(["secret.test"]);
    expect(viewForBox.denied).toHaveLength(0);

    const viewForBox2 = classifyTraffic(undefined, [scopedRule], "box-2");
    expect(viewForBox2.denied).toHaveLength(1);
    expect(viewForBox2.denied[0].vm_name).toBe("box-2");
  });

  it("ignores disabled and inactive rules for both pending and synthetic denied lists", () => {
    const disabled: PolicyRule = { ...rule("deny", ["disabled.test"], "box"), status: "disabled" };
    const inactive: PolicyRule = { ...rule("allow", ["inactive.test"], "box"), status: "inactive" };
    const log = {
      blocked_hosts: [entry("disabled.test"), entry("inactive.test")],
      allowed_hosts: [],
    };

    const view = classifyTraffic(log, [disabled, inactive], "box");

    expect(view.pending.map((e) => e.host)).toEqual(["disabled.test", "inactive.test"]);
    expect(view.denied).toHaveLength(0);
    expect(view.allowed).toHaveLength(0);
  });
});

describe("conflictingExactRules", () => {
  it("returns only editable single-resource exact rules matching the opposite decision and scope", () => {
    const rules: PolicyRule[] = [
      rule("deny", ["x.test"], "box"),
      rule("deny", ["*.test"], "box"),
      rule("deny", ["x.test", "y.test"], "box"),
      { ...rule("deny", ["x.test"], "box"), id: "ro", editable: false },
      rule("deny", ["x.test"], "box-2"),
      rule("allow", ["x.test"], "box"),
    ];

    const matches = conflictingExactRules(rules, entry("x.test", "box"), "allow");
    expect(matches.map((r) => r.id)).toEqual(["deny-x.test-box"]);
  });

  it("never deletes a global rule when acting from a scoped sandbox view", () => {
    const globalDeny = rule("deny", ["ads.test"]);
    const syntheticGlobal = entry("ads.test", "");

    expect(conflictingExactRules([globalDeny], syntheticGlobal, "allow", "box")).toEqual([]);
    expect(conflictingExactRules([globalDeny], syntheticGlobal, "allow").map((r) => r.id)).toEqual(["deny-ads.test-"]);
  });

  it("ignores disabled, http-level and path rules when finding conflicts", () => {
    const rules: PolicyRule[] = [
      { ...rule("deny", ["x.test"], "box"), status: "disabled" },
      { ...rule("http-deny", ["x.test"], "box"), resource_type: "http" },
      rule("deny", ["https://x.test/admin"], "box"),
    ];

    expect(conflictingExactRules(rules, entry("x.test", "box"), "allow")).toEqual([]);
  });
});

describe("groupBySandbox", () => {
  it("batches hosts per sandbox without duplicates", () => {
    const groups = groupBySandbox([entry("a.test"), entry("b.test"), entry("a.test"), entry("c.test", "box-2")]);
    expect(groups).toEqual({ box: ["a.test", "b.test"], "box-2": ["c.test"] });
  });

  it("uses fallbackSandbox when vm_name is empty", () => {
    const groups = groupBySandbox([entry("global.test", ""), entry("other.test", "box-2")], "box");
    expect(groups).toEqual({ box: ["global.test"], "box-2": ["other.test"] });
  });
});
