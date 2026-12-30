package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupTestDBAndConf(t *testing.T) {
	t.Helper()
	origDB := db
	origSubUrls := conf.SubUrls
	origMainSub := conf.MainSubFile

	dbPath := filepath.Join(t.TempDir(), "test.db")
	testDB, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := testDB.AutoMigrate(&TrafficRecord{}, &SubSnapshot{}, &LocalQuotaUsage{}); err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}

	db = testDB
	confLock.Lock()
	conf.SubUrls = map[string]string{}
	conf.MainSubFile = "PowerByTest"
	confLock.Unlock()

	t.Cleanup(func() {
		if sqlDB, err := testDB.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db = origDB
		confLock.Lock()
		conf.SubUrls = origSubUrls
		conf.MainSubFile = origMainSub
		confLock.Unlock()
	})
}

func TestParseSQLiteTime(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	cases := []struct {
		name  string
		raw   string
		valid bool
		wantY int
		wantM time.Month
		wantD int
	}{
		{"RFC3339", "2026-12-28T11:34:33Z", true, 2026, 12, 28},
		{"SQLite offset", "2026-12-28 19:34:33+08:00", true, 2026, 12, 28},
		{"SQLite frac offset", "2026-12-29 08:01:02.123456+08:00", true, 2026, 12, 29},
		{"SQLite naive", "2026-12-30 01:02:03", true, 2026, 12, 30},
		{"empty", "", false, 0, 0, 0},
		{"invalid", "not-a-timestamp", false, 0, 0, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseSQLiteTime(tc.raw, loc)
			if tc.valid {
				if got.IsZero() {
					t.Fatalf("expected valid time for %q, got zero", tc.raw)
				}
				if got.Year() != tc.wantY || got.Month() != tc.wantM || got.Day() != tc.wantD {
					t.Fatalf("parsed date = %v, want %04d-%02d-%02d", got, tc.wantY, tc.wantM, tc.wantD)
				}
			} else if !got.IsZero() {
				t.Fatalf("expected zero time for %q, got %v", tc.raw, got)
			}
		})
	}
}

func TestFormatSubDisplayName(t *testing.T) {
	cases := []struct {
		key    string
		rawURL string
		want   string
	}{
		{"doggy_nodes.yaml", "https://sub.example.com/a?token=SECRET", "doggy"},
		{"cf_0xav10086_nodes.yaml", "https://cf.example.com/sub", "cf_0xav10086"},
		{"bemly-nodes.yml", "https://bemly.example.com/sub", "bemly"},
		{"", "https://www.airport.example.com/api/v1?token=SECRET", "airport.example.com"},
		{"", "not-a-valid-url://", "Proxy Provider"},
	}

	for _, tc := range cases {
		got := formatSubDisplayName(tc.key, tc.rawURL)
		if got != tc.want {
			t.Fatalf("formatSubDisplayName(%q, %q) = %q, want %q", tc.key, tc.rawURL, got, tc.want)
		}
	}
}

func TestHandleGetStats_LifecycleAndRedaction(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupTestDBAndConf(t)

	now := time.Now()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	yesterday := todayStart.Add(-12 * time.Hour)
	twoDaysAgo := todayStart.Add(-36 * time.Hour)

	secretSubURL := "https://sub.example.com/path?token=SECRET_TOKEN_123"
	confLock.Lock()
	conf.SubUrls = map[string]string{
		"doggy_nodes.yaml": secretSubURL,
	}
	confLock.Unlock()

	if err := db.Create(&SubSnapshot{
		Date:   now,
		SubUrl: secretSubURL,
		Used:   1024,
		Total:  4096,
		Expire: now.Add(30 * 24 * time.Hour).Unix(),
	}).Error; err != nil {
		t.Fatal(err)
	}

	records := []TrafficRecord{
		// Online device across 3 distinct local days
		{Timestamp: twoDaysAgo, DeviceID: "xiaomi_mix_fold_3", NodeName: "Japan", UpDelta: 100, DownDelta: 200, IsProxy: true, ActiveConns: 2},
		{Timestamp: yesterday, DeviceID: "xiaomi_mix_fold_3", NodeName: "Japan", UpDelta: 150, DownDelta: 250, IsProxy: true, ActiveConns: 4},
		{Timestamp: now.Add(-15 * time.Second), DeviceID: "xiaomi_mix_fold_3", NodeName: "Japan", UpDelta: 200, DownDelta: 400, IsProxy: true, ActiveConns: 12},
		// Offline device across 2 distinct local days (last seen 2h ago)
		{Timestamp: yesterday, DeviceID: "my-pc", NodeName: "DIRECT", UpDelta: 50, DownDelta: 100, IsProxy: false, ActiveConns: 3},
		{Timestamp: now.Add(-2 * time.Hour), DeviceID: "my-pc", NodeName: "DIRECT", UpDelta: 80, DownDelta: 160, IsProxy: false, ActiveConns: 9},
	}
	if err := db.Create(&records).Error; err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	r.GET("/api/stats", handleGetStats)
	req := httptest.NewRequest(http.MethodGet, "/api/stats", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	rawBody := w.Body.String()
	for _, forbidden := range []string{"SECRET_TOKEN_123", "sub.example.com", "SubUrl"} {
		if strings.Contains(rawBody, forbidden) {
			t.Fatalf("response leaked %q: %s", forbidden, rawBody)
		}
	}

	var resp struct {
		SubStats []struct {
			Name  string `json:"name"`
			Used  int64  `json:"used"`
			Total int64  `json:"total"`
		} `json:"sub_stats"`
		DeviceStats []struct {
			DeviceName  string `json:"device_name"`
			IsOnline    bool   `json:"is_online"`
			ActiveDays  int    `json:"active_days"`
			FirstSeen   int64  `json:"first_seen"`
			LastSeen    int64  `json:"last_seen"`
			Uptime      int64  `json:"uptime"`
			ActiveConns int    `json:"active_connections"`
		} `json:"device_stats"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}

	if len(resp.SubStats) != 1 || resp.SubStats[0].Name != "doggy" || resp.SubStats[0].Used != 1024 {
		t.Fatalf("unexpected sub_stats: %+v", resp.SubStats)
	}

	byDev := make(map[string]int)
	for i, d := range resp.DeviceStats {
		byDev[d.DeviceName] = i
	}
	phoneIdx, ok := byDev["xiaomi_mix_fold_3"]
	if !ok {
		t.Fatalf("missing xiaomi_mix_fold_3 in %+v", resp.DeviceStats)
	}
	phone := resp.DeviceStats[phoneIdx]
	if !phone.IsOnline || phone.ActiveDays != 3 || phone.LastSeen <= 0 || phone.FirstSeen <= 0 || phone.ActiveConns != 12 {
		t.Fatalf("unexpected phone stats: %+v", phone)
	}
	if phone.Uptime <= 0 || phone.Uptime >= 86400*10 {
		t.Fatalf("unexpected phone uptime: %d", phone.Uptime)
	}

	pcIdx, ok := byDev["my-pc"]
	if !ok {
		t.Fatalf("missing my-pc in %+v", resp.DeviceStats)
	}
	pc := resp.DeviceStats[pcIdx]
	if pc.IsOnline || pc.ActiveDays != 2 || pc.LastSeen <= 0 || pc.ActiveConns != 0 {
		t.Fatalf("unexpected pc stats: %+v", pc)
	}
}

func TestHandleGetHistory_DeviceFilter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupTestDBAndConf(t)

	now := time.Now()
	records := []TrafficRecord{
		{Timestamp: now.Add(-5 * time.Minute), DeviceID: "dev-a", NodeName: "Japan", UpDelta: 100, DownDelta: 500, IsProxy: true},
		{Timestamp: now.Add(-5 * time.Minute), DeviceID: "dev-b", NodeName: "Japan", UpDelta: 300, DownDelta: 900, IsProxy: true},
	}
	if err := db.Create(&records).Error; err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	r.GET("/api/history", handleGetHistory)

	sumDown := func(urlPath string) (string, int64) {
		req := httptest.NewRequest(http.MethodGet, urlPath, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s status = %d", urlPath, w.Code)
		}
		var resp struct {
			Device string         `json:"device"`
			Points []HistoryPoint `json:"points"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		var total int64
		for _, p := range resp.Points {
			total += p.TotalDown
		}
		return resp.Device, total
	}

	if dev, total := sumDown("/api/history?range=1h"); dev != "" || total != 1400 {
		t.Fatalf("all devices: got (dev=%q, total=%d), want (\"\", 1400)", dev, total)
	}
	if dev, total := sumDown("/api/history?range=1h&device=dev-a"); dev != "dev-a" || total != 500 {
		t.Fatalf("dev-a filter: got (dev=%q, total=%d), want (\"dev-a\", 500)", dev, total)
	}
}
