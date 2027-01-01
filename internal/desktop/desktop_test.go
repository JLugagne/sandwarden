package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/JLugagne/sandwarden/internal/app"
	"github.com/JLugagne/sandwarden/internal/fleet"
	"github.com/JLugagne/sandwarden/internal/sbx"
	"github.com/JLugagne/sandwarden/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

type fakeDaemon struct {
	mu        sync.Mutex
	sandboxes []string
	actions   []sbx.PolicyAction
}

func (f *fakeDaemon) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/sandbox":
			out := make([]map[string]any, 0, len(f.sandboxes))
			for _, name := range f.sandboxes {
				out = append(out, map[string]any{
					"id": name, "name": name, "status": "running", "workspace": "/w",
				})
			}
			_ = json.NewEncoder(w).Encode(out)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/sandbox/"):
			name := strings.TrimPrefix(r.URL.Path, "/sandbox/")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": name, "name": name, "status": "running", "workspace": "/w",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/policy/network/log":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"blocked_hosts": []map[string]any{
					{"host": "evil.example", "vm_name": "box", "proxy_type": "http", "rule": "default-deny", "last_seen": "2026-01-01T00:00:00Z", "count_since": 3},
					{"host": "other.example", "vm_name": "other", "proxy_type": "http", "rule": "default-deny", "last_seen": "2026-01-01T00:00:00Z", "count_since": 1},
				},
				"allowed_hosts": []map[string]any{},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/policy/network/rules":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"rules": []map[string]any{
					{"id": "r1", "decision": "allow", "resources": []string{"ok.example"}, "scope": "global", "editable": true},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/policy/network/rules":
			f.handlePolicy(w, r)
		default:
			http.NotFound(w, r)
		}
	}
}

func (f *fakeDaemon) handlePolicy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Actions []sbx.PolicyAction `json:"actions"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.actions = append(f.actions, body.Actions...)
	results := make([]map[string]any, 0, len(body.Actions))
	for _, action := range body.Actions {
		results = append(results, map[string]any{
			"action":    action.Action,
			"resources": action.Resources,
		})
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
}

func (f *fakeDaemon) appliedActions() []sbx.PolicyAction {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sbx.PolicyAction(nil), f.actions...)
}

// shortTempDir keeps unix socket paths inside the 104-byte limit macOS enforces.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "sw")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// newTestDesktop wires the binding service against a fake daemon over a unix
// socket, mirroring the old HTTP handler tests.
func newTestDesktop(t *testing.T, sandboxes ...string) (*Desktop, *app.App, *fakeDaemon) {
	t.Helper()
	fake := &fakeDaemon{sandboxes: sandboxes}
	socket := filepath.Join(shortTempDir(t), "sandboxd.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	daemon := &http.Server{Handler: fake.handler()}
	go func() { _ = daemon.Serve(listener) }()
	t.Cleanup(func() { _ = daemon.Close() })

	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	fl, err := fleet.Open(filepath.Join(t.TempDir(), "config"))
	if err != nil {
		t.Fatalf("open fleet: %v", err)
	}
	core := app.New(sbx.New(socket), st, fl)
	return New(core, context.Background(), "test"), core, fake
}

func TestListSandboxes(t *testing.T) {
	d, _, _ := newTestDesktop(t, "box")

	summaries, err := d.ListSandboxes()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(summaries) != 1 || summaries[0].Name != "box" {
		t.Fatalf("unexpected summaries: %+v", summaries)
	}
	if summaries[0].Connect.Run != "sbx run --name box" {
		t.Fatalf("unexpected connect command: %+v", summaries[0].Connect)
	}
}

func TestSbxCompatibilityAlwaysRefreshes(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-sbx")
	content := "#!/bin/sh\n" +
		"if [ \"$1\" = \"version\" ]; then\n" +
		"  if [ \"$2\" = \"--json\" ]; then\n" +
		"    printf '{\"client\":{\"version\":\"%s\"}' \"$FAKE_SBX_VERSION\"\n" +
		"    if [ -n \"${FAKE_SBX_SERVER_JSON:-}\" ]; then printf ',\"server\":%s' \"$FAKE_SBX_SERVER_JSON\"; fi\n" +
		"    printf '}\\n'\n" +
		"    exit 0\n" +
		"  fi\n" +
		"  printf '%s\\n' \"$FAKE_SBX_VERSION\"\n" +
		"fi\n" +
		"exit 0\n"
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake sbx: %v", err)
	}
	t.Setenv("SBX_BINARY", script)
	t.Setenv("FAKE_SBX_VERSION", "sbx version: v0.43.0 abc")

	d, _, _ := newTestDesktop(t)

	first, err := d.SbxCompatibility()
	if err != nil {
		t.Fatalf("compatibility: %v", err)
	}
	if first.Version != "v0.43.0" {
		t.Fatalf("first version = %q, want v0.43.0", first.Version)
	}

	// The user upgrades sbx while the app keeps running.
	t.Setenv("FAKE_SBX_VERSION", "sbx version: v0.54.0 abc")

	second, err := d.SbxCompatibility()
	if err != nil {
		t.Fatalf("compatibility: %v", err)
	}
	if second.Version != "v0.54.0" {
		t.Fatalf("compatibility served the cached version %q, want v0.54.0", second.Version)
	}
	for _, feature := range second.Features {
		if feature.ID == sbx.FeatureSbxPort && !feature.Supported {
			t.Fatalf("sbx port feature still reported unsupported on %s", second.Version)
		}
	}
}

func TestSbxCompatibilityExposesBothVersionsAndRestartFlag(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-sbx")
	content := "#!/bin/sh\n" +
		"if [ \"$1\" = \"version\" ]; then\n" +
		"  if [ \"$2\" = \"--json\" ]; then\n" +
		"    printf '{\"client\":{\"version\":\"%s\"}' \"$FAKE_SBX_VERSION\"\n" +
		"    if [ -n \"${FAKE_SBX_SERVER_JSON:-}\" ]; then printf ',\"server\":%s' \"$FAKE_SBX_SERVER_JSON\"; fi\n" +
		"    printf '}\\n'\n" +
		"    exit 0\n" +
		"  fi\n" +
		"  printf '%s\\n' \"$FAKE_SBX_VERSION\"\n" +
		"fi\n" +
		"exit 0\n"
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake sbx: %v", err)
	}
	t.Setenv("SBX_BINARY", script)
	t.Setenv("FAKE_SBX_VERSION", "sbx version: v0.54.1 abc")
	t.Setenv("FAKE_SBX_SERVER_JSON", `{"state":"running","version":"v0.43.0"}`)

	d, _, _ := newTestDesktop(t)
	info, err := d.SbxCompatibility()
	if err != nil {
		t.Fatalf("compatibility: %v", err)
	}
	if info.ClientVersion != "v0.54.1" || info.DaemonVersion != "v0.43.0" {
		t.Fatalf("client = %q, daemon = %q", info.ClientVersion, info.DaemonVersion)
	}
	if !info.DaemonRestartRequired {
		t.Fatal("daemon_restart_required should be true")
	}
	if info.Version != "v0.43.0" {
		t.Fatalf("effective version = %q, want v0.43.0", info.Version)
	}
}

func TestSandboxTrafficIsFiltered(t *testing.T) {
	d, _, _ := newTestDesktop(t, "box", "other")

	log, err := d.SandboxTraffic("box")
	if err != nil {
		t.Fatalf("traffic: %v", err)
	}
	if len(log.BlockedHosts) != 1 || log.BlockedHosts[0].VMName != "box" {
		t.Fatalf("expected only box entries, got %+v", log.BlockedHosts)
	}
}

func TestSandboxPolicyActionIsScoped(t *testing.T) {
	d, _, fake := newTestDesktop(t, "box")

	if _, err := d.SandboxPolicyAction("box", "allow", []string{"api.example.com"}); err != nil {
		t.Fatalf("policy action: %v", err)
	}
	actions := fake.appliedActions()
	if len(actions) != 1 || actions[0].SandboxID != "box" || actions[0].Resources[0] != "api.example.com" {
		t.Fatalf("unexpected actions: %+v", actions)
	}
}

func TestCreateSandboxRunsJob(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-sbx")
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	content := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + argsFile + "\nprintf 'created\\n'\n"
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake sbx: %v", err)
	}
	t.Setenv("SBX_BINARY", script)

	d, _, _ := newTestDesktop(t, "box")

	jobID, err := d.CreateSandbox(CreateSandboxRequest{
		Agent:      "shell",
		Name:       "new-box",
		CPUs:       2,
		Memory:     "4g",
		JobID:      "job-1",
		Publish:    []string{"8080:80"},
		Env:        []string{"A=B"},
		EnvFiles:   []string{"/tmp/api.env"},
		SkillsMode: "readonly",
		StaticMCP:  []string{"notion,atlassian"},
		KitArgs:    []string{"repo=acme/app"},
		Workspaces: []WorkspaceSpec{{Path: "/tmp/work", Target: "/srv/work", ReadOnly: true}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if jobID != "job-1" {
		t.Fatalf("job id: got %q", jobID)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		job, err := d.Job("job-1")
		if err != nil {
			t.Fatalf("job: %v", err)
		}
		if job.Status != "running" {
			if job.Status != "done" {
				t.Fatalf("job failed: %+v", job)
			}
			if !strings.Contains(job.Output, "created") {
				t.Fatalf("expected output to be captured, got %q", job.Output)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for job")
		}
		time.Sleep(20 * time.Millisecond)
	}

	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read args: %v", err)
	}
	got := strings.TrimSpace(string(args))
	for _, want := range []string{
		"create", "shell", "/tmp/work:/srv/work:ro", "--name new-box", "--cpus 2", "--memory 4g",
		"-p 8080:80", "-e A=B", "--kit-arg repo=acme/app", "--env-file /tmp/api.env",
		"--skills readonly", "--static-mcp notion,atlassian",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected args to contain %q, got %q", want, got)
		}
	}
}

func TestBridgeEmitsHubEnvelopes(t *testing.T) {
	d, core, _ := newTestDesktop(t, "box")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan app.Event, 4)
	go Bridge(ctx, d, func(event app.Event) { events <- event })

	deadline := time.Now().Add(3 * time.Second)
	for {
		core.Notify(app.TopicSandboxes)
		select {
		case event := <-events:
			if event.Topic != app.TopicSandboxes {
				t.Fatalf("unexpected topic: %q", event.Topic)
			}
			sums, ok := event.Data.([]app.SandboxSummary)
			if !ok || len(sums) != 1 || sums[0].Name != "box" {
				t.Fatalf("unexpected payload: %#v", event.Data)
			}
			return
		case <-time.After(50 * time.Millisecond):
			if time.Now().After(deadline) {
				t.Fatal("timed out waiting for hub event")
			}
		}
	}
}

func TestCachesCreateAttachDetach(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-sbx")
	content := "#!/bin/sh\ncase \"$1\" in inspect) printf '{\"runtime_mounts\":[]}' ;; esac\nexit 0\n"
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake sbx: %v", err)
	}
	t.Setenv("SBX_BINARY", script)

	d, _, _ := newTestDesktop(t, "box")

	cache, err := d.CreateCache(CacheInput{
		Name: "go-mod", HostPath: "/tmp/cache/go", TargetPath: "/home/agent/go/pkg/mod", AutoAttach: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create cache: %v", err)
	}

	if _, err := d.CreateCache(CacheInput{Name: "bad", HostPath: "relative", TargetPath: "/x", Enabled: true}); err == nil {
		t.Fatal("expected validation error for relative host path")
	}

	if err := d.AttachCache("box", cache.Slug); err != nil {
		t.Fatalf("attach: %v", err)
	}
	detail, err := d.SandboxDetail("box")
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if len(detail.Caches) != 1 || detail.Caches[0].Name != "go-mod" {
		t.Fatalf("unexpected detail caches: %+v", detail.Caches)
	}

	if err := d.DetachCache("box", cache.Slug); err != nil {
		t.Fatalf("detach: %v", err)
	}
}

func TestAssetMiddlewareServesSPAShell(t *testing.T) {
	assets := fstest.MapFS{
		"index.html":    {Data: []byte("<html>shell</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}

	var gotPath string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte("ok"))
	})
	handler := AssetMiddleware(assets)(next)

	cases := []struct {
		name     string
		path     string
		accept   string
		wantPath string
	}{
		{"deep link falls back to the shell", "/sandboxes/box", "text/html", "/"},
		{"static file is served as-is", "/assets/app.js", "*/*", "/assets/app.js"},
		{"runtime calls are never rewritten", "/wails/runtime", "text/html", "/wails/runtime"},
		{"root is served as-is", "/", "text/html", "/"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotPath = ""
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("Accept", tc.accept)
			handler.ServeHTTP(httptest.NewRecorder(), req)
			if gotPath != tc.wantPath {
				t.Fatalf("path: got %q, want %q", gotPath, tc.wantPath)
			}
		})
	}
}

func TestNotifierRejectsEmpty(t *testing.T) {
	notifier := NewNotifier()
	if err := notifier.Notify("  ", " "); err == nil {
		t.Fatal("expected an error for an empty notification")
	}
}

type fakeNotifications struct {
	startup    error
	sent       int
	denied     bool
	grantOnAsk bool
	requested  int
}

func (f *fakeNotifications) CheckNotificationAuthorization() (bool, error) { return !f.denied, nil }

func (f *fakeNotifications) RequestNotificationAuthorization() (bool, error) {
	f.requested++
	if f.grantOnAsk {
		f.denied = false
	}
	return !f.denied, nil
}

func (f *fakeNotifications) ServiceStartup(context.Context, application.ServiceOptions) error {
	return f.startup
}

func (f *fakeNotifications) ServiceShutdown() error { return nil }

func (f *fakeNotifications) SendNotification(notifications.NotificationOptions) error {
	f.sent++
	return nil
}

func TestNotifierStartupNeverFailsTheApp(t *testing.T) {
	backend := &fakeNotifications{startup: errors.New("no backend")}
	notifier := &Notifier{service: backend}

	if err := notifier.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("startup must not abort the application: %v", err)
	}
	err := notifier.Notify("Blocked", "example.test")
	if err == nil || !strings.Contains(err.Error(), "no backend") {
		t.Fatalf("expected the startup failure, got %v", err)
	}
	if backend.sent != 0 {
		t.Fatalf("expected nothing to be sent, got %d", backend.sent)
	}
}

func TestNotifierSendsOnceStarted(t *testing.T) {
	backend := &fakeNotifications{}
	notifier := &Notifier{service: backend}

	if err := notifier.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("startup: %v", err)
	}
	if err := notifier.Notify("Blocked", "example.test"); err != nil {
		t.Fatalf("notify: %v", err)
	}
	if backend.sent != 1 {
		t.Fatalf("expected one notification, got %d", backend.sent)
	}
}

func TestNotifierRefusesWhenNotAuthorized(t *testing.T) {
	backend := &fakeNotifications{denied: true}
	notifier := &Notifier{service: backend}
	_ = notifier.ServiceStartup(context.Background(), application.ServiceOptions{})

	err := notifier.Notify("Blocked", "example.test")
	if err == nil || !strings.Contains(err.Error(), "not authorized") {
		t.Fatalf("expected an authorization error, got %v", err)
	}
	if backend.sent != 0 {
		t.Fatalf("expected nothing to be sent, got %d", backend.sent)
	}
	if status := notifier.Status(); !status.Available || status.Authorized {
		t.Fatalf("unexpected status %+v", status)
	}
}

func TestNotifierRequestsAuthorization(t *testing.T) {
	backend := &fakeNotifications{denied: true, grantOnAsk: true}
	notifier := &Notifier{service: backend}
	_ = notifier.ServiceStartup(context.Background(), application.ServiceOptions{})

	status, err := notifier.RequestAuthorization()
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if !status.Authorized || backend.requested != 1 {
		t.Fatalf("authorization not requested: %+v, requested %d", status, backend.requested)
	}
	if err := notifier.Notify("Blocked", "example.test"); err != nil {
		t.Fatalf("notify: %v", err)
	}
}

func TestNotifierStatusReportsStartupFailure(t *testing.T) {
	notifier := &Notifier{service: &fakeNotifications{startup: errors.New("notifications require a valid bundle identifier")}}
	_ = notifier.ServiceStartup(context.Background(), application.ServiceOptions{})

	status := notifier.Status()
	if status.Available || !strings.Contains(status.Reason, "bundle identifier") {
		t.Fatalf("unexpected status %+v", status)
	}
	if _, err := notifier.RequestAuthorization(); err == nil {
		t.Fatal("expected authorization to fail without a backend")
	}
}

func TestSandboxPolicyActionValidation(t *testing.T) {
	d, _, fake := newTestDesktop(t)

	_, err := d.SandboxPolicyAction("box", "bogus", []string{"a.test"})
	if err == nil || err.Error() != "action must be allow, deny, http-allow or http-deny" {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, action := range []string{"http-allow", "http-deny"} {
		if _, err := d.SandboxPolicyAction("box", action, []string{"https://a.test/path"}); err != nil {
			t.Fatalf("SandboxPolicyAction(%s): %v", action, err)
		}
	}
	if got := len(fake.appliedActions()); got != 2 {
		t.Fatalf("expected 2 policy actions, got %d", got)
	}
}

func TestListSecretsNormalizesHostOnlyButKeepsGlobalDistinct(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-sbx")
	content := `#!/bin/sh
if [ "$1" = "secret" ] && [ "$2" = "ls" ]; then
  printf '{"secrets":[{"scope":"host-only","type":"registry","name":"ghcr.io","secret":"***"},{"scope":"global","type":"service","name":"github","secret":"***"}],"custom_secrets":[]}'
fi
exit 0
`
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake sbx: %v", err)
	}
	t.Setenv("SBX_BINARY", script)

	d, _, _ := newTestDesktop(t)

	hostOnly, err := d.ListSecrets("host-only")
	if err != nil {
		t.Fatalf("ListSecrets host-only: %v", err)
	}
	if len(hostOnly.Stored) != 1 || hostOnly.Stored[0].Name != "ghcr.io" {
		t.Fatalf("host-only stored = %+v", hostOnly.Stored)
	}
	global, err := d.ListSecrets("global")
	if err != nil {
		t.Fatalf("ListSecrets global: %v", err)
	}
	if len(global.Stored) != 1 || global.Stored[0].Name != "github" {
		t.Fatalf("global stored = %+v", global.Stored)
	}
}

func TestHealthUsesClientSocket(t *testing.T) {
	d, core, _ := newTestDesktop(t, "box")
	t.Setenv("SBX_BINARY", "/nonexistent-sbx-binary")
	health := d.Health()
	if health.Socket != core.Sbx.SocketPath() {
		t.Fatalf("Health socket = %q, want client socket %q", health.Socket, core.Sbx.SocketPath())
	}
}
