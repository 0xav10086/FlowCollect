package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestComputeQuotaCycleKey(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	cases := []struct {
		name      string
		now       time.Time
		resetDay  int
		wantKey   string
		wantReset string
	}{
		{"day1 normal", time.Date(2026, 12, 31, 6, 0, 0, 0, loc), 1, "2026-12-01", "2027-01-01"},
		{"mid before reset", time.Date(2026, 12, 10, 8, 0, 0, 0, loc), 15, "2026-11-15", "2026-12-15"},
		{"mid on reset", time.Date(2026, 12, 15, 0, 0, 0, 0, loc), 15, "2026-12-15", "2027-01-15"},
		{"year boundary", time.Date(2027, 1, 5, 12, 0, 0, 0, loc), 20, "2026-12-20", "2027-01-20"},
		{"invalid clamp", time.Date(2026, 5, 10, 0, 0, 0, 0, loc), 99, "2026-05-01", "2026-06-01"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotKey, gotReset := computeQuotaCycleKey(tc.now, tc.resetDay)
			if gotKey != tc.wantKey || gotReset.Format("2006-01-02") != tc.wantReset {
				t.Fatalf("got (%q, %s), want (%q, %s)", gotKey, gotReset.Format("2006-01-02"), tc.wantKey, tc.wantReset)
			}
		})
	}
}

func TestPollHy2TrafficOnceAndStats(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupTestDBAndConf(t)

	origName := conf.Hy2Name
	origURL := conf.Hy2StatsURL
	origSecret := conf.Hy2StatsSecret
	origQuota := conf.Hy2MonthlyQuotaGB
	origReset := conf.Hy2ResetDay
	origExpire := conf.Hy2Expire
	t.Cleanup(func() {
		confLock.Lock()
		conf.Hy2Name = origName
		conf.Hy2StatsURL = origURL
		conf.Hy2StatsSecret = origSecret
		conf.Hy2MonthlyQuotaGB = origQuota
		conf.Hy2ResetDay = origReset
		conf.Hy2Expire = origExpire
		confLock.Unlock()
	})

	const secret = "HY2_STATS_SECRET_TEST_123"
	var mu sync.Mutex
	pollIdx := 0
	deltas := []map[string]map[string]int64{
		{"default": {"tx": 1000, "rx": 2500}},
		{"default": {"tx": 500, "rx": 1000}, "guest": {"tx": 100, "rx": 200}},
		{"default": {"tx": 300, "rx": 700}},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/traffic" || r.URL.Query().Get("clear") != "1" {
			t.Errorf("unexpected path/query: %s", r.URL.String())
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Header.Get("Authorization") != secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		idx := pollIdx
		pollIdx++
		mu.Unlock()
		if idx >= len(deltas) {
			_ = json.NewEncoder(w).Encode(map[string]any{})
			return
		}
		_ = json.NewEncoder(w).Encode(deltas[idx])
	}))
	defer srv.Close()

	confLock.Lock()
	conf.Hy2Name = "ECS-JP-Hy2"
	conf.Hy2StatsURL = srv.URL
	conf.Hy2StatsSecret = secret
	conf.Hy2MonthlyQuotaGB = 200
	conf.Hy2ResetDay = 1
	conf.Hy2Expire = 0
	confLock.Unlock()

	loc := time.FixedZone("CST", 8*3600)
	decNow := time.Date(2026, 12, 31, 6, 0, 0, 0, loc)
	if err := pollHy2TrafficOnce(decNow); err != nil {
		t.Fatalf("first poll failed: %v", err)
	}
	if err := pollHy2TrafficOnce(decNow.Add(30 * time.Second)); err != nil {
		t.Fatalf("second poll failed: %v", err)
	}
	// Rollover into next month creates a new cycle row
	janNow := time.Date(2027, 1, 1, 0, 0, 30, 0, loc)
	if err := pollHy2TrafficOnce(janNow); err != nil {
		t.Fatalf("rollover poll failed: %v", err)
	}

	decStat := getHy2SafeSubStat(decNow)
	if decStat == nil || decStat.Used != 5300 || decStat.Total != 200*1024*1024*1024 || decStat.ExpireLabel != "每月 1 日重置" {
		t.Fatalf("unexpected Dec stat: %+v", decStat)
	}
	janStat := getHy2SafeSubStat(janNow)
	if janStat == nil || janStat.Used != 1000 {
		t.Fatalf("unexpected Jan rollover stat: %+v", janStat)
	}

	// Verify /api/stats exposes ECS-JP-Hy2 cleanly and never leaks secret
	r := gin.New()
	r.GET("/api/stats", handleGetStats)
	req := httptest.NewRequest(http.MethodGet, "/api/stats", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if strings.Contains(w.Body.String(), secret) || strings.Contains(w.Body.String(), srv.URL) {
		t.Fatalf("API response leaked Hy2 secret or URL: %s", w.Body.String())
	}
	var resp struct {
		SubStats []SafeSubStat `json:"sub_stats"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range resp.SubStats {
		if s.Name == "ECS-JP-Hy2" && s.Total == 200*1024*1024*1024 && s.ExpireLabel == "每月 1 日重置" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing ECS-JP-Hy2 in sub_stats: %+v", resp.SubStats)
	}
}
