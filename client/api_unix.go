//go:build client && !windows

package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// newIPCTransport returns an http.Transport that connects via Unix socket.
func newIPCTransport(socketPath string) *http.Transport {
	return &http.Transport{
		DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
			return net.DialTimeout("unix", socketPath, 5*time.Second)
		},
	}
}

// unixIPCCandidates returns candidate Unix socket paths for Mihomo in priority order.
// Aligned with clash-verge-rev/src-tauri/src/utils/dirs.rs:
// 1. Explicit env override FLOW_COLLECT_IPC_PATH
// 2. /tmp/verge/verge-mihomo.sock (default safe dir on Linux/macOS)
// 3. <home>/.config/verge/verge-mihomo.sock (ensure_mihomo_safe_dir fallback)
// 4. <home>/.local/share/io.github.clash-verge-rev.clash-verge-rev/verge/verge-mihomo.sock (Linux data_dir)
// 5. <home>/Library/Application Support/io.github.clash-verge-rev.clash-verge-rev/verge/verge-mihomo.sock (macOS data_dir)
// 6. <home>/.config/io.github.clash-verge-rev.clash-verge-rev/verge/verge-mihomo.sock (legacy path)
func unixIPCCandidates(home string) []string {
	var candidates []string
	if override := os.Getenv("FLOW_COLLECT_IPC_PATH"); override != "" {
		candidates = append(candidates, override)
	}
	candidates = append(candidates, "/tmp/verge/verge-mihomo.sock")
	if home != "" {
		const appID = "io.github.clash-verge-rev.clash-verge-rev"
		candidates = append(candidates,
			filepath.Join(home, ".config", "verge", "verge-mihomo.sock"),
			filepath.Join(home, ".local", "share", appID, "verge", "verge-mihomo.sock"),
			filepath.Join(home, "Library", "Application Support", appID, "verge", "verge-mihomo.sock"),
			filepath.Join(home, ".config", appID, "verge", "verge-mihomo.sock"),
		)
	}
	return candidates
}

// findFirstExistingPath returns the first path in candidates that exists on disk.
func findFirstExistingPath(candidates []string) string {
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// knownIPCPath returns the first existing well-known Unix socket path for Mihomo.
func knownIPCPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return findFirstExistingPath(unixIPCCandidates(home))
}
