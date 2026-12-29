// 配置文件和规则集的更新与获取
package main

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

// 配置文件常量（模板与规则集存放目录）
const (
	TemplatesDir = "./templates"
	RuleDir      = TemplatesDir + "/RuleSet"
	CSVFile      = TemplatesDir + "/86_rule_set_collect.csv"
)

// 规则集 AUTO 段格式常量（写入与解析共用，避免字面量漂移）
const (
	manualEndMarker         = "[MANUAL_END] Private"
	autoSectionHeaderPrefix = "# === [AUTO: "
	autoSectionHeaderSuffix = "] ==="
	autoSectionFooter       = "# =====================" // 段尾行 TrimSpace 后的完整形式（21 个 '='）
)

// HandleTriggerUpdate 触发 Go 版本的节点和规则更新，并发送邮件通知 (HTTP Handler)
func HandleTriggerUpdate(c *gin.Context) {
	go triggerUpdateTask()

	c.JSON(http.StatusOK, gin.H{
		"message": "更新任务已在后台触发，执行结果将通过邮件通知。",
	})
}

// updateSubUrls 下载订阅节点文件（原 triggerUpdateTask Phase 1）
func updateSubUrls() {
	updateSubUrlsWithLogger(log.Default())
}

// updateSubUrlsWithLogger 下载订阅节点文件，并将明细日志写入指定 logger。
// 返回是否存在下载或覆盖失败。
func updateSubUrlsWithLogger(logger *log.Logger) bool {
	if logger == nil {
		logger = log.Default()
	}
	logger.Println("--> Updating subscriptions...")

	if err := os.MkdirAll(RuleDir, 0755); err != nil {
		logger.Printf("❌ 无法创建目录 %s: %v\n", RuleDir, err)
	}

	confLock.RLock()
	subUrls := make(map[string]string, len(conf.SubUrls))
	for k, v := range conf.SubUrls {
		subUrls[k] = v
	}
	confLock.RUnlock()

	hasError := false
	for fileName, url := range subUrls {
		logger.Printf("⏳ Fetching nodes for [%s]...", fileName)
		targetFile := filepath.Join(TemplatesDir, fileName)
		tempFile := targetFile + ".tmp"

		err := downloadFile(url, tempFile, logger)
		if err != nil {
			logger.Printf("❌ Failed to update [%s]: %v. Retaining old file.", fileName, err)
			os.Remove(tempFile)
			hasError = true
		} else {
			if err := os.Rename(tempFile, targetFile); err != nil {
				logger.Printf("❌ 覆盖文件失败 [%s]: %v", fileName, err)
				hasError = true
			} else {
				logger.Printf("✅ Successfully updated [%s].", fileName)
			}
		}
	}

	return hasError
}

// updateRuleSets 编译规则集（原 triggerUpdateTask Phase 2）
func updateRuleSets() {
	updateRuleSetsWithLogger(log.Default())
}

// updateRuleSetsWithLogger 编译规则集，并将明细日志写入指定 logger。
// 返回是否存在编译错误或部分规则集下载/读取失败。
func updateRuleSetsWithLogger(logger *log.Logger) bool {
	if logger == nil {
		logger = log.Default()
	}
	logger.Println("--> Compiling cloud rule sets...")
	hasFailure, err := processRulesWithStats(logger)
	if err != nil {
		logger.Printf("❌ RuleSet compilation failed: %v\n", err)
		return true
	}
	if hasFailure {
		logger.Println("⚠️ RuleSet compilation finished with partial download/read failures (stale AUTO sections preserved).")
		return true
	}
	logger.Println("✅ All rule sets successfully compiled!")
	return false
}

// triggerUpdateTask 是真正的执行函数，供 HTTP handler 和手动触发复用
// 同时执行 SubUrls 下载和 RuleSet 编译
func triggerUpdateTask() {
	var outputBuilder strings.Builder
	logWriter := io.MultiWriter(os.Stdout, &outputBuilder)
	logger := log.New(logWriter, "", log.LstdFlags)

	logger.Println("===================================================")
	logger.Printf("🚀 [%s] Auto-Update Task Started (Go Native)\n", time.Now().Format("2006-01-02 15:04:05"))
	logger.Println("===================================================")

	hasError := false

	// Phase 1: SubUrls
	if updateSubUrlsWithLogger(logger) {
		hasError = true
	}

	// Phase 2: RuleSets
	if updateRuleSetsWithLogger(logger) {
		hasError = true
	}

	// Phase 3: Device Templates Sync (母模板 -> 分设备配置)
	syncDeviceTemplates()

	logger.Println("===================================================")
	logger.Printf("🎉 [%s] Auto-Update Task Finished\n", time.Now().Format("2006-01-02 15:04:05"))
	logger.Println("===================================================")

	// 发送邮件通知
	subject := fmt.Sprintf("【FlowCollect】节点与规则更新通知 - %s", time.Now().Format("2006-01-02 15:04:05"))
	body := outputBuilder.String()
	if hasError {
		subject = "【⚠️警告】" + subject + " (包含错误)"
	}

	sendEmail(subject, body)
}

// downloadFile 辅助函数：使用原生 http.Client 下载文件并写入临时文件
func downloadFile(url, tempFilePath string, logger *log.Logger) error {
	client := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return fmt.Errorf("创建请求失败: %v", err)
	}
	req.Header.Set("User-Agent", "clash.meta")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("请求失败: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP 状态码非200: %d", resp.StatusCode)
	}

	out, err := os.Create(tempFilePath)
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %v", err)
	}
	defer out.Close()

	_, err = io.Copy(out, resp.Body)
	if err != nil {
		return fmt.Errorf("写入文件失败: %v", err)
	}

	return nil
}

// getTargetFile 根据 target 映射对应的文件名（忽略大小写与首尾空白）
func getTargetFile(target string) string {
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "japan", "jp":
		return "86JPRules.yaml"
	case "hk":
		return "86HKRules.yaml"
	case "us":
		return "86USRules.yaml"
	case "bemly":
		return "86BemlyRules.yaml"
	case "switch":
		return "86SwitchRules.yaml"
	case "direct":
		return "86DirectRules.yaml"
	case "reject":
		return "86RejectRules.yaml"
	default:
		return ""
	}
}

// processRules 处理规则生成逻辑
func processRules(logger *log.Logger) error {
	_, err := processRulesWithStats(logger)
	return err
}

// processRulesWithStats 处理规则生成逻辑，并额外返回是否存在下载或读取失败。
func processRulesWithStats(logger *log.Logger) (bool, error) {
	ruleSetLock.Lock()
	defer ruleSetLock.Unlock()

	if _, err := os.Stat(CSVFile); os.IsNotExist(err) {
		return true, fmt.Errorf("Rule collection CSV not found: %s", CSVFile)
	}

	// 0. 先同步私人规则表（确保各地区规则集文件存在且私人规则为最新）
	if _, _, err := syncPrivateRulesInDirLocked(TemplatesDir, logger); err != nil {
		logger.Printf("[PrivateRules] ⚠️ 同步失败，继续使用现有私人规则段: %v", err)
	}

	// 1. Initialize: index existing AUTO sections and clear content after [MANUAL_END] Private
	files, err := filepath.Glob(filepath.Join(RuleDir, "86*.yaml"))
	// filePath -> 段名 -> 该规则集上一轮的完整 AUTO 段（本轮下载失败时回填用）
	staleSections := make(map[string]map[string]string)
	if err == nil {
		for _, file := range files {
			if content, readErr := os.ReadFile(file); readErr == nil {
				staleSections[file] = indexAutoSections(content)
			}
			truncateFileAtMarker(file, manualEndMarker)
		}
	}

	// 2. Parse CSV and process rules
	csvData, err := os.ReadFile(CSVFile)
	if err != nil {
		return true, fmt.Errorf("读取 CSV 失败: %v", err)
	}

	reader := csv.NewReader(strings.NewReader(string(csvData)))
	reader.FieldsPerRecord = -1 // 允许不一致的列数
	records, err := reader.ReadAll()
	if err != nil {
		return true, fmt.Errorf("解析 CSV 失败: %v", err)
	}

	tempRawFile := filepath.Join(TemplatesDir, "raw.tmp")
	defer os.Remove(tempRawFile) // 确保退出时删除临时文件

	// 统计变量
	totalProcessed := 0
	totalSkipped := 0
	totalDownloadFailed := 0
	totalReadFailed := 0
	totalRules := 0
	totalEntries := 0
	totalRestored := 0
	totalRestoredRules := 0

	for _, record := range records {
		if len(record) < 5 {
			continue
		}
		name := strings.TrimSpace(record[0])
		target := strings.TrimSpace(record[1])
		behavior := strings.TrimSpace(record[2])
		// localPath := strings.TrimSpace(record[3]) // Not used in bash
		url := strings.TrimSpace(record[4])

		if name == "" || strings.HasPrefix(name, "#") {
			continue
		}
		totalEntries++

		targetFileName := getTargetFile(target)
		if targetFileName == "" {
			logger.Printf("  ⚠️  跳过 %s: 未知 target '%s'", name, target)
			totalSkipped++
			continue
		}
		targetFile := filepath.Join(RuleDir, targetFileName)
		if _, err := os.Stat(targetFile); os.IsNotExist(err) {
			logger.Printf("  ⚠️  跳过 %s: 目标文件 %s 不存在", name, targetFile)
			totalSkipped++
			continue
		}

		logger.Printf("  -> %s (target=%s, behavior=%s)", name, target, behavior)

		// 1. 先下载
		err := downloadFile(url, tempRawFile, logger)
		if err != nil {
			logger.Printf("    ❌ 下载失败: %v", err)
			totalDownloadFailed++
			// 下载失败时回填上一轮的 AUTO 段，避免该规则集内容丢失
			if n, ok := restoreStaleSection(logger, staleSections, targetFile, name); ok {
				totalRestored++
				totalRestoredRules += n
			}
			continue
		}

		// 2. 再处理
		rawContent, err := os.ReadFile(tempRawFile)
		if err != nil {
			logger.Printf("    ❌ 读取失败: %v", err)
			totalReadFailed++
			if n, ok := restoreStaleSection(logger, staleSections, targetFile, name); ok {
				totalRestored++
				totalRestoredRules += n
			}
			continue
		}
		processedLines := processAwkLogic(string(rawContent), behavior)
		logger.Printf("    ✅ %d 条规则", len(processedLines))

		// 3. 下载+处理都成功，才写入文件
		appendToFile(targetFile, fmt.Sprintf("  # === [AUTO: %s] ===\n", name))
		for _, line := range processedLines {
			appendToFile(targetFile, line+"\n")
		}
		appendToFile(targetFile, "  # =====================\n\n")

		totalRules += len(processedLines)
		totalProcessed++
	}

	// 输出汇总
	logger.Printf("-------- CSV 编译统计 (共 %d 条) --------", totalEntries)
	logger.Printf("  成功: %d | 规则: %d 条", totalProcessed, totalRules)
	if totalSkipped > 0 {
		logger.Printf("  跳过: %d (未知 target 或目标文件不存在)", totalSkipped)
	}
	if totalDownloadFailed > 0 {
		logger.Printf("  下载失败: %d", totalDownloadFailed)
	}
	if totalReadFailed > 0 {
		logger.Printf("  读取失败: %d", totalReadFailed)
	}
	if totalRestored > 0 {
		logger.Printf("  ♻️ 保留旧规则: %d 个规则集 / %d 条 (下载失败时沿用上次内容)", totalRestored, totalRestoredRules)
	}
	logger.Printf("------------------------------------------")

	return totalDownloadFailed > 0 || totalReadFailed > 0, nil
}

// truncateFileAtMarker 模拟 bash 中的 sed -i '/\[MANUAL_END\] Private/q'
func truncateFileAtMarker(filePath, marker string) {
	file, err := os.Open(filePath)
	if err != nil {
		return
	}
	defer file.Close()

	var newContent strings.Builder
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		newContent.WriteString(line + "\n")
		if strings.Contains(line, marker) {
			break // 到达标记，停止读取后续内容
		}
	}
	newContent.WriteString("\n") // 补充一个空行

	// 重新写入
	os.WriteFile(filePath, []byte(newContent.String()), 0644)
}

// appendToFile 追加内容到文件
func appendToFile(filePath, content string) {
	f, err := os.OpenFile(filePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	f.WriteString(content)
}

// indexAutoSections 从截断前的备份内容中提取全部 [AUTO: <name>] 段。
// 返回 段名 -> 完整段文本（含头行、段尾分隔行和结尾空行），可直接交给 appendToFile 回写。
// 只扫描 manualEndMarker 之后的内容，避免把 MANUAL 块的 '=' 分隔线误判为段尾；
// 标记不存在时从头扫描（AUTO 段头格式足够特异，不会误判）。
func indexAutoSections(content []byte) map[string]string {
	sections := make(map[string]string)
	lines := strings.Split(string(content), "\n")

	// 与 truncateFileAtMarker 相同的定位谓词：从标记行之后开始
	start := 0
	for i, line := range lines {
		if strings.Contains(line, manualEndMarker) {
			start = i + 1
			break
		}
	}

	var (
		cur      string // 当前段名；"" 表示不在段内
		curBody  []string
		skipping bool // 重复段名：收集但不保存（首次出现优先）
	)
	endSection := func(foundFooter bool) {
		if cur == "" {
			return
		}
		if !skipping {
			if !foundFooter {
				// 未闭合段（EOF 或下一个段头前无段尾）：补规范的段尾
				curBody = append(curBody, "  "+autoSectionFooter)
			}
			sections[cur] = strings.Join(curBody, "\n") + "\n\n"
		}
		cur, curBody, skipping = "", nil, false
	}

	for _, line := range lines[start:] {
		trimmed := strings.TrimSpace(line)

		// 段头：  # === [AUTO: xxx] ===
		if strings.HasPrefix(trimmed, autoSectionHeaderPrefix) && strings.HasSuffix(trimmed, autoSectionHeaderSuffix) {
			endSection(false) // 前一段未闭合就遇到新段头，防御性补尾
			tag := strings.TrimSpace(trimmed[len(autoSectionHeaderPrefix) : len(trimmed)-len(autoSectionHeaderSuffix)])
			if tag == "" {
				continue
			}
			_, dup := sections[tag]
			cur, curBody, skipping = tag, []string{line}, dup
			continue
		}

		if cur == "" {
			continue
		}

		// 段尾：整行 TrimSpace 后完全等于分隔线（MANUAL 块的 42-'=' 行不会匹配）
		if trimmed == autoSectionFooter {
			curBody = append(curBody, line)
			endSection(true)
			continue
		}

		curBody = append(curBody, line)
	}
	endSection(false) // EOF 处未闭合段

	return sections
}

// extractAutoSection 单段提取（indexAutoSections 的便捷封装，便于单元测试）
func extractAutoSection(content []byte, name string) (string, bool) {
	sec, ok := indexAutoSections(content)[name]
	return sec, ok
}

// countAutoSectionRules 统计段内规则条数（非空、非注释行）
func countAutoSectionRules(section string) int {
	count := 0
	for _, line := range strings.Split(section, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		count++
	}
	return count
}

// restoreStaleSection 下载/处理失败时，把该规则集上一轮的 [AUTO: name] 段回填到目标文件。
// 返回保留的规则条数；ok=false 表示没有可保留的旧段（首次编译或此前已丢失）。
func restoreStaleSection(logger *log.Logger, stale map[string]map[string]string, targetFile, name string) (int, bool) {
	sec, ok := stale[targetFile][name]
	if !ok {
		logger.Printf("    ⚠️ 无历史规则可保留 [AUTO: %s]（首次编译或此前已丢失）", name)
		return 0, false
	}
	appendToFile(targetFile, sec)
	n := countAutoSectionRules(sec)
	logger.Printf("    ♻️ 保留 [AUTO: %s] 上次内容 %d 条", name, n)
	return n, true
}

// processAwkLogic 模拟 bash 脚本中复杂的 awk 处理逻辑
func processAwkLogic(content, behavior string) []string {
	var result []string
	scanner := bufio.NewScanner(strings.NewReader(content))

	// 正则表达式预编译
	reEmpty := regexp.MustCompile(`^\s*$`)
	reComment := regexp.MustCompile(`^#`)
	rePayload := regexp.MustCompile(`^payload:`)
	reDashStart := regexp.MustCompile(`^\s*-\s*`)
	reQuotes := regexp.MustCompile(`['"]`)

	inPayload := false

	for scanner.Scan() {
		line := scanner.Text()

		if behavior == "domain" {
			// /^#/ || /^payload:/ || /^[[:space:]]*$/ {next}
			if reComment.MatchString(line) || rePayload.MatchString(line) || reEmpty.MatchString(line) {
				continue
			}

			// sub(/^[[:space:]]*-[[:space:]]*/, "");
			processed := reDashStart.ReplaceAllString(line, "")
			// gsub(/[\047\042]/, "");
			processed = reQuotes.ReplaceAllString(processed, "")

			if strings.HasPrefix(processed, "+.") {
				result = append(result, "  - DOMAIN-SUFFIX,"+processed[2:])
			} else if strings.HasPrefix(processed, "+") {
				result = append(result, "  - DOMAIN-SUFFIX,"+processed[1:])
			} else if strings.HasPrefix(processed, "full:") {
				result = append(result, "  - DOMAIN,"+processed[5:])
			} else if strings.HasPrefix(processed, "domain:") {
				result = append(result, "  - DOMAIN-SUFFIX,"+processed[7:])
			} else {
				result = append(result, "  - DOMAIN-SUFFIX,"+processed)
			}

		} else {
			// BEGIN { in_payload=0 }
			// /^payload:/ { in_payload=1; next }
			if rePayload.MatchString(line) {
				inPayload = true
				continue
			}
			// in_payload && /^[[:space:]]*-[[:space:]]*/ { print $0 }
			if inPayload && reDashStart.MatchString(line) {
				result = append(result, line)
			}
		}
	}
	return result
}

// ExtractConfigFromMainSub 从 Clash YAML 配置文件中提取监听端口和认证 Token
// 优先读取 mixed-port，其次 port；Token 读取 secret 字段
// 返回值：port（不含冒号）、token、error
func ExtractConfigFromMainSub(filename string) (string, string, error) {
	filePath := filepath.Join(TemplatesDir, filename)

	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", "", fmt.Errorf("读取订阅配置文件失败 %s: %v", filePath, err)
	}

	// 使用 yaml.Node 进行灵活解析，避免因字段缺失导致整份解析失败
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return "", "", fmt.Errorf("解析 YAML 失败 %s: %v", filePath, err)
	}

	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return "", "", fmt.Errorf("YAML 文档为空: %s", filePath)
	}

	mapping := root.Content[0]
	if mapping.Kind != yaml.MappingNode {
		return "", "", fmt.Errorf("YAML 根节点非 Mapping: %s", filePath)
	}

	// 遍历顶层键值对，提取 mixed-port / port / secret
	var mixedPort, port, secret string
	for i := 0; i < len(mapping.Content)-1; i += 2 {
		keyNode := mapping.Content[i]
		valNode := mapping.Content[i+1]
		switch keyNode.Value {
		case "mixed-port":
			mixedPort = valNode.Value
		case "port":
			port = valNode.Value
		case "secret":
			secret = valNode.Value
		}
	}

	// 优先 mixed-port，其次 port
	listenPort := mixedPort
	if listenPort == "" {
		listenPort = port
	}

	// 验证端口有效性
	if listenPort != "" {
		if p, err := strconv.Atoi(listenPort); err != nil || p < 1 || p > 65535 {
			return "", "", fmt.Errorf("无效端口号 %s (来源: %s)", listenPort, filePath)
		}
	}

	return listenPort, secret, nil
}

// watchCSV 监听 templates/ 目录下的 CSV 文件变化：
// - 86_rule_set_collect.csv 变更 → 防抖 2 秒后重新编译外部规则集
// - 86_private_rules.csv 变更 → 防抖 1 秒后仅同步私人规则段（秒级生效，不重拉外部规则）
func watchCSV() {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		log.Printf("[CSV] 创建文件监听器失败: %v", err)
		return
	}
	defer watcher.Close()

	if err := watcher.Add(TemplatesDir); err != nil {
		log.Printf("[CSV] 监听目录失败 %s: %v", TemplatesDir, err)
		return
	}

	absCollect, _ := filepath.Abs(CSVFile)
	absPrivate, _ := filepath.Abs(PrivateRulesCSVFile)
	log.Printf("[CSV] 正在监听 %s 与 %s 的变化...", CSVFile, PrivateRulesCSVFile)

	var collectTimer *time.Timer
	var privateTimer *time.Timer

	for {
		select {
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			if event.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) == 0 {
				continue
			}
			absEvent, err := filepath.Abs(event.Name)
			if err != nil {
				continue
			}
			switch absEvent {
			case absCollect:
				log.Printf("[CSV] 检测到规则集清单变化: %s", filepath.Base(absEvent))
				if collectTimer != nil {
					collectTimer.Stop()
				}
				collectTimer = time.AfterFunc(2*time.Second, func() {
					log.Println("[CSV] 开始重新编译规则集...")
					processRules(log.Default())
					log.Println("[CSV] 规则集重新编译完成")
				})
			case absPrivate:
				log.Printf("[PrivateRules] 检测到私人规则表变化: %s", filepath.Base(absEvent))
				if privateTimer != nil {
					privateTimer.Stop()
				}
				privateTimer = time.AfterFunc(1*time.Second, func() {
					syncPrivateRules()
				})
			}

		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			log.Printf("[CSV] 监听错误: %v", err)
		}
	}
}
