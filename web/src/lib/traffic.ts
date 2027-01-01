import type { LogEntry, PolicyLog, PolicyRule } from "@/types";

/** Proxy log split by what the user still has to decide. */
export interface TrafficView {
  /** Blocked hosts no allow or deny rule covers yet. */
  pending: LogEntry[];
  /** Blocked hosts an explicit deny rule covers. */
  denied: LogEntry[];
  /** Hosts the proxy let through, plus blocked ones an allow rule now covers. */
  allowed: LogEntry[];
}

export function trafficKey(entry: LogEntry): string {
  return `${entry.vm_name}\u0000${entry.host}`;
}

export function bareHost(host: string): string {
  let h = host.trim().toLowerCase();
  h = h.replace(/^[a-z][a-z0-9+.-]*:\/\//, ""); // strip scheme (http://, https://)
  h = h.replace(/\/.*$/, ""); // strip trailing path
  if (h.startsWith("[")) {
    // Bracketed IPv6 literal, optionally followed by :port (e.g. [::1]:8080).
    return h.replace(/(\]):\d+$/, "$1");
  }
  // Only strip :port when there is a single colon so unbracketed IPv6 (::1, 2001:db8::1) is preserved.
  const colon = h.indexOf(":");
  if (colon !== -1 && h.indexOf(":", colon + 1) === -1) {
    return h.replace(/:\d+$/, "");
  }
  return h;
}

export function isCatchAllResource(resource: string): boolean {
  const want = bareHost(resource);
  return want === "*" || want === "**";
}

export function isHttpRule(rule: PolicyRule): boolean {
  const decision = (rule.decision ?? "").trim().toLowerCase();
  if (decision.startsWith("http-") || decision.startsWith("http_")) return true;
  return (rule.resource_type ?? "").trim().toLowerCase() === "http";
}

export function isUrlPathResource(resource: string): boolean {
  const normalized = resource.trim().toLowerCase().replace(/^[a-z][a-z0-9+.-]*:\/\//, "");
  const slash = normalized.indexOf("/");
  if (slash === -1) return false;
  return slash < normalized.length - 1;
}

export function isRuleActive(rule: PolicyRule): boolean {
  const status = (rule.status ?? "").trim().toLowerCase();
  return status !== "disabled" && status !== "inactive";
}

/** Whether an entry in Denied was synthesized from a policy rule rather than a proxy log event. */
export function isSyntheticTrafficEntry(entry: LogEntry): boolean {
  return entry.count_since === 0 && !entry.last_seen && !entry.since;
}

export function sandboxMatches(a: string | undefined, b: string | undefined): boolean {
  if (!a && !b) return true;
  if (!a || !b) return false;
  const normA = a.trim().toLowerCase();
  const normB = b.trim().toLowerCase();
  if (normA === normB) return true;
  const slugA = normA.replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
  const slugB = normB.replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
  return slugA === slugB;
}

export interface SandboxRef {
  name: string;
  id?: string;
}

/**
 * Maps a proxy log entry's `vm_name` to the sandbox it belongs to. The daemon
 * can report a sandbox id, a display name, or a slug; known ids and names are
 * resolved to the canonical sandbox name. Returns undefined for entries that
 * do not belong to any listed sandbox (for example stale log rows from a
 * deleted sandbox or unattributed global rows), so the "All sandboxes" view
 * never counts hosts no sandbox view can show.
 */
export function resolveTrafficSandbox(vmName: string | undefined, sandboxes: SandboxRef[] | undefined): string | undefined {
  if (!vmName) return undefined;
  if (!sandboxes?.length) return vmName;
  for (const sandbox of sandboxes) {
    if (!sandbox.name) continue;
    if (sandboxMatches(vmName, sandbox.name) || (sandbox.id ? sandboxMatches(vmName, sandbox.id) : false)) {
      return sandbox.name;
    }
  }
  return undefined;
}

/** Resolves log entry sandbox names/ids to canonical names, dropping orphan rows. */
export function canonicalTrafficLog(log: PolicyLog | undefined, sandboxes: SandboxRef[] | undefined): PolicyLog | undefined {
  if (!log || !sandboxes?.length) return log;
  const mapEntries = (entries: LogEntry[] | null | undefined): LogEntry[] => {
    const out: LogEntry[] = [];
    for (const entry of entries ?? []) {
      const name = resolveTrafficSandbox(entry.vm_name, sandboxes);
      if (!name) continue;
      out.push(name === entry.vm_name ? entry : { ...entry, vm_name: name });
    }
    return out;
  };
  return {
    blocked_hosts: mapEntries(log.blocked_hosts),
    allowed_hosts: mapEntries(log.allowed_hosts),
  };
}

/** Whether a proxy log entry concerns a given sandbox (matching name, slug or id). */
export function entryMatchesSandbox(entry: LogEntry, sandbox: SandboxRef): boolean {
  if (sandboxMatches(entry.vm_name, sandbox.name)) return true;
  return Boolean(sandbox.id) && sandboxMatches(entry.vm_name, sandbox.id);
}

/** Whether a policy resource pattern (exact, `*.domain`, `**.domain` or `*`) covers host. */
export function hostMatches(pattern: string, host: string): boolean {
  const want = bareHost(pattern);
  const got = bareHost(host);
  if (want === "*" || want === "**") return true;
  const wildcard = /^\*{1,2}\./.exec(want);
  if (wildcard) return got.endsWith(want.slice(wildcard[0].length - 1));
  return want === got;
}

function ruleScopeSandbox(rule: PolicyRule): string {
  if (rule.sandbox_id) return rule.sandbox_id;
  if ((rule.scope ?? "").trim().toLowerCase() === "global") return "";
  return rule.applies_to || "";
}

function appliesTo(rule: PolicyRule, sandbox: string): boolean {
  const target = ruleScopeSandbox(rule);
  return !target || sandboxMatches(target, sandbox);
}

function decisionMatch(rules: PolicyRule[], entry: LogEntry): { decision: "allow" | "deny"; rule: PolicyRule } | null {
  let allowedRule: PolicyRule | null = null;
  for (const rule of rules) {
    if (!isRuleActive(rule)) continue;
    if (isHttpRule(rule)) continue;
    if (!appliesTo(rule, entry.vm_name)) continue;
    const matched = (rule.resources ?? []).some(
      (resource) => !isCatchAllResource(resource) && !isUrlPathResource(resource) && hostMatches(resource, entry.host),
    );
    if (!matched) continue;
    const decision = (rule.decision ?? "").toLowerCase();
    if (decision.includes("deny")) return { decision: "deny", rule };
    if (decision.includes("allow") && !allowedRule) allowedRule = rule;
  }
  return allowedRule ? { decision: "allow", rule: allowedRule } : null;
}

/**
 * Editable, single-resource host rules on the same target scope whose decision
 * contradicts `decision`, so overriding a decided host removes the conflicting
 * exact rule instead of leaving it stuck under deny-wins precedence.
 */
export function conflictingExactRules(
  rules: PolicyRule[],
  entry: LogEntry,
  decision: "allow" | "deny",
  fallbackSandbox?: string,
): PolicyRule[] {
  const opposite = decision === "allow" ? "deny" : "allow";
  const targetSandbox = entry.vm_name || fallbackSandbox || "";
  const wantHost = bareHost(entry.host);
  return rules.filter((rule) => {
    if (!rule.editable || !rule.id || !isRuleActive(rule) || isHttpRule(rule)) return false;
    const ruleDecision = (rule.decision ?? "").toLowerCase();
    if (!ruleDecision.includes(opposite)) return false;
    const resources = rule.resources ?? [];
    if (resources.length !== 1) return false;
    const res = resources[0];
    if (isCatchAllResource(res) || isUrlPathResource(res) || res.includes("*")) return false;
    if (bareHost(res) !== wantHost) return false;
    const scope = ruleScopeSandbox(rule);
    if (!targetSandbox) return !scope;
    return Boolean(scope) && sandboxMatches(scope, targetSandbox);
  });
}

function ruleLabel(rule: PolicyRule): string {
  return rule.name || rule.id || rule.decision;
}

/**
 * Splits a proxy log into pending / denied / allowed. Catch-all rules (`*`,
 * `**`) and HTTP/path rules do not remove a host from pending. When `sandbox`
 * is given the view is scoped to that sandbox: other sandboxes' rules are
 * ignored while global rules still apply. Without a scope every rule is
 * considered.
 */
export function classifyTraffic(log: PolicyLog | undefined, rules: PolicyRule[], sandbox?: string): TrafficView {
  const view: TrafficView = { pending: [], denied: [], allowed: [] };
  const allowed = new Map<string, LogEntry>();
  const denied = new Map<string, LogEntry>();
  for (const entry of log?.allowed_hosts ?? []) allowed.set(trafficKey(entry), entry);
  for (const entry of log?.blocked_hosts ?? []) {
    const match = decisionMatch(rules, entry);
    if (match?.decision === "deny") {
      denied.set(trafficKey(entry), { ...entry, rule: ruleLabel(match.rule) });
    } else if (match?.decision === "allow") {
      if (!allowed.has(trafficKey(entry))) {
        allowed.set(trafficKey(entry), { ...entry, rule: ruleLabel(match.rule) });
      }
    } else {
      view.pending.push(entry);
    }
  }

  // Include explicit deny rules so rejected domains are visible even before or without logged proxy events
  for (const rule of rules) {
    if (!isRuleActive(rule) || isHttpRule(rule)) continue;
    if (!(rule.decision ?? "").toLowerCase().includes("deny")) continue;
    const scopeSandbox = ruleScopeSandbox(rule);
    // A scoped view only surfaces rules global to every sandbox or attached to
    // the sandbox being viewed, never another sandbox's rules.
    if (sandbox && scopeSandbox && !sandboxMatches(scopeSandbox, sandbox)) continue;
    for (const res of rule.resources ?? []) {
      if (isCatchAllResource(res) || isUrlPathResource(res)) continue;
      const host = bareHost(res);
      // Wildcard patterns are not concrete hosts: listing them in a Host
      // column would read as a recorded host instead of a policy pattern.
      if (!host || host.includes("*")) continue;
      const alreadyCovered = [...denied.values()].some(
        (e) => hostMatches(res, e.host) && (!scopeSandbox || sandboxMatches(e.vm_name, scopeSandbox)),
      );
      if (alreadyCovered) continue;
      const syntheticEntry: LogEntry = {
        host,
        vm_name: scopeSandbox,
        proxy_type: rule.origin || "policy",
        rule: rule.name || rule.id || "deny",
        last_seen: "",
        since: "",
        count_since: 0,
      };
      denied.set(trafficKey(syntheticEntry), syntheticEntry);
    }
  }

  view.allowed = [...allowed.values()];
  view.denied = [...denied.values()];
  return view;
}

/** Hosts per sandbox, so one policy action covers a whole selection. */
export function groupBySandbox(entries: LogEntry[], fallbackSandbox = ""): Record<string, string[]> {
  const groups: Record<string, string[]> = {};
  for (const entry of entries) {
    const vm = entry.vm_name || fallbackSandbox;
    const hosts = (groups[vm] ??= []);
    if (!hosts.includes(entry.host)) hosts.push(entry.host);
  }
  return groups;
}
