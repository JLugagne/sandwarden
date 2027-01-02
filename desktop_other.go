//go:build !linux

package main

func ensureDesktopIntegration([]byte) error { return nil }
