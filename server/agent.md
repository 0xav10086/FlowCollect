# FlowCollect 服务端子系统法典

> **Agent 读取指令**：接管服务端相关任务前，必须先阅读本文件。
> 本文档定义了 Go 服务端的架构目标、工作区目录规范、Gin 框架配置及安全策略。

## 1. 服务端架构总览

服务端以 **工作区目录** 形式部署，Go 后端承担以下核心职责：

1. **动态订阅分发枢纽**：读取 `templates/` 目录下的节点配置模板和 `RuleSet/` 规则集，通过 `/sub` 路由为客户端动态计算并下发 Clash 订阅配置。
2. **模板文件原始分发**：通过 `/templates/*filepath` 路由供 proxy-providers / rule-providers 拉取原始 YAML 文件。
3. **流量审计 API**：提供 REST API 和 WebSocket 端点，接收 Sidecar 上报的流量数据，存储至 SQLite，并向前端仪表盘实时推送。
4. **外部健康检查**：可选功能，每 5 分钟检查配置的外部 URL 可达性，仅报告状态（不自动重启容器）。
5. **配置热更新**：通过 fsnotify 监听 INI 配置文件和 CSV 规则清单的变化，自动重载配置或重新编译规则集。

### 1.1 架构目标

| 目标 | 说明 | 状态 |
|------|------|------|
| 动态订阅分发 | 读取 `templates/*.yaml` + `templates/RuleSet/` + `templates/*.csv`，通过 `/sub` 路由生成个性化订阅链接 | `[x]` |
| 模板文件原始分发 | 通过 `/templates/*filepath` 供 proxy-providers / rule-providers 与分设备订阅（`templates/devices/<device>.yaml`）拉取原始 YAML | `[x]` |
| 流量审计 API | REST + WebSocket 接收 Sidecar 上报数据，提供 `/api/history` 历史趋势与 `/health` 探活 | `[x]` |
| 仪表盘独立鉴权 | `ServerSetting.ini` 支持 `[dashboard]` 段（`Username` / `Password`，留空分别回退 `EmailUser` / `ServerToken`） | `[x]` |
| SQLite 持久化 | 流量数据本地存储（WAL 模式） | `[x]` |
| CORS + WebSocket 放行 | 允许跨域升级请求，放行 Cloudflare 特有头部 | `[x]` |
| TrustedPlatform 真实 IP | 适配 Cloudflare 隧道部署 | `[x]` |
| 动态配置覆盖 | `ReadMainSubConfig=true` 时，启动阶段从主订阅 YAML 提取 `mixed-port`/`port` 和 `secret`，覆盖 INI 的 `ListenPort`/`ServerToken` | `[x]` |
| 外部健康检查 | 每 5 分钟检查配置的外部 URL，仅报告状态（留空则禁用） | `[x]` |
| CSV 变更自动重编 | 监听 `86_rule_set_collect.csv` 变化，2 秒防抖后自动重新编译所有规则集 | `[x]` |
| INI 配置热更新 | 监听 `ServerSetting.ini` 变化，自动重载配置到内存 | `[x]` |
| 订阅启动时更新 | 服务启动后立即执行一次 `updateSubscriptionData()`，避免等待凌晨 cron | `[x]` |
| CSV 启动诊断 | 启动时输出 CSV 文件信息（大小、修改时间、有效规则数）和 RuleSet 文件列表 | `[x]` |

---

## 2. 工作区目录规范

服务端采用分层目录结构，将源码、配置、运行时数据和测试完全隔离：

```
server/
├── main.go                      # 入口：ensureDirs()、setupLogging()、Gin 引擎初始化、路由注册、cron 调度
├── config.go                    # 配置管理：加载/监听 ServerSetting.ini（含 [dashboard]），支持热更新
├── docker.go                    # 通用 URL 可达性检查工具（HealthCheck，留空则禁用）
├── handlers.go                  # REST API 处理：/api/auth、/api/stats、/api/history、/api/devices、/report
├── sub_handler.go               # 订阅分发：读取 templates/ 动态生成 Clash 配置；/templates/*filepath 原始分发
├── websocket.go                 # WebSocket 端点：/ws 实时流量上报接收（Bearer Header 鉴权）
├── service.go                   # 业务逻辑：订阅抓取、日报生成、邮件发送
├── yaml_config.go               # 模板与规则编译：下载订阅源、解析 CSV、编译 RuleSet；watchCSV 热更新；ExtractConfigFromMainSub
├── db.go                        # 数据库：SQLite 模型定义与初始化（WAL 模式）
├── fake_api.go                  # 仿真数据：/api/fake/stats 随机流量生成器
├── utils.go                     # 工具函数：流量格式化（formatNetworkBytes、formatBytes）
├── Dockerfile                   # 多阶段构建镜像（支持 ARG VERSION）
├── docker-compose.yml           # Compose 编排模板
├── config_test.go               # 配置加载与 [dashboard] 回退单元测试
├── device_sync.go               # 母模板→分设备 YAML 深度合并与 fsnotify 热同步
├── device_sync_test.go          # 分设备同步、幂等性与路径安全单元测试
├── history_test.go              # /api/history 聚合查询单元测试
├── private_rules.go             # 私人规则 CSV 表解析与分地区无损热同步
├── private_rules_test.go        # 私人规则解析、去重、保留 AUTO 段与幂等性单元测试
├── yaml_config_test.go          # 规则集编译与 YAML 处理单元测试
├── email_test.go                # 邮件告警测试（//go:build test）
├── go.mod / go.sum              # Go 依赖管理
│
├── configs/                     # 配置文件（*.ini 被 .gitignore 忽略）
│   ├── ServerSetting.ini        #   运行时配置（端口、Token、[dashboard]、[smtp]、订阅链接、HealthCheckURL 等）
│   └── ServerSetting.ini.example#   配置模板（提交到仓库供参考）
│
├── templates/                   # 订阅模板与规则集（/sub 与 /templates/* 路由读取此目录）
│   ├── 86_rule_set_collect.csv  #   外部规则集清单（target → URL 映射，修改后自动重编规则集）
│   ├── 86_private_rules.csv     #   私人规则表（TargetGroup,RuleType,Pattern,Option,Comment，秒级热同步至 RuleSet 顶部）
│   ├── *_nodes.yaml             #   节点模板文件（被 /sub 的 *.yaml glob 合并读取）
│   ├── devices/                 #   分设备主配置（不参与 /sub *.yaml glob，避免被误认为节点模板）
│   │   ├── devices.yaml         #     母模板同步清单（master / profiles / devices / overrides）
│   │   └── <device_id>.yaml     #     自动生成（如 windows_11.yaml、arch_linux.yaml、xiaomi_mix_fold_3.yaml、oneplus_ace_5_pro.yaml）
│   └── RuleSet/                 #   编译后的 Clash 规则集文件
│       ├── 86BemlyRules.yaml    #     bemly 策略组规则
│       ├── 86DirectRules.yaml   #     直连策略组规则
│       ├── 86HKRules.yaml       #     香港节点策略组规则
│       ├── 86JPRules.yaml       #     日本节点策略组规则
│       ├── 86USRules.yaml       #     美国节点策略组规则
│       ├── 86SwitchRules.yaml   #     切换策略组规则
│       └── 86RejectRules.yaml   #     拦截策略组规则
│
├── data/                        # 运行时数据（全部 Git 忽略，仅保留 .gitkeep）
│   ├── *.db                     #   SQLite 数据库文件
│   ├── *.db-shm / *.db-wal      #   WAL 模式共享内存文件
│   └── .gitkeep
│
├── logs/                        # 运行时日志（Git 忽略，仅保留 .gitkeep）
│   ├── server.log               #   服务端运行日志（同时输出到控制台和文件）
│   └── .gitkeep
│
├── test/                        # 测试脚本
│   └── test_server.sh           #   集成测试：自动读取 configs/ 中的端口，curl 验证 /sub + CORS
│
└── agent.md                     # 本文件：服务端子系统法典（AI Agent 必读）
```

**路径引用关系**：

| 代码中的常量/变量 | 实际指向 | 用途 |
|-------------------|----------|------|
| `iniPath` | `./configs/ServerSetting.ini` | 配置文件加载与热更新监听 |
| `TemplatesDir` | `./templates` | /sub 和 /templates/* 路由读取节点模板 |
| `RuleDir` | `./templates/RuleSet` | 规则集存放目录 |
| `CSVFile` | `./templates/86_rule_set_collect.csv` | 规则编译与 /sub 路由读取；watchCSV 热更新 |
| `conf.DBPath` | `./data/traffic.db`（默认值） | SQLite 数据库路径 |
| `conf.MainSubFile` | `./templates/{MainSubFile}` | `ReadMainSubConfig` 启用时，动态提取端口和 Token 的 YAML 源文件 |
| `conf.ListenPort` | `:7886`（默认值） | Gin HTTP 监听端口 |
| `conf.ServerToken` | `YourSecretToken`（默认值） | Bearer Token 鉴权密钥 |
| `conf.HealthCheckURL` | 运行时配置 | 外部健康检查 URL（空=禁用） |
| `conf.SubUrls` | INI 中的 SubUrls 段 | 订阅源映射（文件名→URL），`loadConfig()` 后立即生效 |
| 日志文件 | `./logs/server.log` | 运行日志输出（`setupLogging()` 同时输出到 stdout 和文件） |

**启动时自动创建**：`main.go` 中的 `ensureDirs()` 在任何业务逻辑之前自动创建 `data/`、`logs/`、`configs/`、`templates/` 目录，确保新环境部署不会因目录缺失而 panic。

### 2.1 部署模式

服务端支持 **Docker 镜像** 与 **二进制压缩包** 双轨分发：

| 模式 | 分发方式 | 资源注入方式 | 适用场景 |
|------|----------|-------------|----------|
| **Docker** | `ghcr.io/0xav10086/flow-collect-server:latest` | 全部通过 Volume 挂载（`configs/`、`templates/`、`data/`、`logs/`） | 云原生环境、CI/CD 流水线 |
| **二进制** | Release `.tgz` 压缩包 | 文件直接置于工作目录 | NAS、嵌入式设备、无 Docker 环境 |

**Docker 模式要点**：
- 镜像内仅包含编译好的二进制（`/app/flow_server`），不含任何源码、配置或数据文件。
- 四个运行时目录（`configs/`、`templates/`、`data/`、`logs/`）必须从宿主机 Volume 注入。
- 容器默认以 `appuser`（UID 1000）运行，宿主机挂载目录需确保可读写权限。
- 时区通过 `-e TZ=Asia/Shanghai` 环境变量注入（镜像已内置 `tzdata`）。
- 内置 `HEALTHCHECK` 指令，探测 `GET /health` 端点（间隔 30s，超时 5s，重试 3 次）。
- 推荐使用 `docker-compose.yml` 编排部署（见 `server/docker-compose.yml`）。

### 2.2 发布流程

服务端通过 GitHub Actions CI 构建并推送 Docker 镜像，**不需要本地 `go build`**。

**触发方式**：推送 tag `v*`（如 `v1.1.1`）到 GitHub 仓库，自动触发 CI。

**CI 流程**：
1. 编译服务端 Linux 二进制 + 构建前端静态资源 → 打包 `flow_collect.tgz`
2. 编译全平台 Sidecar 客户端二进制
3. 创建 GitHub Release 并上传所有构建产物
4. 构建 Docker 镜像并推送到 GHCR

**镜像地址**：`ghcr.io/0xav10086/flow-collect-server:{version}`

**等待时间**：推送 tag 后，sleep 140 秒等待 CI 完成。

**ECS 生产部署方式（Docker Compose + Caddy v2）**：

原原生静态二进制 + systemd（`flow-collect-server.service` / `/opt/flow_collect_server`）方案已下线，现统一迁移至 **Docker Compose** 部署，运行时目录与代码仓库隔离，放在 `~/flow_collect_server/`；对外由 **Caddy v2**（`/etc/caddy/Caddyfile`）反代并托管前端静态资源。

```bash
# 在 ECS 上部署/重建
cd ~/flow_collect_server
# 准备 configs/ServerSetting.ini（权限 0600）与 templates/ 目录
docker compose up -d --build
```

`docker-compose.yml` 要点：
- 容器内 `ListenPort = :8686`，宿主机端口映射限制为 `127.0.0.1:8686:8686`。
- 指定 `user: "<host_uid>:<host_gid>"`（当前 ECS 为 `1002:1003`），避免宿主机 `0600` 权限的 `ServerSetting.ini` 与 SQLite 文件出现权限报错。
- 挂载 `./configs:/app/configs`、`./templates:/app/templates`、`./data:/app/data`、`./logs:/app/logs`，设置 `TZ=Asia/Shanghai`。

**架构说明**：
- **Caddy v2** 负责自动 HTTPS 证书（仅启用 HTTP/1.1 & HTTP/2，释放 UDP 443）：
  - `subscription.0xav10086.space`：全量反代至 `127.0.0.1:8686`。
  - `dash.0xav10086.space`：将 `/health`、`/api/*`、`/ws`、`/ws/*`、`/sub`、`/sub/*`、`/templates/*` 反代至 `127.0.0.1:8686`，静态托管 `/var/www/dash/`（`smart_spend/dist`）及 `/var/www/dash/node-panel/`（`metacubexd`）。
- Sidecar 客户端通过 Caddy 反代的 `wss://.../ws` 上报流量（携带 `Authorization: Bearer <token>` 请求头）。
- 可选支持 Cloudflare 隧道（`r.TrustedPlatform = gin.PlatformCloudflare` 已保留）。

---

## 3. 核心路由职责

### 3.1 订阅分发路由（`/sub`）

读取 `templates/` 目录下的节点模板和规则集，根据客户端请求参数动态拼接完整的 Clash 配置文件，通过 HTTP 响应返回。

```
客户端 GET /sub?device=xxx?token=YourSecretToken
  → Go 后端读取 templates/*.yaml + templates/RuleSet/ + templates/86_rule_set_collect.csv
  → 动态计算并拼接完整 Clash 配置（proxy-providers、rule-providers、rules 等）
  → 返回 text/yaml 响应
```

鉴权：URL 参数 `token` 验证（`queryTokenAuth()`），**不是** Bearer Header。

### 3.2 模板文件原始分发（`/templates/*filepath`）

供 Clash 内核的 proxy-providers / rule-providers 直接拉取原始 YAML 文件，并支持**分设备订阅配置**拉取。

```
节点/规则集:
  GET /templates/RuleSet/86JPRules.yaml?token=<ServerToken>

分设备主配置（置于 templates/devices/ 子目录，与 templates/*.yaml 节点模板 glob 隔离）:
  GET /templates/devices/xiaomi_mix_fold_3.yaml?token=<ServerToken>
  → 返回各自独立的 x-flow-collect.device-id，避免多台设备共用 my-pc / my-android
```

鉴权：URL 参数 `token` 验证，与 `/sub` 共享鉴权逻辑（`filepath.Clean` 防路径遍历）。

### 3.3 流量审计 API（`/api/*` 与 `/health`）

| 路由 | 方法 | 鉴权 | 说明 |
|------|------|------|------|
| `/health` | GET | 无 | 健康检查探针 |
| `/api/auth` | POST | 无 | 仪表盘登录认证（支持 `[dashboard]` 段，留空回退 `EmailUser` / `ServerToken`） |
| `/api/stats` | GET | Bearer Token | 获取流量统计（含本地零点 `today`、设备 `is_online` / `first_seen` / `last_seen` / `active_days` / `uptime`、脱敏 `sub_stats`（含可选 `[hysteria2]` 本地月度配额统计）、安全 `device_templates` 与 `main_sub_file`） |
| `/api/history` | GET | Bearer Token | 获取历史流量趋势（支持 `range=1h\|24h\|7d` 与可选 `device=<id>` 过滤） |
| `/api/devices` | GET | Bearer Token | 获取设备列表 |
| `/api/fake/stats` | GET | Bearer Token | 随机仿真流量数据 |
| `/api/trigger-update` | POST | Bearer Token | 手动触发订阅与规则更新 |

### 3.4 流量上报与 WebSocket

| 路由 | 方法 | 鉴权 | 说明 |
|------|------|------|------|
| `/report` | POST | Bearer Header | Sidecar HTTP 上报流量数据 |
| `/ws` | GET | Bearer Header | WebSocket 实时流量上报（握手阶段校验 `Authorization: Bearer <token>`） |

### 3.5 Token 鉴权方式

代码中存在 **两种鉴权方式**，不可混用：

| 方式 | 适用路由 | 验证方式 |
|------|----------|----------|
| **Bearer Header** | `/api/*`、`/report`、`/ws` | `Authorization: Bearer <ServerToken>` |
| **URL Query** | `/sub`、`/templates/*` | `?token=<ServerToken>` |

---

## 4. Gin 框架配置

### 4.1 CORS 中间件

在 `main.go` 中以 Gin 中间件形式实现，配置如下：
- 允许所有来源（`Access-Control-Allow-Origin: *`）
- 允许凭据（`Access-Control-Allow-Credentials: true`）
- 允许头部：`Content-Type`, `Authorization`, `Upgrade`, `Sec-WebSocket-*` 系列, `CF-Connecting-IP`, `CF-IPCountry`, `CF-Ray` 等
- 允许方法：`POST, OPTIONS, GET, PUT, DELETE, PATCH`
- OPTIONS 预检请求直接返回 204

### 4.2 TrustedPlatform 获取真实 IP

```go
r.TrustedPlatform = gin.PlatformCloudflare
```

当服务端部署在 Cloudflare 隧道之后时，从 `CF-Connecting-IP` 请求头获取客户端真实 IP。

---

## 5. 热更新行为

### 5.1 INI 配置热更新（`watchConfig()` in `config.go`）

触发条件：`configs/ServerSetting.ini` 文件写入事件（`fsnotify.Write`）。

行为：
- 调用 `loadConfig()` 重新解析整个 INI 文件，更新 `conf` 结构体
- **SubUrls** — 内存中的订阅 URL map 立即更新，但不会自动触发订阅下载（需要等 cron 或手动 `/api/trigger-update`）
- **HealthCheckURL** — 下次健康检查（每 5 分钟）自动读取新值
- **ServerToken / ListenPort** — `loadConfig()` 更新内存值，但已注册的 Gin 路由不会重新绑定

### 5.2 规则集与私人规则表热同步（`watchCSV()` in `yaml_config.go` & `private_rules.go`）

`watchCSV()` 以目录级方式监听 `templates/`，区分两张 CSV 表独立防抖处理：
- **`86_private_rules.csv`**（私人规则表，1 秒防抖）：调用 `syncPrivateRules()`，仅重写各地区 `RuleSet/86*.yaml` 顶部 `[MANUAL_START] Private` 至 `[MANUAL_END] Private` 块，原样保留后续全部 `[AUTO: ...]` 段，秒级生效且不重拉外部 URL。
- **`86_rule_set_collect.csv`**（外部规则集清单，2 秒防抖）：先同步私人规则表，再重新编译所有 `[AUTO: ...]` 段（下载失败时保留上次内容）。

### 5.3 母模板→分设备配置热同步（`watchDeviceTemplates()` in `device_sync.go`）

触发条件：母模板文件（如 `templates/PowerBy0xav10086`）或 `templates/devices/devices.yaml` 发生写入/创建/重命名事件（目录级监听，兼容 `vim`/`sed -i`/`mv` 原子替换）。

行为：
1. 1 秒防抖，仅响应母模板和 `devices.yaml`（忽略生成的输出文件，防止死循环）
2. 按 `devices.yaml` 中的 `profile`（如 `desktop`、`android`）与单设备 `overrides` 递归深度合并，并注入各自的 `x-flow-collect.device-id`
3. 内容有变更时原子写入目标文件（`.tmp` → `Rename`），未变更则跳过

### 5.4 外部健康检查（`docker.go`）

| 项目 | 说明 |
|------|------|
| 检查周期 | 每 5 分钟（cron: `*/5 * * * *`）|
| 检查方式 | HTTP GET `conf.HealthCheckURL`，超时 5s |
| 失败条件 | 网络错误 或 HTTP 状态码 >= 500 |
| 失败动作 | 仅记录日志，不自动重启容器 |

URL 从 `ServerSetting.ini` 的 `HealthCheckURL` 字段读取，留空则禁用。

---

## 6. 启动流程

```
main()
├── ensureDirs()                    # 创建 data/ logs/ configs/ templates/
├── setupLogging()                  # 初始化日志（stdout + ./logs/server.log）
├── loadConfig()                    # 加载 ServerSetting.ini
├── ExtractConfigFromMainSub()      # 如果 ReadMainSubConfig=true，覆盖端口和 Token
├── logCSVDiagnostics()             # 输出 CSV 和 RuleSet 文件诊断信息
├── go watchConfig()                # 启动 INI 文件监听
├── go watchCSV()                   # 启动 CSV 文件监听
├── initDB()                        # 初始化 SQLite（WAL 模式）
├── cron.Start()                    # 注册定时任务（日报/清理/健康检查）
├── HealthCheck()                   # 启动时立即执行一次健康检查（如果配置了 URL）
├── updateSubscriptionData()        # 启动时立即更新一次订阅数据
└── r.Run(port)                     # 启动 Gin HTTP 服务
```
