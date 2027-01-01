package sbx

import (
	"encoding/json"
	"testing"
)

func TestLogEntryUnmarshalAcceptsSandboxAliases(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"vm_name", `{"host":"a.test","vm_name":"box","proxy_type":"https","rule":"default-deny","count_since":1}`, "box"},
		{"sandbox_name", `{"host":"a.test","sandbox_name":"box","proxy_type":"https","rule":"default-deny","count_since":1}`, "box"},
		{"sandbox", `{"host":"a.test","sandbox":"box","proxy_type":"https","rule":"default-deny","count_since":1}`, "box"},
		{"sandbox_id", `{"host":"a.test","sandbox_id":"sbx-123","proxy_type":"https","rule":"default-deny","count_since":1}`, "sbx-123"},
		{"vm", `{"host":"a.test","vm":"box","proxy_type":"https","rule":"default-deny","count_since":1}`, "box"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var entry LogEntry
			if err := json.Unmarshal([]byte(tc.raw), &entry); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if entry.VMName != tc.want {
				t.Fatalf("VMName = %q, want %q", entry.VMName, tc.want)
			}
			if entry.Host != "a.test" || entry.ProxyType != "https" || entry.Rule != "default-deny" || entry.CountSince != 1 {
				t.Fatalf("other fields not decoded: %+v", entry)
			}
		})
	}
}
