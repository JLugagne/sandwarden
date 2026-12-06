package sbx

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// NetworkPolicy is the create-time egress posture applied to one sandbox. It
// mirrors the sbx presets: Open allows every host, Balanced keeps the daemon's
// preset plus the agent kit rules, and Closed denies every host.
type NetworkPolicy string

const (
	NetworkPolicyOpen     NetworkPolicy = "open"
	NetworkPolicyBalanced NetworkPolicy = "balanced"
	NetworkPolicyClosed   NetworkPolicy = "closed"
)

// ParseNetworkPolicy normalizes a user-supplied preset name. An empty value
// means no sandbox-scoped override.
func ParseNetworkPolicy(raw string) (NetworkPolicy, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "default", "inherit":
		return "", nil
	case "open", "allow-all", "allow_all", "allowall":
		return NetworkPolicyOpen, nil
	case "balanced", "balance":
		return NetworkPolicyBalanced, nil
	case "closed", "close", "deny-all", "deny_all", "denyall", "locked-down", "locked_down", "locked", "lockdown":
		return NetworkPolicyClosed, nil
	default:
		return "", fmt.Errorf("invalid network policy %q (must be open, balanced or closed)", raw)
	}
}

// ApplyNetworkPolicy applies a sandbox-scoped override for the chosen preset.
// Balanced adds no rule: the sandbox keeps the daemon's global preset and the
// allow rules its agent kit declares.
func (c *Client) ApplyNetworkPolicy(ctx context.Context, sandbox string, policy NetworkPolicy) ([]PolicyActionResult, error) {
	normalized, err := ParseNetworkPolicy(string(policy))
	if err != nil {
		return nil, err
	}
	if normalized == "" || normalized == NetworkPolicyBalanced {
		return nil, nil
	}
	sandbox = strings.TrimSpace(sandbox)
	if sandbox == "" {
		return nil, errors.New("sandbox name is required")
	}
	action := PolicyAction{SandboxID: sandbox}
	switch normalized {
	case NetworkPolicyOpen:
		action.Action = "allow"
		action.Resources = []string{"**"}
	case NetworkPolicyClosed:
		action.Action = "deny"
		action.Resources = []string{"**"}
	}
	results, err := c.ModifyPolicy(ctx, action)
	if err != nil {
		return nil, err
	}
	for _, result := range results {
		if result.Failed() {
			return nil, errors.New(result.Error)
		}
	}
	return results, nil
}

// PolicyAction is one mutation in a POST /policy/network/rules request.
//
// Action is allow, deny, http-allow, http-deny, remove-resource or remove-id.
// SandboxID scopes the rule to a single sandbox; empty means global.
type PolicyAction struct {
	Action    string   `json:"action"`
	Resources []string `json:"resources,omitempty"`
	SandboxID string   `json:"sandbox_id,omitempty"`
	ID        string   `json:"id,omitempty"`
}

// PolicyRuleRef identifies a rule created, matched or removed by a mutation.
type PolicyRuleRef struct {
	Resource string `json:"resource"`
	RuleID   string `json:"rule_id"`
	RuleName string `json:"rule_name"`
}

// PolicyActionResult is the daemon's per-action outcome. Error is set (and the
// action failed) when the daemon rejected that action.
type PolicyActionResult struct {
	Action    string          `json:"action"`
	Resources []string        `json:"resources,omitempty"`
	SandboxID string          `json:"sandbox_id,omitempty"`
	Error     string          `json:"error,omitempty"`
	Created   []PolicyRuleRef `json:"created,omitempty"`
	Existing  []PolicyRuleRef `json:"existing,omitempty"`
	Removed   []PolicyRuleRef `json:"removed,omitempty"`
}

// Failed reports whether the daemon rejected this action.
func (r PolicyActionResult) Failed() bool { return r.Error != "" }

type policyModifyResponse struct {
	Results []PolicyActionResult `json:"results"`
}

// ModifyPolicy applies one or more rule mutations and returns each outcome.
func (c *Client) ModifyPolicy(ctx context.Context, actions ...PolicyAction) ([]PolicyActionResult, error) {
	if len(actions) == 0 {
		return nil, errors.New("no policy actions given")
	}
	var resp policyModifyResponse
	body := map[string]any{"actions": actions}
	if err := c.doJSON(ctx, http.MethodPost, "/policy/network/rules", body, &resp); err != nil {
		return nil, err
	}
	return resp.Results, nil
}

// ListPolicyRules returns the daemon's rules. sandbox empty lists every rule;
// a sandbox name filters to the rules that apply to it.
func (c *Client) ListPolicyRules(ctx context.Context, sandbox string) ([]PolicyRule, error) {
	q := url.Values{}
	q.Set("type", "all")
	if sandbox != "" {
		q.Set("sandbox", sandbox)
	}
	var resp struct {
		Rules []PolicyRule `json:"rules"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/policy/network/rules?"+q.Encode(), nil, &resp); err != nil {
		return nil, err
	}
	return resp.Rules, nil
}

// PolicyLog returns the proxy's allowed/blocked host log.
func (c *Client) PolicyLog(ctx context.Context) (PolicyLog, error) {
	var out PolicyLog
	err := c.doJSON(ctx, http.MethodGet, "/policy/network/log", nil, &out)
	return out, err
}

// NotFound reports whether the daemon rejected the action because the target
// rule no longer exists.
func (r PolicyActionResult) NotFound() bool {
	return r.Failed() && strings.Contains(r.Error, "not found")
}
