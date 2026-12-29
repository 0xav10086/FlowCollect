package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestSyncDeviceTemplatesInDir(t *testing.T) {
	dir := t.TempDir()
	devicesDir := filepath.Join(dir, "devices")
	if err := os.MkdirAll(devicesDir, 0755); err != nil {
		t.Fatal(err)
	}

	master := `mixed-port: 7890
external-controller: 127.0.0.1:9090
allow-lan: false
dns:
  enable: true
  listen: 127.0.0.1:1053
tun:
  enable: true
  stack: mixed
proxy-providers:
  isp-GEJP:
    type: http
    url: https://example.com/hy2.yaml
rules:
  - MATCH,DIRECT
x-flow-collect:
  remote-server: https://example.com
  remote-token: dummy-token
  device-id: my-pc
`
	if err := os.WriteFile(filepath.Join(dir, "PowerByTest"), []byte(master), 0644); err != nil {
		t.Fatal(err)
	}

	manifest := `master: PowerByTest
profiles:
  desktop: {}
  android:
    redir-port: 9797
    tproxy-port: 9898
    external-controller: 127.0.0.1:9091
    allow-lan: true
    dns:
      listen: 0.0.0.0:1053
    tun:
      enable: false
devices:
  - output: devices/windows_11.yaml
    profile: desktop
    device-id: windows_11
  - output: devices/oneplus_ace_5_pro.yaml
    profile: android
    device-id: oneplus_ace_5_pro
    overrides:
      allow-lan: false
`
	if err := os.WriteFile(filepath.Join(devicesDir, "devices.yaml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}

	written, total, err := syncDeviceTemplatesInDir(dir, nil)
	if err != nil {
		t.Fatalf("first sync failed: %v", err)
	}
	if total != 2 || written != 2 {
		t.Fatalf("first sync expected written=2 total=2, got written=%d total=%d", written, total)
	}

	// Verify desktop output
	winBytes, err := os.ReadFile(filepath.Join(devicesDir, "windows_11.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var winMap map[string]any
	if err := yaml.Unmarshal(winBytes, &winMap); err != nil {
		t.Fatal(err)
	}
	if winMap["external-controller"] != "127.0.0.1:9090" {
		t.Fatalf("unexpected desktop external-controller: %v", winMap["external-controller"])
	}
	winFC := winMap["x-flow-collect"].(map[string]any)
	if winFC["device-id"] != "windows_11" || winFC["remote-token"] != "dummy-token" {
		t.Fatalf("unexpected desktop x-flow-collect: %v", winFC)
	}
	if _, ok := winMap["proxy-providers"].(map[string]any)["isp-GEJP"]; !ok {
		t.Fatalf("missing isp-GEJP in desktop output")
	}

	// Verify android output + overrides
	opBytes, err := os.ReadFile(filepath.Join(devicesDir, "oneplus_ace_5_pro.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var opMap map[string]any
	if err := yaml.Unmarshal(opBytes, &opMap); err != nil {
		t.Fatal(err)
	}
	if opMap["external-controller"] != "127.0.0.1:9091" || opMap["redir-port"] != 9797 {
		t.Fatalf("unexpected android fields: %v %v", opMap["external-controller"], opMap["redir-port"])
	}
	if opMap["allow-lan"] != false {
		t.Fatalf("expected override allow-lan=false, got %v", opMap["allow-lan"])
	}
	opDNS := opMap["dns"].(map[string]any)
	if opDNS["enable"] != true || opDNS["listen"] != "0.0.0.0:1053" {
		t.Fatalf("expected merged dns, got %v", opDNS)
	}
	opTun := opMap["tun"].(map[string]any)
	if opTun["enable"] != false || opTun["stack"] != "mixed" {
		t.Fatalf("expected merged tun, got %v", opTun)
	}
	opFC := opMap["x-flow-collect"].(map[string]any)
	if opFC["device-id"] != "oneplus_ace_5_pro" {
		t.Fatalf("unexpected android device-id: %v", opFC["device-id"])
	}

	// Idempotency: second sync should write 0 files
	written, total, err = syncDeviceTemplatesInDir(dir, nil)
	if err != nil {
		t.Fatalf("second sync failed: %v", err)
	}
	if written != 0 || total != 2 {
		t.Fatalf("expected idempotent written=0 total=2, got written=%d total=%d", written, total)
	}

	// Modifying master should re-sync both files
	master2 := strings.Replace(master, "mixed-port: 7890", "mixed-port: 7891", 1)
	if err := os.WriteFile(filepath.Join(dir, "PowerByTest"), []byte(master2), 0644); err != nil {
		t.Fatal(err)
	}
	written, total, err = syncDeviceTemplatesInDir(dir, nil)
	if err != nil || written != 2 || total != 2 {
		t.Fatalf("expected re-sync written=2 total=2, got written=%d total=%d err=%v", written, total, err)
	}
}

func TestSyncDeviceTemplatesSecurityGuards(t *testing.T) {
	dir := t.TempDir()
	devicesDir := filepath.Join(dir, "devices")
	_ = os.MkdirAll(devicesDir, 0755)
	_ = os.WriteFile(filepath.Join(dir, "master.yaml"), []byte("mixed-port: 7890\n"), 0644)

	// Path traversal must fail
	_ = os.WriteFile(filepath.Join(devicesDir, "devices.yaml"), []byte("master: master.yaml\ndevices:\n  - output: ../escape.yaml\n    device-id: x\n"), 0644)
	if _, _, err := syncDeviceTemplatesInDir(dir, nil); err == nil {
		t.Fatalf("expected error for path traversal output")
	}

	// Overwriting master must fail
	_ = os.WriteFile(filepath.Join(devicesDir, "devices.yaml"), []byte("master: master.yaml\ndevices:\n  - output: master.yaml\n    device-id: x\n"), 0644)
	if _, _, err := syncDeviceTemplatesInDir(dir, nil); err == nil {
		t.Fatalf("expected error when output equals master")
	}
}

func TestListDeviceTemplatesInDir(t *testing.T) {
	// Missing manifest returns empty non-nil slice
	emptyDir := t.TempDir()
	if got := listDeviceTemplatesInDir(emptyDir); got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil slice, got %#v", got)
	}

	dir := t.TempDir()
	devicesDir := filepath.Join(dir, "devices")
	if err := os.MkdirAll(devicesDir, 0755); err != nil {
		t.Fatal(err)
	}
	manifest := `master: PowerByTest
devices:
  - output: devices/windows_11.yaml
    profile: desktop
    device-id: windows_11
  - output: ../escape.yaml
    profile: desktop
    device-id: bad
  - output: devices/xiaomi_mix_fold_3.yaml
    profile: android
    device-id: xiaomi_mix_fold_3
`
	if err := os.WriteFile(filepath.Join(devicesDir, "devices.yaml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}

	got := listDeviceTemplatesInDir(dir)
	if len(got) != 2 {
		t.Fatalf("expected 2 safe entries, got %+v", got)
	}
	if got[0].Output != "devices/windows_11.yaml" || got[0].Profile != "desktop" || got[0].DeviceID != "windows_11" {
		t.Fatalf("unexpected entry[0]: %+v", got[0])
	}
	if got[1].Output != "devices/xiaomi_mix_fold_3.yaml" || got[1].Profile != "android" || got[1].DeviceID != "xiaomi_mix_fold_3" {
		t.Fatalf("unexpected entry[1]: %+v", got[1])
	}
}
