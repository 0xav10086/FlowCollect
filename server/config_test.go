package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestLoadConfigWithDashboardSection(t *testing.T) {
	dir := t.TempDir()
	tmpINI := filepath.Join(dir, "ServerSetting.ini")
	content := `[server]
ListenPort = :8686
ServerToken = test-api-token
DBPath = ./data/traffic.db
SubUrls = ["a.yaml"]="https://example.com/a.yaml",
          ["b.yaml"]="https://example.com/b.yaml"
SubUrls_Update_Time = 3600
RuleSet_Update_Time = 7200

[dashboard]
Username = dash-admin
Password = dash-secret

[smtp]
SMTPHost = smtp.qq.com
SMTPPort = 587
EmailUser = user@qq.com
EmailPass = authcode
EmailTo = user@qq.com
`
	if err := os.WriteFile(tmpINI, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	oldPath := iniPath
	oldConf := conf
	iniPath = tmpINI
	t.Cleanup(func() {
		iniPath = oldPath
		conf = oldConf
	})

	if err := loadConfig(); err != nil {
		t.Fatalf("loadConfig() failed: %v", err)
	}

	if conf.DashUser != "dash-admin" || conf.DashPass != "dash-secret" {
		t.Fatalf("dashboard creds = (%q, %q), want (dash-admin, dash-secret)", conf.DashUser, conf.DashPass)
	}
	if len(conf.SubUrls) != 2 {
		t.Fatalf("len(SubUrls) = %d, want 2", len(conf.SubUrls))
	}
	if conf.SubUrlsUpdateTime != 3600 || conf.RuleSetUpdateTime != 7200 {
		t.Fatalf("intervals = (%d, %d), want (3600, 7200)", conf.SubUrlsUpdateTime, conf.RuleSetUpdateTime)
	}
	if conf.EmailUser != "user@qq.com" || conf.EmailTo != "user@qq.com" {
		t.Fatalf("smtp emails = (%q, %q), want (user@qq.com, user@qq.com)", conf.EmailUser, conf.EmailTo)
	}
}

func TestLoadConfigWithHysteria2Section(t *testing.T) {
	dir := t.TempDir()
	tmpINI := filepath.Join(dir, "ServerSetting.ini")
	content := `[server]
ListenPort = 127.0.0.1:8686
ServerToken = test-token

[hysteria2]
Name = ECS-JP-Hy2
StatsURL = http://127.0.0.1:9999
StatsSecret = secret-123
MonthlyQuotaGB = 200
ResetDay = 1
Expire = 0
`
	if err := os.WriteFile(tmpINI, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	oldPath, oldConf := iniPath, conf
	iniPath = tmpINI
	t.Cleanup(func() { iniPath = oldPath; conf = oldConf })

	if err := loadConfig(); err != nil {
		t.Fatalf("loadConfig() failed: %v", err)
	}
	if conf.Hy2Name != "ECS-JP-Hy2" || conf.Hy2StatsURL != "http://127.0.0.1:9999" || conf.Hy2StatsSecret != "secret-123" {
		t.Fatalf("unexpected hy2 config: %+v", conf)
	}
	if conf.Hy2MonthlyQuotaGB != 200 || conf.Hy2ResetDay != 1 || conf.Hy2Expire != 0 {
		t.Fatalf("unexpected hy2 quota config: gb=%v day=%d exp=%d", conf.Hy2MonthlyQuotaGB, conf.Hy2ResetDay, conf.Hy2Expire)
	}
}

func TestHandleAuthDashboardAndFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldConf := conf
	t.Cleanup(func() {
		conf = oldConf
	})

	callAuth := func(user, pass string) (int, map[string]string) {
		body, _ := json.Marshal(map[string]string{"username": user, "password": pass})
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/auth", bytes.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		handleAuth(c)
		var resp map[string]string
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		return w.Code, resp
	}

	t.Run("使用独立 [dashboard] 账号密码登录并返回 ServerToken", func(t *testing.T) {
		conf = ServerConfig{
			ServerToken: "api-token-123",
			EmailUser:   "smtp@qq.com",
			DashUser:    "admin",
			DashPass:    "custom-pass",
		}

		code, resp := callAuth("admin", "custom-pass")
		if code != http.StatusOK || resp["token"] != "api-token-123" {
			t.Fatalf("got (%d, %v), want (200, token=api-token-123)", code, resp)
		}

		code, _ = callAuth("admin", "api-token-123")
		if code != http.StatusUnauthorized {
			t.Fatalf("wrong password got %d, want 401", code)
		}
	})

	t.Run("[dashboard] 留空时回退 EmailUser 与 ServerToken", func(t *testing.T) {
		conf = ServerConfig{
			ServerToken: "api-token-456",
			EmailUser:   "owner@qq.com",
			DashUser:    "",
			DashPass:    "",
		}

		code, resp := callAuth("owner@qq.com", "api-token-456")
		if code != http.StatusOK || resp["token"] != "api-token-456" {
			t.Fatalf("got (%d, %v), want (200, token=api-token-456)", code, resp)
		}
	})
}
