package main

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
	"gopkg.in/yaml.v3"
)

const (
	DevicesDir          = TemplatesDir + "/devices"
	DevicesManifestFile = DevicesDir + "/devices.yaml"
)

// DeviceEntry 描述单个需要从母模板生成的设备配置。
type DeviceEntry struct {
	Output    string    `yaml:"output"`
	Profile   string    `yaml:"profile"`
	DeviceID  string    `yaml:"device-id"`
	Overrides yaml.Node `yaml:"overrides"`
}

// DeviceManifest 描述 templates/devices/devices.yaml 清单结构。
type DeviceManifest struct {
	Master   string               `yaml:"master"`
	Profiles map[string]yaml.Node `yaml:"profiles"`
	Devices  []DeviceEntry        `yaml:"devices"`
}

// DeviceTemplateInfo 描述暴露给前端的安全设备模板元数据（不含 overrides 与 YAML 内容）。
type DeviceTemplateInfo struct {
	Output   string `json:"output"`
	Profile  string `json:"profile"`
	DeviceID string `json:"device_id"`
}

// listDeviceTemplatesInDir 安全读取 <templatesDir>/devices/devices.yaml 中的设备模板列表。
func listDeviceTemplatesInDir(templatesDir string) []DeviceTemplateInfo {
	result := make([]DeviceTemplateInfo, 0)
	manifestPath := filepath.Join(templatesDir, "devices", "devices.yaml")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return result
	}
	var manifest DeviceManifest
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return result
	}
	for _, entry := range manifest.Devices {
		if _, err := resolveSafeTemplatePath(templatesDir, entry.Output); err != nil {
			continue
		}
		result = append(result, DeviceTemplateInfo{
			Output:   filepath.ToSlash(filepath.Clean(entry.Output)),
			Profile:  entry.Profile,
			DeviceID: entry.DeviceID,
		})
	}
	return result
}

// listDeviceTemplates 返回生产 templates 目录下的安全设备模板列表。
func listDeviceTemplates() []DeviceTemplateInfo {
	return listDeviceTemplatesInDir(TemplatesDir)
}

// cloneYAMLNode 深拷贝 yaml.Node，确保多个设备合并时不互相污染。
func cloneYAMLNode(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	cp := *n
	if len(n.Content) > 0 {
		cp.Content = make([]*yaml.Node, len(n.Content))
		for i, child := range n.Content {
			cp.Content[i] = cloneYAMLNode(child)
		}
	}
	return &cp
}

// mergeYAMLMapping 将 src MappingNode 递归深度合并到 dst MappingNode。
// 已有的 Mapping 键递归合并；已有标量/序列键原地替换（保留键顺序）；缺失键追加到末尾。
func mergeYAMLMapping(dst, src *yaml.Node) {
	if dst == nil || src == nil || dst.Kind != yaml.MappingNode || src.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(src.Content); i += 2 {
		sKey := src.Content[i]
		sVal := src.Content[i+1]

		found := false
		for j := 0; j+1 < len(dst.Content); j += 2 {
			dKey := dst.Content[j]
			dVal := dst.Content[j+1]
			if dKey.Value == sKey.Value {
				if dVal.Kind == yaml.MappingNode && sVal.Kind == yaml.MappingNode {
					mergeYAMLMapping(dVal, sVal)
				} else {
					dst.Content[j+1] = cloneYAMLNode(sVal)
				}
				found = true
				break
			}
		}
		if !found {
			dst.Content = append(dst.Content, cloneYAMLNode(sKey), cloneYAMLNode(sVal))
		}
	}
}

// setYAMLDeviceID 在根 Mapping 中更新或创建 x-flow-collect.device-id，不影响其他字段。
func setYAMLDeviceID(rootMap *yaml.Node, deviceID string) {
	if rootMap == nil || rootMap.Kind != yaml.MappingNode || deviceID == "" {
		return
	}
	var fcNode *yaml.Node
	for i := 0; i+1 < len(rootMap.Content); i += 2 {
		if rootMap.Content[i].Value == "x-flow-collect" {
			fcNode = rootMap.Content[i+1]
			break
		}
	}
	if fcNode == nil || fcNode.Kind != yaml.MappingNode {
		fcKey := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "x-flow-collect"}
		fcNode = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		rootMap.Content = append(rootMap.Content, fcKey, fcNode)
	}
	for i := 0; i+1 < len(fcNode.Content); i += 2 {
		if fcNode.Content[i].Value == "device-id" {
			fcNode.Content[i+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: deviceID}
			return
		}
	}
	fcNode.Content = append(fcNode.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "device-id"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: deviceID},
	)
}

// resolveSafeTemplatePath 校验 relPath 位于 baseDir 之内，防止路径穿越。
func resolveSafeTemplatePath(baseDir, relPath string) (string, error) {
	if strings.TrimSpace(relPath) == "" {
		return "", fmt.Errorf("empty relative path")
	}
	if filepath.IsAbs(relPath) {
		return "", fmt.Errorf("absolute path not allowed: %s", relPath)
	}
	cleanRel := filepath.Clean(relPath)
	if cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes templates dir: %s", relPath)
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	absTarget, err := filepath.Abs(filepath.Join(absBase, cleanRel))
	if err != nil {
		return "", err
	}
	if absTarget != absBase && !strings.HasPrefix(absTarget, absBase+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes templates dir: %s", relPath)
	}
	return absTarget, nil
}

// renderDeviceConfig 基于母模板、profile 差异块、单设备 overrides 和 device-id 渲染设备 YAML。
func renderDeviceConfig(masterBytes []byte, masterName string, profileNode *yaml.Node, entry DeviceEntry) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(masterBytes, &doc); err != nil {
		return nil, fmt.Errorf("parse master YAML failed: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("master YAML root must be a mapping")
	}
	rootMap := doc.Content[0]

	if profileNode != nil && profileNode.Kind == yaml.MappingNode {
		mergeYAMLMapping(rootMap, profileNode)
	}
	if entry.Overrides.Kind == yaml.MappingNode {
		mergeYAMLMapping(rootMap, &entry.Overrides)
	}
	if entry.DeviceID != "" {
		setYAMLDeviceID(rootMap, entry.DeviceID)
	}

	var buf bytes.Buffer
	profileLabel := entry.Profile
	if profileLabel == "" {
		profileLabel = "default"
	}
	buf.WriteString(fmt.Sprintf("# Auto-generated from %s (profile=%s, device-id=%s). Edit master or devices/devices.yaml instead.\n",
		masterName, profileLabel, entry.DeviceID))

	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, fmt.Errorf("encode device YAML failed: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// syncDeviceTemplatesInDir 读取 <templatesDir>/devices/devices.yaml，并按母模板同步所有设备配置。
func syncDeviceTemplatesInDir(templatesDir string, logger *log.Logger) (int, int, error) {
	if logger == nil {
		logger = log.Default()
	}
	manifestPath := filepath.Join(templatesDir, "devices", "devices.yaml")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, 0, nil
		}
		return 0, 0, fmt.Errorf("read manifest failed: %w", err)
	}

	var manifest DeviceManifest
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return 0, 0, fmt.Errorf("parse manifest failed: %w", err)
	}
	if strings.TrimSpace(manifest.Master) == "" {
		return 0, 0, fmt.Errorf("manifest master field is empty")
	}

	masterPath, err := resolveSafeTemplatePath(templatesDir, manifest.Master)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid master path: %w", err)
	}
	masterBytes, err := os.ReadFile(masterPath)
	if err != nil {
		return 0, 0, fmt.Errorf("read master template failed: %w", err)
	}

	written := 0
	total := len(manifest.Devices)
	for _, entry := range manifest.Devices {
		targetPath, err := resolveSafeTemplatePath(templatesDir, entry.Output)
		if err != nil {
			return written, total, fmt.Errorf("invalid output path %q: %w", entry.Output, err)
		}
		if targetPath == masterPath {
			return written, total, fmt.Errorf("output path cannot overwrite master template: %s", entry.Output)
		}

		var profilePtr *yaml.Node
		if entry.Profile != "" {
			pn, ok := manifest.Profiles[entry.Profile]
			if !ok {
				return written, total, fmt.Errorf("unknown profile %q for device %q", entry.Profile, entry.Output)
			}
			// yaml.Node decoded inside map[string]yaml.Node is already the mapping/scalar node
			profilePtr = &pn
		}

		rendered, err := renderDeviceConfig(masterBytes, manifest.Master, profilePtr, entry)
		if err != nil {
			return written, total, fmt.Errorf("render %s failed: %w", entry.Output, err)
		}

		if existing, err := os.ReadFile(targetPath); err == nil && bytes.Equal(existing, rendered) {
			continue
		}

		if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
			return written, total, fmt.Errorf("mkdir for %s failed: %w", entry.Output, err)
		}
		tmpPath := targetPath + ".tmp"
		if err := os.WriteFile(tmpPath, rendered, 0644); err != nil {
			return written, total, fmt.Errorf("write tmp %s failed: %w", entry.Output, err)
		}
		if err := os.Rename(tmpPath, targetPath); err != nil {
			_ = os.Remove(tmpPath)
			return written, total, fmt.Errorf("rename %s failed: %w", entry.Output, err)
		}
		written++
		logger.Printf("[Devices] 已同步 %s (profile=%s, device-id=%s)", entry.Output, entry.Profile, entry.DeviceID)
	}

	return written, total, nil
}

// syncDeviceTemplates 执行生产 templates 目录下的母模板→设备配置同步。
func syncDeviceTemplates() {
	written, total, err := syncDeviceTemplatesInDir(TemplatesDir, log.Default())
	if err != nil {
		log.Printf("[Devices] ❌ 同步失败: %v", err)
		return
	}
	if total == 0 {
		return
	}
	if written == 0 {
		log.Printf("[Devices] 检查完成：共 %d 份设备配置，均已是最新", total)
	} else {
		log.Printf("[Devices] ✅ 同步完成：已更新 %d / %d 份设备配置", written, total)
	}
}

// currentManifestMasterPath 读取当前 devices.yaml 中配置的母模板绝对路径，供监听器过滤事件使用。
func currentManifestMasterPath() string {
	data, err := os.ReadFile(DevicesManifestFile)
	if err != nil {
		return ""
	}
	var m struct {
		Master string `yaml:"master"`
	}
	if err := yaml.Unmarshal(data, &m); err != nil || strings.TrimSpace(m.Master) == "" {
		return ""
	}
	p, err := resolveSafeTemplatePath(TemplatesDir, m.Master)
	if err != nil {
		return ""
	}
	return p
}

// watchDeviceTemplates 监听 templates/ 与 templates/devices/ 目录，
// 仅在母模板或 devices.yaml 发生变化时防抖 1 秒触发同步（忽略生成文件写入，避免死循环）。
func watchDeviceTemplates() {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		log.Printf("[Devices] 创建监听器失败: %v", err)
		return
	}
	defer watcher.Close()

	_ = os.MkdirAll(DevicesDir, 0755)
	if err := watcher.Add(TemplatesDir); err != nil {
		log.Printf("[Devices] 监听目录失败 %s: %v", TemplatesDir, err)
		return
	}
	if err := watcher.Add(DevicesDir); err != nil {
		log.Printf("[Devices] 监听目录失败 %s: %v", DevicesDir, err)
		return
	}

	absManifest, _ := filepath.Abs(DevicesManifestFile)
	log.Printf("[Devices] 正在监听母模板与 %s 的变化...", DevicesManifestFile)

	var debounceTimer *time.Timer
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
			absMaster := currentManifestMasterPath()
			if absEvent != absManifest && (absMaster == "" || absEvent != absMaster) {
				continue
			}
			log.Printf("[Devices] 检测到源文件变化: %s", filepath.Base(absEvent))
			if debounceTimer != nil {
				debounceTimer.Stop()
			}
			debounceTimer = time.AfterFunc(1*time.Second, func() {
				syncDeviceTemplates()
			})

		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			log.Printf("[Devices] 监听错误: %v", err)
		}
	}
}
