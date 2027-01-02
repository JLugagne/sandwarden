//go:build linux

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ensureDesktopIntegration installs the minimal XDG desktop entry and icon for
// this user when they are missing or stale. Wayland compositors do not use
// GTK's legacy window icon API: they resolve the taskbar/dock icon from the
// <ApplicationID>.desktop file, so single-binary and AppImage installs need
// these files to show the sandwarden logo instead of the generic fallback.
func ensureDesktopIntegration(icon []byte) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dataHome := strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
	if dataHome == "" {
		dataHome = filepath.Join(home, ".local", "share")
	}
	execPath := strings.TrimSpace(os.Getenv("APPIMAGE"))
	if execPath == "" {
		if resolved, err := os.Executable(); err == nil {
			execPath = resolved
		} else {
			execPath = os.Args[0]
		}
	}
	return writeDesktopIntegration(dataHome, execPath, icon)
}

func writeDesktopIntegration(dataHome, execPath string, icon []byte) error {
	if strings.TrimSpace(dataHome) == "" {
		return fmt.Errorf("empty XDG data directory")
	}
	iconPath := filepath.Join(dataHome, "icons", "hicolor", "512x512", "apps", "sandwarden.png")
	if err := writeIfChanged(iconPath, icon, 0o644); err != nil {
		return fmt.Errorf("write icon: %w", err)
	}
	desktopPath := filepath.Join(dataHome, "applications", appID+".desktop")
	desktop := buildDesktopEntry(execPath)
	if err := writeIfChanged(desktopPath, []byte(desktop), 0o644); err != nil {
		return fmt.Errorf("write desktop entry: %w", err)
	}
	return nil
}

func buildDesktopEntry(execPath string) string {
	exec := strings.TrimSpace(execPath)
	if exec == "" {
		exec = "sandwarden"
	}
	if strings.ContainsAny(exec, " \t\"'\\$`") {
		replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", `\`+"`", `$`, `\$`)
		exec = `"` + replacer.Replace(exec) + `"`
	}
	return strings.Join([]string{
		"[Desktop Entry]",
		"Type=Application",
		"Name=sandwarden",
		"GenericName=Docker Sandbox Manager",
		"Comment=Manage Docker Sandboxes",
		"Exec=" + exec,
		"Icon=sandwarden",
		"Terminal=false",
		"Categories=Development;System;",
		"Keywords=docker;sandbox;sbx;containers;",
		"StartupWMClass=" + appID,
		"StartupNotify=true",
		"",
	}, "\n")
}

func writeIfChanged(path string, content []byte, mode os.FileMode) error {
	if existing, err := os.ReadFile(path); err == nil && string(existing) == string(content) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, content, mode)
}
