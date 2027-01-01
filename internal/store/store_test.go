package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestKitCatalogAndFingerprint(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	before, err := st.CatalogFingerprint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	kits := []KitItem{
		{Store: "kits", Kind: "mixin", Name: "go-lint", DisplayName: "Go lint", RelPath: "go-lint", Spec: `{"name":"go-lint"}`},
	}
	if err := st.ReplaceKitItems(ctx, "kits", kits); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetKitItem(ctx, "kits", "go-lint")
	if err != nil || got.DisplayName != "Go lint" {
		t.Fatalf("GetKitItem = %+v, %v", got, err)
	}
	after, err := st.CatalogFingerprint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("fingerprint must change when the catalog changes")
	}
	if _, err := st.GetKitItem(ctx, "kits", "nope"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestLedgerAndStoreState(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	if err := st.RecordAppliedRule(ctx, "web-dev", "my-vm", "rule-1", "api.github.com", "allow"); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordAppliedRule(ctx, "web-dev", "my-vm", "rule-2", "api.github.com", "deny"); err != nil {
		t.Fatal(err)
	}
	rules, err := st.ListAppliedRules(ctx, "web-dev", "my-vm")
	if err != nil || len(rules) != 2 {
		t.Fatalf("ListAppliedRules = %+v, %v", rules, err)
	}
	if err := st.DeleteAppliedRule(ctx, rules[0].ID); err != nil {
		t.Fatal(err)
	}
	rules, _ = st.ListAppliedRules(ctx, "web-dev", "my-vm")
	if len(rules) != 1 {
		t.Fatalf("delete failed: %+v", rules)
	}
	if err := st.ClearAppliedForTarget(ctx, "web-dev", "my-vm"); err != nil {
		t.Fatal(err)
	}
	rules, _ = st.ListAppliedRules(ctx, "web-dev", "my-vm")
	if len(rules) != 0 {
		t.Fatalf("clear failed: %+v", rules)
	}
	if err := st.SetStoreSync(ctx, "kit", "kits", "2026-01-01T00:00:00Z", "boom"); err != nil {
		t.Fatal(err)
	}
	states, err := st.StoreStates(ctx, "kit")
	if err != nil || states["kits"].SyncedAt == "" || states["kits"].Error != "boom" {
		t.Fatalf("StoreStates = %+v, %v", states, err)
	}
}

func TestOpenDropsLegacySchemaDespiteForeignKeys(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open raw: %v", err)
	}
	legacy := []string{
		`CREATE TABLE profiles (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE)`,
		`CREATE TABLE profile_rules (id INTEGER PRIMARY KEY AUTOINCREMENT, profile_id INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE)`,
		`CREATE TABLE cache_mounts (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL)`,
		`CREATE TABLE profile_caches (profile_id INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE, cache_id INTEGER NOT NULL REFERENCES cache_mounts(id) ON DELETE CASCADE)`,
		`CREATE TABLE skill_items (id INTEGER PRIMARY KEY AUTOINCREMENT, store_id INTEGER NOT NULL)`,
		`INSERT INTO profiles (name) VALUES ('legacy')`,
		`INSERT INTO cache_mounts (name) VALUES ('go-mod')`,
		`INSERT INTO profile_caches (profile_id, cache_id) VALUES (1, 1)`,
	}
	for _, stmt := range legacy {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed legacy schema (%s): %v", stmt, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close raw: %v", err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open on a legacy database must succeed: %v", err)
	}
	defer func() { _ = st.Close() }()

	if err := st.ReplaceKitItems(ctx, "kits", []KitItem{{Store: "kits", Kind: "mixin", Name: "go-lint", RelPath: "go-lint"}}); err != nil {
		t.Fatalf("new schema unusable after legacy drop: %v", err)
	}
	items, err := st.ListKitItems(ctx, "kits")
	if err != nil || len(items) != 1 {
		t.Fatalf("ListKitItems = %+v, %v", items, err)
	}
}

// TestOpenResetsLegacyAppliedRules pins the pre-fleet ledger migration: an
// applied_rules table using profile_id/sandbox_name cannot be queried by the
// current code, so Open must replace it with the new shape.
func TestOpenResetsLegacyAppliedRules(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy-ledger.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open raw: %v", err)
	}
	legacy := []string{
		`CREATE TABLE profiles (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE)`,
		`CREATE TABLE applied_rules (id INTEGER PRIMARY KEY AUTOINCREMENT, profile_id INTEGER NOT NULL, sandbox_name TEXT NOT NULL DEFAULT '', rule_id TEXT NOT NULL, pattern TEXT NOT NULL, decision TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`INSERT INTO profiles (name) VALUES ('web-dev')`,
		`INSERT INTO applied_rules (profile_id, sandbox_name, rule_id, pattern, decision, created_at) VALUES (1, 'box', 'r1', 'api.example.com', 'allow', '2026-01-01T00:00:00Z')`,
	}
	for _, stmt := range legacy {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed legacy schema (%s): %v", stmt, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close raw: %v", err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open on a legacy ledger must succeed: %v", err)
	}
	defer func() { _ = st.Close() }()

	if err := st.RecordAppliedRule(ctx, "web-dev", "box", "r2", "api.example.com", "allow"); err != nil {
		t.Fatalf("record on the reset ledger: %v", err)
	}
	rules, err := st.ListAppliedRules(ctx, "web-dev", "box")
	if err != nil || len(rules) != 1 {
		t.Fatalf("ListAppliedRules = %+v, %v", rules, err)
	}
	if err := st.ClearAppliedForSandbox(ctx, "box"); err != nil {
		t.Fatalf("ClearAppliedForSandbox: %v", err)
	}
	if rules, _ = st.ListAppliedRules(ctx, "web-dev", "box"); len(rules) != 0 {
		t.Fatalf("legacy rows survived the reset: %+v", rules)
	}
}

// TestOpenKeepsCurrentLedger guards the other side of the migration: unlike
// the rediscoverable catalogs, a ledger in the current shape must survive a
// reopen, because the applied rules cannot be rebuilt from files.
func TestOpenKeepsCurrentLedger(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ledger.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := st.RecordAppliedRule(ctx, "web-dev", "box", "r1", "api.example.com", "allow"); err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	again, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = again.Close() }()
	rules, err := again.ListAppliedRules(ctx, "web-dev", "box")
	if err != nil || len(rules) != 1 {
		t.Fatalf("the ledger must survive a reopen, got %+v, %v", rules, err)
	}
}

func TestOpenKeepsCurrentKitItems(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "kits.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	want := []KitItem{{Store: "contrib", Kind: "mixin", Name: "go-lint", DisplayName: "Go lint", RequiresAgent: "claude", RelPath: "go-lint"}}
	if err := st.ReplaceKitItems(ctx, "contrib", want); err != nil {
		t.Fatalf("ReplaceKitItems: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	again, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = again.Close() }()
	items, err := again.ListKitItems(ctx, "contrib")
	if err != nil || len(items) != 1 || items[0].Name != "go-lint" || items[0].RequiresAgent != "claude" {
		t.Fatalf("current kit_items must survive a reopen, got %+v, %v", items, err)
	}
}

func TestOpenDropsLegacyKitItemsWithStoreID(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy-kits.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open raw: %v", err)
	}
	legacy := []string{
		`CREATE TABLE kit_items (id INTEGER PRIMARY KEY AUTOINCREMENT, store_id INTEGER NOT NULL, name TEXT NOT NULL)`,
		`INSERT INTO kit_items (store_id, name) VALUES (1, 'old-kit')`,
	}
	for _, stmt := range legacy {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed legacy kit_items (%s): %v", stmt, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close raw: %v", err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open on legacy kit_items must succeed: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.ReplaceKitItems(ctx, "kits", []KitItem{{Store: "kits", Kind: "mixin", Name: "new-kit", RelPath: "new-kit"}}); err != nil {
		t.Fatalf("new kit_items schema unusable: %v", err)
	}
	items, err := st.ListKitItems(ctx, "kits")
	if err != nil || len(items) != 1 || items[0].Name != "new-kit" {
		t.Fatalf("ListKitItems = %+v, %v", items, err)
	}
}

func TestOpenEscapesSpecialCharsInPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a#b?c%20d")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	dbPath := filepath.Join(dir, "index#1?v=2%3.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open with special chars in path: %v", err)
	}
	defer func() { _ = st.Close() }()
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("expected db file at %s, got %v", dbPath, err)
	}
	var fk int
	if err := st.db.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatalf("PRAGMA foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Fatalf("PRAGMA foreign_keys = %d, want 1 (query params must not be dropped)", fk)
	}
	var journal string
	if err := st.db.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if journal != "wal" {
		t.Fatalf("PRAGMA journal_mode = %q, want wal (query params must not be dropped)", journal)
	}
}
