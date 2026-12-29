package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	PrivateRulesCSVFile = TemplatesDir + "/86_private_rules.csv"
	manualBorderLine    = "  # =========================================="
)

// ruleSetLock 串行化对 RuleSet/86*.yaml 的读写，防止外部规则集编译与私人规则热同步并发竞争。
var ruleSetLock sync.Mutex

// allManagedRuleSetFiles 为受 86_private_rules.csv 托管的全部地区/策略规则集文件。
var allManagedRuleSetFiles = []string{
	"86BemlyRules.yaml",
	"86DirectRules.yaml",
	"86HKRules.yaml",
	"86JPRules.yaml",
	"86RejectRules.yaml",
	"86SwitchRules.yaml",
	"86USRules.yaml",
}

// PrivateRule 表示 86_private_rules.csv 中的一条私人规则记录。
type PrivateRule struct {
	Target   string
	RuleType string
	Pattern  string
	Option   string
	Comment  string
}

func (r PrivateRule) formatPayloadLine() string {
	if r.Option != "" {
		return fmt.Sprintf("  - %s,%s,%s", r.RuleType, r.Pattern, r.Option)
	}
	return fmt.Sprintf("  - %s,%s", r.RuleType, r.Pattern)
}

// parsePrivateRulesCSV 解析私人规则 CSV 表（#TargetGroup,RuleType,Pattern,Option,Comment）。
// 按目标规则集文件分组并在组内去重（保留首次出现顺序）。
func parsePrivateRulesCSV(data []byte, logger *log.Logger) (map[string][]PrivateRule, int, int, error) {
	if logger == nil {
		logger = log.Default()
	}
	reader := csv.NewReader(strings.NewReader(string(data)))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	records, err := reader.ReadAll()
	if err != nil {
		return nil, 0, 0, fmt.Errorf("解析私人规则 CSV 失败: %w", err)
	}

	byFile := make(map[string][]PrivateRule)
	seen := make(map[string]map[string]bool)
	totalValid := 0
	totalSkipped := 0

	for rowIdx, rec := range records {
		if len(rec) == 0 {
			continue
		}
		first := strings.TrimSpace(rec[0])
		if first == "" || strings.HasPrefix(first, "#") {
			continue
		}
		if len(rec) < 3 {
			logger.Printf("[PrivateRules] ⚠️ 第 %d 行列数不足 (<3)，已跳过", rowIdx+1)
			totalSkipped++
			continue
		}

		target := first
		ruleType := strings.TrimSpace(rec[1])
		pattern := strings.TrimSpace(rec[2])
		option := ""
		comment := ""
		if len(rec) >= 4 {
			option = strings.TrimSpace(rec[3])
		}
		if len(rec) >= 5 {
			comment = strings.TrimSpace(strings.Join(rec[4:], ","))
		}

		if ruleType == "" || pattern == "" {
			logger.Printf("[PrivateRules] ⚠️ 第 %d 行 RuleType 或 Pattern 为空，已跳过", rowIdx+1)
			totalSkipped++
			continue
		}

		targetFile := getTargetFile(target)
		if targetFile == "" {
			logger.Printf("[PrivateRules] ⚠️ 第 %d 行未知 Target '%s'，已跳过", rowIdx+1, target)
			totalSkipped++
			continue
		}

		rule := PrivateRule{
			Target:   target,
			RuleType: ruleType,
			Pattern:  pattern,
			Option:   option,
			Comment:  comment,
		}
		line := rule.formatPayloadLine()
		if seen[targetFile] == nil {
			seen[targetFile] = make(map[string]bool)
		}
		if seen[targetFile][line] {
			continue
		}
		seen[targetFile][line] = true
		byFile[targetFile] = append(byFile[targetFile], rule)
		totalValid++
	}

	return byFile, totalValid, totalSkipped, nil
}

// renderPrivateManualBlock 渲染兼容 [MANUAL_END] Private 标记的 YAML 私人规则段。
func renderPrivateManualBlock(rules []PrivateRule) string {
	var sb strings.Builder
	sb.WriteString("payload:\n")
	sb.WriteString(manualBorderLine + "\n")
	sb.WriteString("  # [MANUAL_START] Private (synced from 86_private_rules.csv)\n")
	sb.WriteString(manualBorderLine + "\n")

	lastComment := ""
	for _, r := range rules {
		if r.Comment != "" && r.Comment != lastComment {
			sb.WriteString("  # " + r.Comment + "\n")
			lastComment = r.Comment
		}
		sb.WriteString(r.formatPayloadLine() + "\n")
	}

	sb.WriteString(manualBorderLine + "\n")
	sb.WriteString("  # " + manualEndMarker + "\n")
	return sb.String()
}

// extractAutoTail 原样保留现有规则集文件中 [MANUAL_END] Private 行之后的全部内容（含 [AUTO: ...] 段）。
func extractAutoTail(content []byte) string {
	if len(content) == 0 {
		return "\n"
	}
	s := string(content)
	offset := 0
	for offset < len(s) {
		nl := strings.IndexByte(s[offset:], '\n')
		var line, rest string
		if nl == -1 {
			line = s[offset:]
			rest = ""
		} else {
			line = s[offset : offset+nl]
			rest = s[offset+nl+1:]
		}
		if strings.Contains(line, manualEndMarker) {
			if rest == "" {
				return "\n"
			}
			// 确保 [MANUAL_END] Private 与后续内容之间保持单个空行，不随重复同步累积
			if !strings.HasPrefix(rest, "\n") {
				return "\n" + rest
			}
			return rest
		}
		if nl == -1 {
			break
		}
		offset += nl + 1
	}
	return "\n"
}

// syncPrivateRulesInDirLocked 在调用方已持有 ruleSetLock 时执行私人规则表到 RuleSet/*.yaml 的同步。
func syncPrivateRulesInDirLocked(templatesDir string, logger *log.Logger) (int, int, error) {
	if logger == nil {
		logger = log.Default()
	}
	csvPath := filepath.Join(templatesDir, "86_private_rules.csv")
	data, err := os.ReadFile(csvPath)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, 0, nil
		}
		return 0, 0, fmt.Errorf("读取私人规则表失败: %w", err)
	}

	byFile, totalRules, totalSkipped, err := parsePrivateRulesCSV(data, logger)
	if err != nil {
		return 0, 0, err
	}

	ruleDir := filepath.Join(templatesDir, "RuleSet")
	if err := os.MkdirAll(ruleDir, 0755); err != nil {
		return 0, 0, fmt.Errorf("创建 RuleSet 目录失败: %w", err)
	}

	written := 0
	for _, fileName := range allManagedRuleSetFiles {
		targetPath := filepath.Join(ruleDir, fileName)
		existing, _ := os.ReadFile(targetPath)
		tail := extractAutoTail(existing)
		newContent := []byte(renderPrivateManualBlock(byFile[fileName]) + tail)

		if len(existing) > 0 && bytes.Equal(existing, newContent) {
			continue
		}

		tmpPath := targetPath + ".tmp"
		if err := os.WriteFile(tmpPath, newContent, 0644); err != nil {
			return written, totalRules, fmt.Errorf("写入临时文件 %s 失败: %w", tmpPath, err)
		}
		if err := os.Rename(tmpPath, targetPath); err != nil {
			_ = os.Remove(tmpPath)
			return written, totalRules, fmt.Errorf("原子覆盖 %s 失败: %w", targetPath, err)
		}
		written++
		logger.Printf("[PrivateRules] 已同步 %s (%d 条私人规则)", fileName, len(byFile[fileName]))
	}

	if totalSkipped > 0 {
		logger.Printf("[PrivateRules] 提示: 共跳过 %d 条无效行", totalSkipped)
	}
	return written, totalRules, nil
}

// syncPrivateRulesInDir 加锁执行指定 templatesDir 下的私人规则同步。
func syncPrivateRulesInDir(templatesDir string, logger *log.Logger) (int, int, error) {
	ruleSetLock.Lock()
	defer ruleSetLock.Unlock()
	return syncPrivateRulesInDirLocked(templatesDir, logger)
}

// syncPrivateRulesWithLogger 同步生产目录私人规则并输出汇总日志。
func syncPrivateRulesWithLogger(logger *log.Logger) error {
	if logger == nil {
		logger = log.Default()
	}
	written, totalRules, err := syncPrivateRulesInDir(TemplatesDir, logger)
	if err != nil {
		logger.Printf("[PrivateRules] ❌ 同步失败: %v", err)
		return err
	}
	if _, statErr := os.Stat(PrivateRulesCSVFile); os.IsNotExist(statErr) {
		return nil
	}
	if written == 0 {
		logger.Printf("[PrivateRules] 检查完成：共 %d 条私人规则，全部文件已是最新", totalRules)
	} else {
		logger.Printf("[PrivateRules] ✅ 同步完成：已更新 %d 个规则集文件（共 %d 条私人规则）", written, totalRules)
	}
	return nil
}

// syncPrivateRules 使用默认日志器同步生产目录私人规则。
func syncPrivateRules() {
	_ = syncPrivateRulesWithLogger(log.Default())
}
