package sbx

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestParseNetworkPolicy(t *testing.T) {
	cases := []struct {
		in   string
		want NetworkPolicy
	}{
		{"", ""},
		{"default", ""},
		{"inherit", ""},
		{"open", NetworkPolicyOpen},
		{"allow-all", NetworkPolicyOpen},
		{"balanced", NetworkPolicyBalanced},
		{"BALANCED", NetworkPolicyBalanced},
		{"closed", NetworkPolicyClosed},
		{"close", NetworkPolicyClosed},
		{"deny-all", NetworkPolicyClosed},
		{"locked-down", NetworkPolicyClosed},
	}
	for _, tc := range cases {
		got, err := ParseNetworkPolicy(tc.in)
		if err != nil {
			t.Fatalf("ParseNetworkPolicy(%q): %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ParseNetworkPolicy(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if _, err := ParseNetworkPolicy("wide"); err == nil {
		t.Fatal("ParseNetworkPolicy accepted an unknown preset")
	}
}

func TestApplyNetworkPolicyScopesWildcard(t *testing.T) {
	cases := []struct {
		policy NetworkPolicy
		action string
	}{
		{NetworkPolicyOpen, "allow"},
		{NetworkPolicyClosed, "deny"},
	}
	for _, tc := range cases {
		t.Run(string(tc.policy), func(t *testing.T) {
			var body struct {
				Actions []PolicyAction `json:"actions"`
			}
			socket := newUnixServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/policy/network/rules" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				_, _ = w.Write([]byte(`{"results":[{"action":"` + tc.action + `","created":[{"resource":"**","rule_id":"r1"}]}]}`))
			})

			results, err := New(socket).ApplyNetworkPolicy(context.Background(), "box", tc.policy)
			if err != nil {
				t.Fatalf("ApplyNetworkPolicy: %v", err)
			}
			if len(results) != 1 {
				t.Fatalf("results = %+v, want one result", results)
			}
			if len(body.Actions) != 1 {
				t.Fatalf("actions = %+v, want one action", body.Actions)
			}
			action := body.Actions[0]
			if action.Action != tc.action || action.SandboxID != "box" || len(action.Resources) != 1 || action.Resources[0] != "**" {
				t.Fatalf("action = %+v, want %s ** scoped to box", action, tc.action)
			}
		})
	}
}

func TestApplyNetworkPolicyBalancedAddsNoRule(t *testing.T) {
	called := false
	socket := newUnixServer(t, func(w http.ResponseWriter, r *http.Request) {
		called = true
		http.Error(w, "unexpected request", http.StatusInternalServerError)
	})

	results, err := New(socket).ApplyNetworkPolicy(context.Background(), "box", NetworkPolicyBalanced)
	if err != nil {
		t.Fatalf("ApplyNetworkPolicy: %v", err)
	}
	if called {
		t.Fatal("balanced must not mutate the daemon policy")
	}
	if len(results) != 0 {
		t.Fatalf("results = %+v, want none", results)
	}
}

func TestApplyNetworkPolicyRejectsMissingSandbox(t *testing.T) {
	if _, err := New("").ApplyNetworkPolicy(context.Background(), " ", NetworkPolicyOpen); err == nil {
		t.Fatal("ApplyNetworkPolicy accepted an empty sandbox")
	}
}

func TestApplyNetworkPolicyRejectsDaemonError(t *testing.T) {
	socket := newUnixServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[{"action":"deny","error":"denied by governance"}]}`))
	})
	if _, err := New(socket).ApplyNetworkPolicy(context.Background(), "box", NetworkPolicyClosed); err == nil {
		t.Fatal("ApplyNetworkPolicy ignored a failed action")
	}
}
