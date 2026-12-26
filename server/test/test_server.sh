#!/usr/bin/env bash
# FlowCollect 服务端本地测试脚本
# 用法:
#   ./test_server.sh                             # 自动从 ../configs/ServerSetting.ini 读取端口和 Token
#   ./test_server.sh http://host:port [token]    # 手动指定地址（可选指定 Token，或使用 FLOW_SERVER_TOKEN 环境变量）
#
# 前提: 需要 curl；先启动服务端 (默认端口 :8686)

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
INI_FILE="${FLOW_INI_FILE:-${SCRIPT_DIR}/../configs/ServerSetting.ini}"

strip_quotes() {
    local v="$1"
    # 去除首尾空白
    v="$(printf '%s' "$v" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')"
    # 去除成对的单引号或双引号
    if [[ "$v" == \"*\" && ${#v} -ge 2 ]]; then
        v="${v:1:${#v}-2}"
    elif [[ "$v" == \'*\' && ${#v} -ge 2 ]]; then
        v="${v:1:${#v}-2}"
    fi
    printf '%s' "$v"
}

parse_ini_key() {
    local key="$1"
    local line
    line="$(grep -E "^[[:space:]]*${key}[[:space:]]*=" "$INI_FILE" | head -n 1 || true)"
    if [ -z "$line" ]; then
        return 0
    fi
    strip_quotes "${line#*=}"
}

# 解析 BASE_URL
if [ -z "${1:-}" ]; then
    if [ ! -f "$INI_FILE" ]; then
        echo "❌ 找不到配置文件: $INI_FILE"
        exit 1
    fi
    PORT="$(parse_ini_key "ListenPort")"
    if [ -z "$PORT" ]; then
        echo "❌ 无法从 $INI_FILE 解析 ListenPort"
        exit 1
    fi
    # PORT 形如 ":8686" 或 "8686"，构造完整 URL
    if [[ "$PORT" != :* ]]; then
        PORT=":${PORT}"
    fi
    BASE_URL="http://localhost${PORT}"
else
    BASE_URL="${1}"
fi

# 解析 TOKEN（优先级: 第 2 参数 > 环境变量 FLOW_SERVER_TOKEN > INI ServerToken）
# 安全约束：绝不在输出日志中打印明文 Token
TOKEN="${2:-${FLOW_SERVER_TOKEN:-}}"
if [ -z "$TOKEN" ] && [ -f "$INI_FILE" ]; then
    TOKEN="$(parse_ini_key "ServerToken")"
fi
if [ -z "$TOKEN" ]; then
    echo "❌ 无法获取 ServerToken（请通过第 2 参数、FLOW_SERVER_TOKEN 或 $INI_FILE 提供）"
    exit 1
fi

PASS=0
FAIL=0

check() {
    local desc="$1"
    local expected="$2"
    local actual="$3"

    if [[ "$actual" == *"$expected"* ]]; then
        echo "  ✅ PASS: $desc"
        PASS=$((PASS + 1))
    else
        echo "  ❌ FAIL: $desc"
        echo "    期望包含: $expected"
        echo "    实际响应前5行: $(echo "$actual" | head -5)"
        FAIL=$((FAIL + 1))
    fi
}

echo "=========================================="
echo " FlowCollect 服务端测试"
echo " 目标: $BASE_URL"
echo " 配置: $INI_FILE"
echo " Token: [已加载，已隐藏]"
echo "=========================================="
echo ""

# ─────────────────────────────────────────
# Test 1: GET /sub?token=... — 动态订阅分发
# ─────────────────────────────────────────
echo "[Test 1] GET /sub (带 token) — 动态订阅分发"
RESPONSE=$(curl -s -w "\n%{http_code}" --get --data-urlencode "token=${TOKEN}" "$BASE_URL/sub" 2>&1) || true
HTTP_CODE=$(echo "$RESPONSE" | tail -1)
BODY=$(echo "$RESPONSE" | sed '$d')

check "HTTP 状态码为 200" "200" "$HTTP_CODE"
check "响应包含 Clash 基础配置 (port)" "port:" "$BODY"
check "响应包含 proxies 段" "proxies:" "$BODY"
check "响应包含 proxy-groups 段" "proxy-groups:" "$BODY"
check "响应包含 rules 段" "rules:" "$BODY"
check "响应包含 DNS 配置" "dns:" "$BODY"
check "响应包含 mixed-port" "mixed-port:" "$BODY"
echo ""

# ─────────────────────────────────────────
# Test 2: GET /sub?device=test-device&token=... — 带设备参数
# ─────────────────────────────────────────
echo "[Test 2] GET /sub?device=test-device (带 token) — 带设备参数"
RESPONSE=$(curl -s -w "\n%{http_code}" --get --data-urlencode "device=test-device" --data-urlencode "token=${TOKEN}" "$BASE_URL/sub" 2>&1) || true
HTTP_CODE=$(echo "$RESPONSE" | tail -1)
BODY=$(echo "$RESPONSE" | sed '$d')

check "HTTP 状态码为 200" "200" "$HTTP_CODE"
check "响应包含 FlowCollect 标识注释" "FlowCollect Dynamic Subscription" "$BODY"
echo ""

# ─────────────────────────────────────────
# Test 3: OPTIONS /api/stats — CORS 预检请求
# ─────────────────────────────────────────
echo "[Test 3] OPTIONS /api/stats — CORS 预检请求"
RESPONSE=$(curl -s -D - -o /dev/null -X OPTIONS \
    -H "Origin: https://dash.example.com" \
    -H "Access-Control-Request-Method: GET" \
    -H "Access-Control-Request-Headers: Authorization, Upgrade, Sec-WebSocket-Key" \
    "$BASE_URL/api/stats" 2>&1) || true

check "包含 Access-Control-Allow-Origin 头" "Access-Control-Allow-Origin:" "$RESPONSE"
check "包含 Upgrade 头放行" "Upgrade" "$RESPONSE"
check "包含 Sec-WebSocket-Key 头放行" "Sec-WebSocket-Key" "$RESPONSE"
check "包含 CF-Connecting-IP 头放行" "CF-Connecting-IP" "$RESPONSE"
check "HTTP 状态码为 204" "204" "$RESPONSE"
echo ""

# ─────────────────────────────────────────
# Test 4: GET /sub Content-Type 验证
# ─────────────────────────────────────────
echo "[Test 4] GET /sub (带 token) Content-Type 验证"
CONTENT_TYPE=$(curl -s -o /dev/null -D - --get --data-urlencode "token=${TOKEN}" "$BASE_URL/sub" 2>&1 | grep -i "content-type" || true)

check "Content-Type 为 text/yaml" "text/yaml" "$CONTENT_TYPE"
echo ""

# ─────────────────────────────────────────
# Test 5: GET /sub (无 token) 鉴权拦截验证
# ─────────────────────────────────────────
echo "[Test 5] GET /sub (无 token) — 鉴权拦截验证"
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" "$BASE_URL/sub" 2>&1) || true

check "HTTP 状态码为 401" "401" "$HTTP_CODE"
echo ""

# ─────────────────────────────────────────
# Test 6: GET /health 健康检查验证
# ─────────────────────────────────────────
echo "[Test 6] GET /health — 健康检查验证"
RESPONSE=$(curl -s -w "\n%{http_code}" "$BASE_URL/health" 2>&1) || true
HTTP_CODE=$(echo "$RESPONSE" | tail -1)
BODY=$(echo "$RESPONSE" | sed '$d')

check "HTTP 状态码为 200" "200" "$HTTP_CODE"
check "响应包含 status:ok" '"status":"ok"' "$BODY"
echo ""

# ─────────────────────────────────────────
# 结果汇总
# ─────────────────────────────────────────
echo "=========================================="
echo " 测试结果: ✅ $PASS passed, ❌ $FAIL failed"
echo "=========================================="

if [ "$FAIL" -gt 0 ]; then
    exit 1
fi
