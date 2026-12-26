// HTTP 路由处理函数（Report, Auth, Stats）

package main

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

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

	// 3. 获取最新的订阅快照与主订阅模板名
	var subStats []SubSnapshot
	confLock.RLock()
	subUrls := make(map[string]string, len(conf.SubUrls))
	for k, v := range conf.SubUrls {
		subUrls[k] = v
	}
	mainSubFile := conf.MainSubFile
	confLock.RUnlock()

	for _, url := range subUrls {
		var snap SubSnapshot
		if err := db.Where("sub_url = ?", url).Order("date desc, id desc").First(&snap).Error; err == nil {
			subStats = append(subStats, snap)
		}
	}

	// 4. 统计设备信息 (新增，模仿 fake_api.go)
	var deviceStats []gin.H
	var deviceIDs []string
	db.Model(&TrafficRecord{}).Distinct("device_id").Pluck("device_id", &deviceIDs)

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

	type DeviceFirstSeen struct {
		DeviceID  string
		FirstSeen time.Time
	}
	var firstSeens []DeviceFirstSeen
	db.Model(&TrafficRecord{}).Select("device_id, MIN(timestamp) as first_seen").Group("device_id").Scan(&firstSeens)

	type DeviceLastSeen struct {
		DeviceID string
		LastSeen time.Time
	}
	var lastSeens []DeviceLastSeen
	db.Model(&TrafficRecord{}).Select("device_id, MAX(timestamp) as last_seen").Group("device_id").Scan(&lastSeens)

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
	firstSeenMap := make(map[string]time.Time)
	for _, s := range firstSeens {
		firstSeenMap[s.DeviceID] = s.FirstSeen
	}
	lastSeenMap := make(map[string]time.Time)
	for _, s := range lastSeens {
		lastSeenMap[s.DeviceID] = s.LastSeen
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
		lastSeen := lastSeenMap[devID]
		var lastSeenUnix int64
		if !lastSeen.IsZero() {
			lastSeenUnix = lastSeen.Unix()
		}
		isOnline := !lastSeen.IsZero() && now.Sub(lastSeen) <= 90*time.Second

		deviceStats = append(deviceStats, gin.H{
			"device_name": devID, "uptime": int64(time.Since(firstSeenMap[devID]).Seconds()),
			"last_seen": lastSeenUnix, "is_online": isOnline,
			"current_up": devToday.Up, "current_down": devToday.Down, "formatted_current_up": formatNetworkBytes(float64(devToday.Up)), "formatted_current_down": formatNetworkBytes(float64(devToday.Down)),
			"total_up": devTotal.Up, "total_down": devTotal.Down, "formatted_total_up": formatNetworkBytes(float64(devTotal.Up)), "formatted_total_down": formatNetworkBytes(float64(devTotal.Down)),
			"active_connections": activeConnsMap[devID], "closed_connections": 0, "total_connections": activeConnsMap[devID],
			"node_usage": devNodeDetails,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"date":          today.Format("2006-01-02"),
		"main_sub_file": mainSubFile,
		"summary":       summary,
		"node_stats":    nodeStats,
		"sub_stats":     subStats,
		"device_stats":  deviceStats,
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

// handleGetHistory 返回按时间桶聚合的历史流量序列（?range=1h|24h|7d）
func handleGetHistory(c *gin.Context) {
	now := time.Now()
	rangeKey := c.DefaultQuery("range", "24h")
	normalized, bucket, count, _ := resolveHistoryWindow(rangeKey)
	endAligned := now.Truncate(bucket)
	startTime := endAligned.Add(-time.Duration(count-1) * bucket)

	var records []TrafficRecord
	db.Where("timestamp >= ?", startTime).Order("timestamp ASC").Find(&records)

	_, bucketSec, points := aggregateHistoryBuckets(records, now, normalized)
	c.JSON(http.StatusOK, gin.H{
		"range":          normalized,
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
