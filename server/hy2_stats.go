package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
)

const hy2PollInterval = 30 * time.Second

// computeQuotaCycleKey 计算当前时间所属计费周期键（YYYY-MM-DD）及下次重置时间。
func computeQuotaCycleKey(now time.Time, resetDay int) (string, time.Time) {
	if resetDay < 1 || resetDay > 28 {
		resetDay = 1
	}
	loc := now.Location()
	y, m, d := now.Year(), now.Month(), now.Day()

	var cycleStart time.Time
	if d >= resetDay {
		cycleStart = time.Date(y, m, resetDay, 0, 0, 0, 0, loc)
	} else {
		prevMonth := time.Date(y, m, 1, 0, 0, 0, 0, loc).AddDate(0, -1, 0)
		cycleStart = time.Date(prevMonth.Year(), prevMonth.Month(), resetDay, 0, 0, 0, 0, loc)
	}
	nextReset := cycleStart.AddDate(0, 1, 0)
	return cycleStart.Format("2006-01-02"), nextReset
}

// fetchHy2TrafficDelta 从 Hysteria2 Traffic Stats API 拉取总 tx/rx 字节数（可选 clear=1 原子清零计数器）。
func fetchHy2TrafficDelta(statsURL, secret string, clear bool) (int64, int64, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(statsURL), "/") + "/traffic"
	if clear {
		endpoint += "?clear=1"
	}

	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("create hy2 stats request failed: %w", err)
	}
	if secret != "" {
		// Hysteria2 trafficStats API 约定使用原始 secret，不加 Bearer 前缀
		req.Header.Set("Authorization", secret)
	}

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, 0, fmt.Errorf("hy2 stats request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, 0, fmt.Errorf("hy2 stats returned HTTP %d", resp.StatusCode)
	}

	var payload map[string]struct {
		Tx int64 `json:"tx"`
		Rx int64 `json:"rx"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return 0, 0, fmt.Errorf("decode hy2 stats JSON failed: %w", err)
	}

	var totalTx, totalRx int64
	for _, entry := range payload {
		if entry.Tx > 0 {
			totalTx += entry.Tx
		}
		if entry.Rx > 0 {
			totalRx += entry.Rx
		}
	}
	return totalTx, totalRx, nil
}

// pollHy2TrafficOnce 拉取一次 Hysteria2 增量流量并持久化累加至当前周期 SQLite 记录。
func pollHy2TrafficOnce(now time.Time) error {
	confLock.RLock()
	statsURL := strings.TrimSpace(conf.Hy2StatsURL)
	secret := conf.Hy2StatsSecret
	name := strings.TrimSpace(conf.Hy2Name)
	resetDay := conf.Hy2ResetDay
	confLock.RUnlock()

	if statsURL == "" {
		return nil
	}
	if name == "" {
		name = "Hysteria2"
	}

	tx, rx, err := fetchHy2TrafficDelta(statsURL, secret, true)
	if err != nil {
		log.Printf("[Hy2Stats] ⚠️ 拉取流量失败 (%s): %v", name, err)
		return err
	}

	cycleKey, _ := computeQuotaCycleKey(now, resetDay)
	return db.Transaction(func(txDB *gorm.DB) error {
		var row LocalQuotaUsage
		err := txDB.Where("name = ? AND cycle_key = ?", name, cycleKey).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			row = LocalQuotaUsage{
				Name:      name,
				CycleKey:  cycleKey,
				TxBytes:   tx,
				RxBytes:   rx,
				UpdatedAt: now,
			}
			return txDB.Create(&row).Error
		}
		if err != nil {
			return err
		}
		if tx == 0 && rx == 0 {
			return nil
		}
		row.TxBytes += tx
		row.RxBytes += rx
		row.UpdatedAt = now
		return txDB.Save(&row).Error
	})
}

// getHy2SafeSubStat 读取当前计费周期的 Hysteria2 累计流量并转换为脱敏 SafeSubStat。
func getHy2SafeSubStat(now time.Time) *SafeSubStat {
	confLock.RLock()
	statsURL := strings.TrimSpace(conf.Hy2StatsURL)
	name := strings.TrimSpace(conf.Hy2Name)
	quotaGB := conf.Hy2MonthlyQuotaGB
	resetDay := conf.Hy2ResetDay
	expire := conf.Hy2Expire
	confLock.RUnlock()

	if statsURL == "" {
		return nil
	}
	if name == "" {
		name = "Hysteria2"
	}
	if resetDay < 1 || resetDay > 28 {
		resetDay = 1
	}

	cycleKey, _ := computeQuotaCycleKey(now, resetDay)
	var row LocalQuotaUsage
	date := now
	if err := db.Where("name = ? AND cycle_key = ?", name, cycleKey).First(&row).Error; err == nil {
		if !row.UpdatedAt.IsZero() {
			date = row.UpdatedAt
		}
	}

	var total int64
	if quotaGB > 0 {
		total = int64(quotaGB * 1024 * 1024 * 1024)
	}
	expireLabel := ""
	if expire == 0 {
		expireLabel = fmt.Sprintf("每月 %d 日重置", resetDay)
	}

	return &SafeSubStat{
		ID:          row.ID,
		Name:        name,
		Used:        row.TxBytes + row.RxBytes,
		Total:       total,
		Expire:      expire,
		ExpireLabel: expireLabel,
		Date:        date,
	}
}

// startHy2StatsPoller 周期性拉取本机 Hysteria2 增量流量并持久化（未配置 StatsURL 时静默跳过）。
func startHy2StatsPoller() {
	_ = pollHy2TrafficOnce(time.Now())
	ticker := time.NewTicker(hy2PollInterval)
	defer ticker.Stop()
	for range ticker.C {
		_ = pollHy2TrafficOnce(time.Now())
	}
}
