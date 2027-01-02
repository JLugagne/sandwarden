//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteDesktopIntegrationInstallsMatchingEntryAndIcon(t *testing.T) {
	dir := t.TempDir()
	icon := []byte("png-bytes")

	if err := writeDesktopIntegration(dir, "/opt/My Apps/sandwarden", icon); err != nil {
		t.Fatalf("writeDesktopIntegration: %v", err)
	}

	iconPath := filepath.Join(dir, "icons", "hicolor", "512x512", "apps", "sandwarden.png")
	gotIcon, err := os.ReadFile(iconPath)
	if err != nil {
		t.Fatalf("read icon: %v", err)
	}
	if string(gotIcon) != string(icon) {
		t.Fatalf("icon = %q, want %q", gotIcon, icon)
	}

	desktopPath := filepath.Join(dir, "applications", appID+".desktop")
	raw, err := os.ReadFile(desktopPath)
	if err != nil {
		t.Fatalf("read desktop entry: %v", err)
	}
	desktop := string(raw)
	for _, want := range []string{
		"[Desktop Entry]",
		"Icon=sandwarden",
		"StartupWMClass=" + appID,
		`Exec="/opt/My Apps/sandwarden"`,
	} {
		if !strings.Contains(desktop, want) {
			t.Errorf("desktop entry missing %q:\n%s", want, desktop)
		}
	}
}
