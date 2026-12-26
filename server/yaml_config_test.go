package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testManualBorder = "  # ==========================================" // 42 个 '='
	testAutoFooter   = "  # ====================="                      // 21 个 '='
)

// manualBlock 复刻 86*.yaml 的 MANUAL 块字节布局（含前后 42-'=' 边界线）
func manualBlock() []string {
	return []string{
		"payload:",
		testManualBorder,
		"  # [MANUAL_START] Private",
		"  - DOMAIN,manual.example.com",
		"  # [MANUAL_END] Private",
		testManualBorder,
		"",
	}
}

func autoSection(name string, rules []string, terminated bool) []string {
	lines := []string{"  # === [AUTO: " + name + "] ==="}
	lines = append(lines, rules...)
	if terminated {
		lines = append(lines, testAutoFooter, "")
	}
	return lines
}

func TestIndexAutoSections(t *testing.T) {
	t.Run("提取多段且字节与写入格式一致", func(t *testing.T) {
		var lines []string
		lines = append(lines, manualBlock()...)
		lines = append(lines, autoSection("Global", []string{"  - DOMAIN-SUFFIX,global.com"}, true)...)
		lines = append(lines, autoSection("Steam", []string{"  - DOMAIN-SUFFIX,steampowered.com", "  - DOMAIN,store.steamcontent.com"}, true)...)
		lines = append(lines, autoSection("Notion", []string{"  - DOMAIN-SUFFIX,notion.so"}, true)...)
		content := []byte(strings.Join(lines, "\n"))

		got, ok := extractAutoSection(content, "Steam")
		if !ok {
			t.Fatal("Steam 段未被提取到")
		}
		want := "  # === [AUTO: Steam] ===\n" +
			"  - DOMAIN-SUFFIX,steampowered.com\n" +
			"  - DOMAIN,store.steamcontent.com\n" +
			testAutoFooter + "\n\n"
		if got != want {
			t.Fatalf("提取内容与期望不一致:\n got=%q\nwant=%q", got, want)
		}
		// 与 processRules 的写入格式逐字节等价
		writeFormat := "  # === [AUTO: Steam] ===\n" +
			"  - DOMAIN-SUFFIX,steampowered.com\n" +
			"  - DOMAIN,store.steamcontent.com\n" +
			"  " + autoSectionFooter + "\n\n"
		if got != writeFormat {
			t.Fatalf("提取内容与写入格式不等价:\n got=%q\nwant=%q", got, writeFormat)
		}
		if n := countAutoSectionRules(got); n != 2 {
			t.Fatalf("countAutoSectionRules = %d, want 2", n)
		}

		for name, wantRules := range map[string]int{"Global": 1, "Notion": 1} {
			sec, ok := extractAutoSection(content, name)
			if !ok {
				t.Fatalf("%s 段未被提取到", name)
			}
			if n := countAutoSectionRules(sec); n != wantRules {
				t.Fatalf("%s 段规则数 = %d, want %d", name, n, wantRules)
			}
		}
	})

	t.Run("MANUAL块42等号边界线不会终止段", func(t *testing.T) {
		var lines []string
		lines = append(lines, manualBlock()...)
		lines = append(lines,
			"  # === [AUTO: Steam] ===",
			"  - DOMAIN-SUFFIX,a.com",
			testManualBorder, // 42-'='，是 21-'=' 的超集，子串匹配会误判
			"  - DOMAIN-SUFFIX,b.com",
			testAutoFooter,
			"",
		)
		content := []byte(strings.Join(lines, "\n"))

		got, ok := extractAutoSection(content, "Steam")
		if !ok {
			t.Fatal("Steam 段未被提取到")
		}
		if n := countAutoSectionRules(got); n != 2 {
			t.Fatalf("42-'=' 边界线被误判为段尾, 规则数 = %d, want 2", n)
		}
	})

	t.Run("无MANUAL_END标记时从头扫描", func(t *testing.T) {
		content := []byte(strings.Join([]string{
			"payload:",
			"  # === [AUTO: Steam] ===",
			"  - DOMAIN-SUFFIX,steampowered.com",
			testAutoFooter,
			"",
		}, "\n"))

		if _, ok := extractAutoSection(content, "Steam"); !ok {
			t.Fatal("无 MANUAL_END 标记时应从头扫描并提取到 Steam 段")
		}
	})

	t.Run("MANUAL_END标记出现在行中", func(t *testing.T) {
		content := []byte(strings.Join([]string{
			"payload:",
			"  # [MANUAL_END] Private trailing text", // Contains 谓词应命中
			"",
			"  # === [AUTO: Steam] ===",
			"  - DOMAIN-SUFFIX,steampowered.com",
			testAutoFooter,
			"",
		}, "\n"))

		if _, ok := extractAutoSection(content, "Steam"); !ok {
			t.Fatal("标记行含尾随文本时仍应定位边界并提取到 Steam 段")
		}
	})

	t.Run("缺失段返回miss", func(t *testing.T) {
		var lines []string
		lines = append(lines, manualBlock()...)
		lines = append(lines, autoSection("Global", nil, true)...)
		content := []byte(strings.Join(lines, "\n"))

		if _, ok := extractAutoSection(content, "Steam"); ok {
			t.Fatal("不应提取到不存在的 Steam 段")
		}
	})

	t.Run("纯MANUAL文件返回空", func(t *testing.T) {
		content := []byte(strings.Join(manualBlock(), "\n"))
		got := indexAutoSections(content)
		if len(got) != 0 {
			t.Fatalf("纯 MANUAL 文件应返回空 map, got %d 段", len(got))
		}
	})

	t.Run("空内容返回空", func(t *testing.T) {
		if got := indexAutoSections(nil); len(got) != 0 {
			t.Fatalf("空内容应返回空 map, got %d 段", len(got))
		}
	})

	t.Run("重复段名首次优先", func(t *testing.T) {
		var lines []string
		lines = append(lines, manualBlock()...)
		lines = append(lines, autoSection("Steam", []string{"  - DOMAIN-SUFFIX,first.com"}, true)...)
		lines = append(lines, autoSection("Steam", []string{"  - DOMAIN-SUFFIX,second.com"}, true)...)
		content := []byte(strings.Join(lines, "\n"))

		got, ok := extractAutoSection(content, "Steam")
		if !ok {
			t.Fatal("Steam 段未被提取到")
		}
		if !strings.Contains(got, "first.com") || strings.Contains(got, "second.com") {
			t.Fatalf("重复段名应首次优先, got %q", got)
		}
	})

	t.Run("未闭合段补规范段尾", func(t *testing.T) {
		var lines []string
		lines = append(lines, manualBlock()...)
		lines = append(lines,
			"  # === [AUTO: Steam] ===",
			"  - DOMAIN-SUFFIX,steampowered.com",
			// 无段尾，直接 EOF
		)
		content := []byte(strings.Join(lines, "\n"))

		got, ok := extractAutoSection(content, "Steam")
		if !ok {
			t.Fatal("未闭合段也应被提取（打捞）")
		}
		want := "  # === [AUTO: Steam] ===\n" +
			"  - DOMAIN-SUFFIX,steampowered.com\n" +
			"  " + autoSectionFooter + "\n\n"
		if got != want {
			t.Fatalf("打捞内容与期望不一致:\n got=%q\nwant=%q", got, want)
		}
	})

	t.Run("未闭合段遇到下一个段头时打捞", func(t *testing.T) {
		var lines []string
		lines = append(lines, manualBlock()...)
		lines = append(lines,
			"  # === [AUTO: Steam] ===",
			"  - DOMAIN-SUFFIX,steampowered.com", // 无段尾
			"  # === [AUTO: Notion] ===",
			"  - DOMAIN-SUFFIX,notion.so",
			testAutoFooter,
			"",
		)
		content := []byte(strings.Join(lines, "\n"))

		steam, ok := extractAutoSection(content, "Steam")
		if !ok || !strings.Contains(steam, "steampowered.com") {
			t.Fatalf("Steam 段应被完整打捞, got %q (ok=%v)", steam, ok)
		}
		if strings.Contains(steam, "notion.so") {
			t.Fatalf("Steam 段不应吞并 Notion 段, got %q", steam)
		}
		notion, ok := extractAutoSection(content, "Notion")
		if !ok || !strings.Contains(notion, "notion.so") {
			t.Fatalf("Notion 段应被正常提取, got %q (ok=%v)", notion, ok)
		}
	})
}

func TestRestoreStaleSection(t *testing.T) {
	logger := log.New(&strings.Builder{}, "", 0)

	t.Run("命中回填并计数", func(t *testing.T) {
		dir := t.TempDir()
		target := dir + "/86SwitchRules.yaml"
		stale := map[string]map[string]string{
			target: {"Steam": "  # === [AUTO: Steam] ===\n  - DOMAIN-SUFFIX,a.com\n  " + autoSectionFooter + "\n\n"},
		}
		n, ok := restoreStaleSection(logger, stale, target, "Steam")
		if !ok || n != 1 {
			t.Fatalf("restoreStaleSection = (%d, %v), want (1, true)", n, ok)
		}
	})

	t.Run("未命中返回false", func(t *testing.T) {
		dir := t.TempDir()
		target := dir + "/86SwitchRules.yaml"
		n, ok := restoreStaleSection(logger, nil, target, "Steam")
		if ok || n != 0 {
			t.Fatalf("nil 索引应返回 (0, false), got (%d, %v)", n, ok)
		}
	})
}

func TestTargetMappingConsistency(t *testing.T) {
	cases := []struct {
		target string
		want   string
	}{
		{"JP", "86JPRules.yaml"},
		{"Japan", "86JPRules.yaml"},
		{"HK", "86HKRules.yaml"},
		{"US", "86USRules.yaml"},
		{"bemly", "86BemlyRules.yaml"},
		{"Switch", "86SwitchRules.yaml"},
		{"DIRECT", "86DirectRules.yaml"},
		{"REJECT", "86RejectRules.yaml"},
		{"Unknown", ""},
	}

	for _, tc := range cases {
		gotA := getTargetFile(tc.target)
		gotB := targetToFile(tc.target)
		if gotA != tc.want {
			t.Errorf("getTargetFile(%q) = %q, want %q", tc.target, gotA, tc.want)
		}
		if gotB != gotA {
			t.Errorf("targetToFile(%q) = %q, want same as getTargetFile (%q)", tc.target, gotB, gotA)
		}
	}
}

func TestLoadTemplateSections(t *testing.T) {
	dir := t.TempDir()

	validTpl := strings.Join([]string{
		"proxies:",
		"  - name: node-a",
		"    type: ss",
		"proxy-groups:",
		"  - name: group-a",
		"    type: select",
		"rules:",
		"  - MATCH,DIRECT",
		"",
	}, "\n")
	if err := os.WriteFile(filepath.Join(dir, "node_a.yaml"), []byte(validTpl), 0644); err != nil {
		t.Fatalf("写入 validTpl 失败: %v", err)
	}

	onlyProxiesTpl := strings.Join([]string{
		"proxies:",
		"  - name: node-b",
		"    type: vmess",
		"",
	}, "\n")
	if err := os.WriteFile(filepath.Join(dir, "node_b.yaml"), []byte(onlyProxiesTpl), 0644); err != nil {
		t.Fatalf("写入 onlyProxiesTpl 失败: %v", err)
	}

	ignoredRuleTpl := "proxies:\n  - name: should-ignore\n"
	if err := os.WriteFile(filepath.Join(dir, "86ignored.yaml"), []byte(ignoredRuleTpl), 0644); err != nil {
		t.Fatalf("写入 ignoredRuleTpl 失败: %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, "empty.yaml"), []byte("   \n\n"), 0644); err != nil {
		t.Fatalf("写入 empty.yaml 失败: %v", err)
	}

	proxies, groups, count := loadTemplateSections(dir)
	if count != 2 {
		t.Fatalf("templateCount = %d, want 2", count)
	}
	if !strings.Contains(proxies, "node-a") || !strings.Contains(proxies, "node-b") {
		t.Fatalf("proxies 缺少期望节点: %q", proxies)
	}
	if strings.Contains(proxies, "should-ignore") {
		t.Fatalf("proxies 不应包含 86*.yaml 内容: %q", proxies)
	}
	if !strings.Contains(groups, "group-a") {
		t.Fatalf("proxyGroups 缺少期望策略组: %q", groups)
	}
}
