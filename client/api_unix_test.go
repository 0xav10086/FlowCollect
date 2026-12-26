//go:build client && !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnixIPCCandidatesOrder(t *testing.T) {
	t.Setenv("FLOW_COLLECT_IPC_PATH", "")
	home := "/home/tester"
	candidates := unixIPCCandidates(home)
	if len(candidates) < 5 {
		t.Fatalf("expected at least 5 candidates, got %d: %v", len(candidates), candidates)
	}
	if candidates[0] != "/tmp/verge/verge-mihomo.sock" {
		t.Fatalf("first candidate = %q, want /tmp/verge/verge-mihomo.sock", candidates[0])
	}
	if candidates[1] != filepath.Join(home, ".config", "verge", "verge-mihomo.sock") {
		t.Fatalf("second candidate = %q, want ~/.config/verge/verge-mihomo.sock", candidates[1])
	}

	override := "/custom/path/mihomo.sock"
	t.Setenv("FLOW_COLLECT_IPC_PATH", override)
	withOverride := unixIPCCandidates(home)
	if withOverride[0] != override || withOverride[1] != "/tmp/verge/verge-mihomo.sock" {
		t.Fatalf("env override order unexpected: %v", withOverride[:2])
	}
}

func TestFindFirstExistingPath(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.sock")
	first := filepath.Join(dir, "first.sock")
	second := filepath.Join(dir, "second.sock")

	if err := os.WriteFile(first, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, nil, 0600); err != nil {
		t.Fatal(err)
	}

	if got := findFirstExistingPath([]string{missing, first, second}); got != first {
		t.Fatalf("findFirstExistingPath = %q, want %q", got, first)
	}
	if got := findFirstExistingPath([]string{missing}); got != "" {
		t.Fatalf("expected empty string when none exist, got %q", got)
	}
}
