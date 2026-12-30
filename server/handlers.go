// HTTP 路由处理函数（Report, Auth, Stats）

package main

import (
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// SafeSubStat 是暴露给前端的脱敏订阅快照，绝不包含原始订阅 URL 或 Token。
type SafeSubStat struct {
	ID          uint      `json:"id"`
	Name        string    `json:"name"`
	Used        int64     `json:"used"`
	Total       int64     `json:"total"`
	Expire      int64     `json:"expire"`
	ExpireLabel string    `json:"expire_label,omitempty"`
	Date        time.Time `json:"date"`
}

// parseSQLiteTime 解析 SQLite 聚合函数（MIN/MAX(timestamp)）返回的时间字符串。
func parseSQLiteTime(raw string, loc *time.Location) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	if loc == nil {
		loc = time.Local
	}

	tzLayouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05Z07:00",
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05 -0700 MST",
	}
	for _, layout := range tzLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.In(loc)
		}
	}

	naiveLayouts := []string{
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range naiveLayouts {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t
		}
	}
	return time.Time{}
}

// formatSubDisplayName 生成脱敏后的订阅展示名称（优先使用 INI key，回退为仅含主机名的域名）。
func formatSubDisplayName(key, rawURL string) string {
	clean := strings.TrimSpace(key)
	lower := strings.ToLower(clean)
	switch {
	case strings.HasSuffix(lower, ".yaml"):
		clean = clean[:len(clean)-5]
	case strings.HasSuffix(lower, ".yml"):
		clean = clean[:len(clean)-4]
	}
	lower = strings.ToLower(clean)
	switch {
	case strings.HasSuffix(lower, "_nodes"):
		clean = clean[:len(clean)-6]
	case strings.HasSuffix(lower, "-nodes"):
		clean = clean[:len(clean)-6]
	}
	clean = strings.Trim(clean, "_- ")
	if clean != "" {
		return clean
	}

	if u, err := url.Parse(strings.TrimSpace(rawURL)); err == nil {
		if host := strings.TrimPrefix(u.Hostname(), "www."); host != "" {
			return host
		}
	}
	return "Proxy Provider"
}

// 提取的上报处理逻辑
func handleReport(c *gin.Context) {
	confLock.RLock()
	token := conf.ServerToken
	confLock.RUnlock()

	if c.GetHeader("Authorization") != "Bearer "+token {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var data struct {
		Timestamp   int64  `json:"timestamp"`
		DeviceID    string `json:"device_id"`
		NodeName    string `json:"node_name"`
		UpDelta     int64  `json:"up_delta"`
		DownDelta   int64  `json:"down_delta"`
		IsProxy     bool   `json:"is_proxy"`
		ActiveConns int    `json:"active_connections"`
	}

	if err := c.ShouldBindJSON(&data); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	db.Create(&TrafficRecord{
		Timestamp:   time.Unix(data.Timestamp, 0),
		DeviceID:    data.DeviceID,
		NodeName:    data.NodeName,
		UpDelta:     data.UpDelta,
		DownDelta:   data.DownDelta,
		IsProxy:     data.IsProxy,
		ActiveConns: data.ActiveConns,
	})
	c.Status(http.StatusOK)
}

// 处理登录认证
func handleAuth(c *gin.Context) {
	var loginReq struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}

	if err := c.ShouldBindJSON(&loginReq); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求格式错误"})
		return
	}

	confLock.RLock()
	validUser := conf.DashUser
	if validUser == "" {
		validUser = conf.EmailUser
	}
	validPass := conf.DashPass
	if validPass == "" {
		validPass = conf.ServerToken
	}
	apiToken := conf.ServerToken
	confLock.RUnlock()

	if validUser != "" && loginReq.Username == validUser && loginReq.Password == validPass {
		c.JSON(http.StatusOK, gin.H{"token": apiToken})
		return
	}

	c.JSON(http.StatusUnauthorized, gin.H{"error": "用户名或密码错误，请检查 ServerSetting.ini"})
}

// Vue3 后端接口逻辑
func handleGetStats(c *gin.Context) {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	// 1. 统计今日各节点流量排行
	type NodeResult struct {
		NodeName string `json:"node_name"`
		Total    int64  `json:"total"`
		IsProxy  bool   `json:"is_proxy"`
	}
	var nodeStats []NodeResult
	db.Model(&TrafficRecord{}).Select("node_name, SUM(up_delta + down_delta) as total, is_proxy").Where("timestamp >= ?", today).Group("node_name").Order("total DESC").Scan(&nodeStats)

	// 2. 统计今日代理 vs 本地总量
	var summary struct {
		ProxyUp   int64 `json:"proxy_up"`
		ProxyDown int64 `json:"proxy_down"`
		LocalUp   int64 `json:"local_up"`
		LocalDown int64 `json:"local_down"`
	}
	db.Model(&TrafficRecord{}).Where("timestamp >= ? AND is_proxy = ?", today, true).Select("COALESCE(SUM(up_delta), 0)").Scan(&summary.ProxyUp)
	db.Model(&TrafficRecord{}).Where("timestamp >= ? AND is_proxy = ?", today, true).Select("COALESCE(SUM(down_delta), 0)").Scan(&summary.ProxyDown)
	db.Model(&TrafficRecord{}).Where("timestamp >= ? AND is_proxy = ?", today, false).Select("COALESCE(SUM(up_delta), 0)").Scan(&summary.LocalUp)
	db.Model(&TrafficRecord{}).Where("timestamp >= ? AND is_proxy = ?", today, false).Select("COALESCE(SUM(down_delta), 0)").Scan(&summary.LocalDown)

	// 3. 获取最新的脱敏订阅快照与主订阅模板名（绝不返回原始 SubUrl/Token）
	subStats := make([]SafeSubStat, 0)
	confLock.RLock()
	subUrls := make(map[string]string, len(conf.SubUrls))
	for k, v := range conf.SubUrls {
		subUrls[k] = v
	}
	mainSubFile := conf.MainSubFile
	confLock.RUnlock()

	subKeys := make([]string, 0, len(subUrls))
	for k := range subUrls {
		subKeys = append(subKeys, k)
	}
	sort.Strings(subKeys)

	for _, k := range subKeys {
		rawURL := subUrls[k]
		var snap SubSnapshot
		if err := db.Where("sub_url = ?", rawURL).Order("date desc, id desc").First(&snap).Error; err == nil {
			subStats = append(subStats, SafeSubStat{
				ID:     snap.ID,
				Name:   formatSubDisplayName(k, rawURL),
				Used:   snap.Used,
				Total:  snap.Total,
				Expire: snap.Expire,
				Date:   snap.Date,
			})
		}
	}
	if hy2Stat := getHy2SafeSubStat(now); hy2Stat != nil {
		subStats = append(subStats, *hy2Stat)
	}

	// 4. 统计设备信息
	deviceStats := make([]gin.H, 0)
	var deviceIDs []string
	db.Model(&TrafficRecord{}).Distinct("device_id").Where("device_id != ?", "").Pluck("device_id", &deviceIDs)

	// a. 预查询，避免N+1
	type DeviceTraffic struct {
		DeviceID string
		Up       int64
		Down     int64
	}
	var todayTraffics, totalTraffics []DeviceTraffic
	db.Model(&TrafficRecord{}).Select("device_id, SUM(up_delta) as up, SUM(down_delta) as down").Where("timestamp >= ?", today).Group("device_id").Scan(&todayTraffics)
	db.Model(&TrafficRecord{}).Select("device_id, SUM(up_delta) as up, SUM(down_delta) as down").Group("device_id").Scan(&totalTraffics)

	type DeviceNodeUsage struct {
		DeviceID, NodeName string
		Up, Down           int64
	}
	var nodeUsages []DeviceNodeUsage
	db.Model(&TrafficRecord{}).Select("device_id, node_name, SUM(up_delta) as up, SUM(down_delta) as down").Where("timestamp >= ?", today).Group("device_id, node_name").Scan(&nodeUsages)

	type DeviceLifecycleRow struct {
		DeviceID   string
		FirstSeen  string
		LastSeen   string
		ActiveDays int
	}
	var lifecycles []DeviceLifecycleRow
	db.Model(&TrafficRecord{}).
		Select("device_id, MIN(timestamp) as first_seen, MAX(timestamp) as last_seen, COUNT(DISTINCT date(timestamp, 'localtime')) as active_days").
		Where("device_id != ?", "").
		Group("device_id").
		Scan(&lifecycles)

	// 查询每个设备今日最新一条记录的活跃连接数
	activeConnsMap := make(map[string]int)
	for _, devID := range deviceIDs {
		var latest TrafficRecord
		if err := db.Where("device_id = ? AND timestamp >= ?", devID, today).
			Order("timestamp DESC, id DESC").First(&latest).Error; err == nil {
			activeConnsMap[devID] = latest.ActiveConns
		}
	}

	// b. 数据整理到Map
	todayTrafficMap := make(map[string]DeviceTraffic)
	for _, t := range todayTraffics {
		todayTrafficMap[t.DeviceID] = t
	}
	totalTrafficMap := make(map[string]DeviceTraffic)
	for _, t := range totalTraffics {
		totalTrafficMap[t.DeviceID] = t
	}
	nodeUsageMap := make(map[string][]DeviceNodeUsage)
	for _, u := range nodeUsages {
		nodeUsageMap[u.DeviceID] = append(nodeUsageMap[u.DeviceID], u)
	}
	lifecycleMap := make(map[string]DeviceLifecycleRow)
	for _, lc := range lifecycles {
		lifecycleMap[lc.DeviceID] = lc
	}

	// c. 组装最终数据
	for _, devID := range deviceIDs {
		devToday := todayTrafficMap[devID]
		devTotal := totalTrafficMap[devID]
		devNodes := nodeUsageMap[devID]
		var devNodeDetails []gin.H
		for _, nu := range devNodes {
			devNodeDetails = append(devNodeDetails, gin.H{"name": nu.NodeName, "up_value": nu.Up, "down_value": nu.Down, "formatted_value": formatNetworkBytes(float64(nu.Up + nu.Down))})
		}
		lc := lifecycleMap[devID]
		firstSeen := parseSQLiteTime(lc.FirstSeen, now.Location())
		lastSeen := parseSQLiteTime(lc.LastSeen, now.Location())

		var firstSeenUnix, lastSeenUnix, uptimeSec int64
		if !firstSeen.IsZero() {
			firstSeenUnix = firstSeen.Unix()
			uptimeSec = int64(now.Sub(firstSeen).Seconds())
			if uptimeSec < 0 {
				uptimeSec = 0
			}
		}
		if !lastSeen.IsZero() {
			lastSeenUnix = lastSeen.Unix()
		}
		isOnline := !lastSeen.IsZero() && now.Sub(lastSeen) <= 90*time.Second
		activeDays := lc.ActiveDays
		if activeDays <= 0 && !firstSeen.IsZero() {
			activeDays = 1
		}
		activeConns := 0
		if isOnline {
			activeConns = activeConnsMap[devID]
		}

		deviceStats = append(deviceStats, gin.H{
			"device_name":            devID,
			"uptime":                 uptimeSec,
			"active_days":            activeDays,
			"first_seen":             firstSeenUnix,
			"last_seen":              lastSeenUnix,
			"is_online":              isOnline,
			"current_up":             devToday.Up,
			"current_down":           devToday.Down,
			"formatted_current_up":   formatNetworkBytes(float64(devToday.Up)),
			"formatted_current_down": formatNetworkBytes(float64(devToday.Down)),
			"total_up":               devTotal.Up,
			"total_down":             devTotal.Down,
			"formatted_total_up":     formatNetworkBytes(float64(devTotal.Up)),
			"formatted_total_down":   formatNetworkBytes(float64(devTotal.Down)),
			"active_connections":     activeConns,
			"closed_connections":     0,
			"total_connections":      activeConns,
			"node_usage":             devNodeDetails,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"date":             today.Format("2006-01-02"),
		"main_sub_file":    mainSubFile,
		"summary":          summary,
		"node_stats":       nodeStats,
		"sub_stats":        subStats,
		"device_stats":     deviceStats,
		"device_templates": listDeviceTemplates(),
	})
}

// HistoryPoint 表示单个时间桶内的代理/直连流量聚合结果
type HistoryPoint struct {
	Timestamp  int64  `json:"timestamp"`
	Label      string `json:"label"`
	ProxyUp    int64  `json:"proxy_up"`
	ProxyDown  int64  `json:"proxy_down"`
	DirectUp   int64  `json:"direct_up"`
	DirectDown int64  `json:"direct_down"`
	TotalUp    int64  `json:"total_up"`
	TotalDown  int64  `json:"total_down"`
}

func resolveHistoryWindow(rangeKey string) (normalized string, bucket time.Duration, count int, labelFmt string) {
	switch rangeKey {
	case "1h":
		return "1h", 2 * time.Minute, 30, "15:04"
	case "7d":
		return "7d", 6 * time.Hour, 28, "01-02 15:00"
	default:
		return "24h", time.Hour, 24, "15:04"
	}
}

// aggregateHistoryBuckets 将流量记录按连续时间桶聚合（空桶补 0），供 /api/history 与单元测试共用
func aggregateHistoryBuckets(records []TrafficRecord, now time.Time, rangeKey string) (string, int64, []HistoryPoint) {
	normalized, bucket, count, labelFmt := resolveHistoryWindow(rangeKey)
	loc := now.Location()
	// 将 now 对齐到当前时间桶起点（本地时区）
	endAligned := now.In(loc).Truncate(bucket)
	start := endAligned.Add(-time.Duration(count-1) * bucket)

	points := make([]HistoryPoint, count)
	for i := 0; i < count; i++ {
		ts := start.Add(time.Duration(i) * bucket)
		points[i] = HistoryPoint{
			Timestamp: ts.Unix(),
			Label:     ts.Format(labelFmt),
		}
	}

	for _, rec := range records {
		recTime := rec.Timestamp.In(loc)
		if recTime.Before(start) {
			continue
		}
		idx := int(recTime.Sub(start) / bucket)
		if idx < 0 || idx >= count {
			continue
		}
		if rec.IsProxy {
			points[idx].ProxyUp += rec.UpDelta
			points[idx].ProxyDown += rec.DownDelta
		} else {
			points[idx].DirectUp += rec.UpDelta
			points[idx].DirectDown += rec.DownDelta
		}
		points[idx].TotalUp += rec.UpDelta
		points[idx].TotalDown += rec.DownDelta
	}

	return normalized, int64(bucket / time.Second), points
}

// handleGetHistory 返回按时间桶聚合的历史流量序列（?range=1h|24h|7d&device=<id>）
func handleGetHistory(c *gin.Context) {
	now := time.Now()
	rangeKey := c.DefaultQuery("range", "24h")
	deviceID := strings.TrimSpace(c.Query("device"))
	normalized, bucket, count, _ := resolveHistoryWindow(rangeKey)
	endAligned := now.Truncate(bucket)
	startTime := endAligned.Add(-time.Duration(count-1) * bucket)

	var records []TrafficRecord
	q := db.Where("timestamp >= ?", startTime)
	if deviceID != "" {
		q = q.Where("device_id = ?", deviceID)
	}
	q.Order("timestamp ASC").Find(&records)

	_, bucketSec, points := aggregateHistoryBuckets(records, now, normalized)
	c.JSON(http.StatusOK, gin.H{
		"range":          normalized,
		"device":         deviceID,
		"bucket_seconds": bucketSec,
		"points":         points,
	})
}

// handleGetDevices 返回数据库中所有已知的设备 ID 列表
func handleGetDevices(c *gin.Context) {
	var deviceIDs []string
	db.Model(&TrafficRecord{}).Distinct("device_id").Where("device_id != ?", "").Pluck("device_id", &deviceIDs)
	c.JSON(http.StatusOK, gin.H{"devices": deviceIDs})
}
