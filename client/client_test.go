//go:build client

package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveMihomoAPI(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "http://127.0.0.1:9097"},
		{"0.0.0.0:9091", "http://127.0.0.1:9091"},
		{"127.0.0.1:9090", "http://127.0.0.1:9090"},
		{"http://127.0.0.1:9090", "http://127.0.0.1:9090"},
		{"https://proxy.example.com:9443", "https://proxy.example.com:9443"},
	}

	for _, tc := range cases {
		if got := resolveMihomoAPI(tc.in); got != tc.want {
			t.Errorf("resolveMihomoAPI(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestGetWSURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"https://dash.example.com", "wss://dash.example.com/ws"},
		{"https://dash.example.com/report", "wss://dash.example.com/ws"},
		{"http://127.0.0.1:8686/", "ws://127.0.0.1:8686/ws"},
		{"wss://dash.example.com/ws", "wss://dash.example.com/ws"},
	}

	for _, tc := range cases {
		if got := getWSURL(tc.in); got != tc.want {
			t.Errorf("getWSURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestWriteBackDeviceID(t *testing.T) {
	t.Run("x-flow-collect 无 device-id 行时插入并对齐缩进", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "config.yaml")
		orig := strings.Join([]string{
			"mixed-port: 7890",
			"x-flow-collect:",
			"  remote-server: \"https://example.com\"",
			"  remote-token: \"token\"",
			"",
			"external-ui: ./dashboard",
			"",
		}, "\n")
		if err := os.WriteFile(p, []byte(orig), 0600); err != nil {
			t.Fatal(err)
		}

		writeBackDeviceID(p, "my-laptop")

		gotBytes, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		got := string(gotBytes)
		if !strings.Contains(got, "  device-id: \"my-laptop\"\n") {
			t.Fatalf("未在 x-flow-collect 块内插入 device-id:\n%s", got)
		}
		if info, err := os.Stat(p); err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("文件权限未被保留: err=%v, perm=%v", err, info.Mode().Perm())
		}
	})

	t.Run("x-flow-collect 已有 device-id 行时原地替换", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "config.yaml")
		orig := strings.Join([]string{
			"x-flow-collect:",
			"  remote-server: \"https://example.com\"",
			"  device-id: \"\"",
			"",
		}, "\n")
		if err := os.WriteFile(p, []byte(orig), 0644); err != nil {
			t.Fatal(err)
		}

		writeBackDeviceID(p, "phone-01")

		gotBytes, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		got := string(gotBytes)
		if !strings.Contains(got, "  device-id: \"phone-01\"") {
			t.Fatalf("未替换 device-id:\n%s", got)
		}
		if strings.Count(got, "device-id:") != 1 {
			t.Fatalf("出现重复 device-id 行:\n%s", got)
		}
	})

	t.Run("不误改其他顶层块的 device-id", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "config.yaml")
		orig := strings.Join([]string{
			"other-section:",
			"  device-id: \"keep-me\"",
			"x-flow-collect:",
			"  remote-server: \"https://example.com\"",
			"",
		}, "\n")
		if err := os.WriteFile(p, []byte(orig), 0644); err != nil {
			t.Fatal(err)
		}

		writeBackDeviceID(p, "new-device")

		gotBytes, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		got := string(gotBytes)
		if !strings.Contains(got, "  device-id: \"keep-me\"") {
			t.Fatalf("误改了 other-section 的 device-id:\n%s", got)
		}
		if !strings.Contains(got, "  device-id: \"new-device\"") {
			t.Fatalf("未在 x-flow-collect 中写入 new-device:\n%s", got)
		}
	})

	t.Run("无 x-flow-collect 块时保持不变", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "config.yaml")
		orig := "mixed-port: 7890\nother-section:\n  device-id: \"keep-me\"\n"
		if err := os.WriteFile(p, []byte(orig), 0644); err != nil {
			t.Fatal(err)
		}

		writeBackDeviceID(p, "new-device")

		gotBytes, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if string(gotBytes) != orig {
			t.Fatalf("无 x-flow-collect 时不应修改文件:\ngot=%q\nwant=%q", string(gotBytes), orig)
		}
	})
}

func TestResolveAndResetMihomoClient(t *testing.T) {
	resetMihomoClient()
	t.Cleanup(resetMihomoClient)

	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/version" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv1.Close()

	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/version" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv2.Close()

	_, addr1 := resolveMihomoClient(srv1.URL)
	if addr1 != srv1.URL {
		t.Fatalf("首次探测 addr = %q, want %q", addr1, srv1.URL)
	}

	// 命中缓存时仍返回 srv1.URL
	_, cached := resolveMihomoClient(srv2.URL)
	if cached != srv1.URL {
		t.Fatalf("缓存命中时应返回 %q, got %q", srv1.URL, cached)
	}

	// 重置缓存后应切换到 srv2.URL
	resetMihomoClient()
	_, addr2 := resolveMihomoClient(srv2.URL)
	if addr2 != srv2.URL {
		t.Fatalf("重置缓存后 addr = %q, want %q", addr2, srv2.URL)
	}
}
