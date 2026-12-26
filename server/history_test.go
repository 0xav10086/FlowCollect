package main

import (
	"testing"
	"time"
)

func TestAggregateHistoryBuckets(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 35, 0, 0, time.UTC)

	t.Run("1h 窗口返回 30 个 2 分钟桶并正确区分代理与直连", func(t *testing.T) {
		records := []TrafficRecord{
			// 窗口内最新桶 (10:34 - 10:36)
			{Timestamp: time.Date(2026, 12, 25, 10, 34, 30, 0, time.UTC), IsProxy: true, UpDelta: 100, DownDelta: 500},
			{Timestamp: time.Date(2026, 12, 25, 10, 35, 0, 0, time.UTC), IsProxy: false, UpDelta: 50, DownDelta: 200},
			// 窗口前一条 (9:00) 应被忽略
			{Timestamp: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC), IsProxy: true, UpDelta: 9999, DownDelta: 9999},
		}

		norm, bucketSec, pts := aggregateHistoryBuckets(records, now, "1h")
		if norm != "1h" || bucketSec != 120 || len(pts) != 30 {
			t.Fatalf("got (norm=%q, bucketSec=%d, len=%d), want (1h, 120, 30)", norm, bucketSec, len(pts))
		}
		last := pts[len(pts)-1]
		if last.ProxyUp != 100 || last.ProxyDown != 500 || last.DirectUp != 50 || last.DirectDown != 200 {
			t.Fatalf("last bucket unexpected: %+v", last)
		}
		if last.TotalUp != 150 || last.TotalDown != 700 {
			t.Fatalf("last bucket totals unexpected: %+v", last)
		}
		// 其余空桶补 0
		if pts[0].TotalUp != 0 || pts[0].TotalDown != 0 {
			t.Fatalf("empty bucket should be zero, got %+v", pts[0])
		}
	})

	t.Run("24h 窗口返回 24 个 1 小时桶", func(t *testing.T) {
		records := []TrafficRecord{
			{Timestamp: time.Date(2026, 12, 25, 10, 10, 0, 0, time.UTC), IsProxy: true, UpDelta: 10, DownDelta: 20},
		}
		norm, bucketSec, pts := aggregateHistoryBuckets(records, now, "24h")
		if norm != "24h" || bucketSec != 3600 || len(pts) != 24 {
			t.Fatalf("got (norm=%q, bucketSec=%d, len=%d), want (24h, 3600, 24)", norm, bucketSec, len(pts))
		}
		if pts[23].ProxyDown != 20 {
			t.Fatalf("last hour bucket ProxyDown = %d, want 20", pts[23].ProxyDown)
		}
	})

	t.Run("7d 窗口返回 28 个 6 小时桶", func(t *testing.T) {
		norm, bucketSec, pts := aggregateHistoryBuckets(nil, now, "7d")
		if norm != "7d" || bucketSec != 21600 || len(pts) != 28 {
			t.Fatalf("got (norm=%q, bucketSec=%d, len=%d), want (7d, 21600, 28)", norm, bucketSec, len(pts))
		}
	})

	t.Run("非法 range 回落到 24h", func(t *testing.T) {
		norm, bucketSec, pts := aggregateHistoryBuckets(nil, now, "invalid")
		if norm != "24h" || bucketSec != 3600 || len(pts) != 24 {
			t.Fatalf("got (norm=%q, bucketSec=%d, len=%d), want (24h, 3600, 24)", norm, bucketSec, len(pts))
		}
	})
}
