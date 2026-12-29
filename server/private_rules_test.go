package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePrivateRulesCSV(t *testing.T) {
	csvData := `#TargetGroup,RuleType,Pattern,Option,Comment
# 注释行应忽略
bemly,DOMAIN-SUFFIX,openai.com,,AI
BEMLY,DOMAIN-SUFFIX,openai.com,,重复项应去重
jp,IP-CIDR,91.108.4.0/22,no-resolve,Telegram
DIRECT,DOMAIN-KEYWORD,jetbrains
UNKNOWN,DOMAIN-SUFFIX,skip.example,,未知目标应跳过
incomplete,onlytwo
`
	byFile, valid, skipped, err := parsePrivateRulesCSV([]byte(csvData), nil)
	if err != nil {
		t.Fatalf("parsePrivateRulesCSV failed: %v", err)
	}
	if valid != 3 {
		t.Fatalf("expected valid=3, got %d", valid)
	}
	if skipped != 2 {
		t.Fatalf("expected skipped=2, got %d", skipped)
	}
	if len(byFile["86BemlyRules.yaml"]) != 1 {
		t.Fatalf("expected 1 deduplicated bemly rule, got %d", len(byFile["86BemlyRules.yaml"]))
	}
	if got := byFile["86JPRules.yaml"][0].formatPayloadLine(); got != "  - IP-CIDR,91.108.4.0/22,no-resolve" {
		t.Fatalf("unexpected JP rule line: %q", got)
	}
	if got := byFile["86DirectRules.yaml"][0].formatPayloadLine(); got != "  - DOMAIN-KEYWORD,jetbrains" {
		t.Fatalf("unexpected DIRECT rule line: %q", got)
	}
}

func TestSyncPrivateRulesPreservesAutoAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	ruleDir := filepath.Join(dir, "RuleSet")
	if err := os.MkdirAll(ruleDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Pre-populate 86BemlyRules.yaml with an AUTO section
	autoTail := "\n  # === [AUTO: OpenAI] ===\n  - DOMAIN-SUFFIX,auto-openai.com\n  # =====================\n\n"
	existingBemly := "payload:\n  # [MANUAL_START] Private\n  - DOMAIN-SUFFIX,old-manual.com\n  # [MANUAL_END] Private\n" + autoTail
	bemlyPath := filepath.Join(ruleDir, "86BemlyRules.yaml")
	if err := os.WriteFile(bemlyPath, []byte(existingBemly), 0644); err != nil {
		t.Fatal(err)
	}

	// Graceful no-op when CSV missing
	written, total, err := syncPrivateRulesInDir(dir, nil)
	if err != nil || written != 0 || total != 0 {
		t.Fatalf("expected no-op when CSV missing, got written=%d total=%d err=%v", written, total, err)
	}

	csvV1 := `#TargetGroup,RuleType,Pattern,Option,Comment
bemly,DOMAIN-SUFFIX,new-manual.com,,AI
JP,DOMAIN-KEYWORD,nhentai,,JP Media
`
	if err := os.WriteFile(filepath.Join(dir, "86_private_rules.csv"), []byte(csvV1), 0644); err != nil {
		t.Fatal(err)
	}

	written, total, err = syncPrivateRulesInDir(dir, nil)
	if err != nil {
		t.Fatalf("sync v1 failed: %v", err)
	}
	if total != 2 || written != 7 {
		t.Fatalf("expected total=2 written=7 (all managed files created/updated), got total=%d written=%d", total, written)
	}

	gotBemly, _ := os.ReadFile(bemlyPath)
	sBemly := string(gotBemly)
	if !strings.Contains(sBemly, "  - DOMAIN-SUFFIX,new-manual.com\n") {
		t.Fatalf("missing new manual rule in 86BemlyRules.yaml:\n%s", sBemly)
	}
	if strings.Contains(sBemly, "old-manual.com") {
		t.Fatalf("old manual rule should be replaced:\n%s", sBemly)
	}
	if !strings.HasSuffix(sBemly, autoTail) {
		t.Fatalf("AUTO tail was not preserved byte-for-byte:\n got=%q\nwant suffix=%q", sBemly, autoTail)
	}

	// Idempotent second run
	written, total, err = syncPrivateRulesInDir(dir, nil)
	if err != nil || written != 0 || total != 2 {
		t.Fatalf("expected idempotent written=0 total=2, got written=%d total=%d err=%v", written, total, err)
	}

	// Move rule from bemly -> JP; ensure bemly removes it while keeping AUTO tail intact
	csvV2 := `#TargetGroup,RuleType,Pattern,Option,Comment
JP,DOMAIN-SUFFIX,new-manual.com,,Moved
JP,DOMAIN-KEYWORD,nhentai,,JP Media
`
	if err := os.WriteFile(filepath.Join(dir, "86_private_rules.csv"), []byte(csvV2), 0644); err != nil {
		t.Fatal(err)
	}
	written, total, err = syncPrivateRulesInDir(dir, nil)
	if err != nil || written != 2 || total != 2 {
		t.Fatalf("expected move update written=2 total=2, got written=%d total=%d err=%v", written, total, err)
	}
	gotBemly2, _ := os.ReadFile(bemlyPath)
	if strings.Contains(string(gotBemly2), "new-manual.com") || !strings.HasSuffix(string(gotBemly2), autoTail) {
		t.Fatalf("bemly rule move failed:\n%s", string(gotBemly2))
	}
	gotJP2, _ := os.ReadFile(filepath.Join(ruleDir, "86JPRules.yaml"))
	if !strings.Contains(string(gotJP2), "  - DOMAIN-SUFFIX,new-manual.com\n") {
		t.Fatalf("JP rule move failed:\n%s", string(gotJP2))
	}
}
