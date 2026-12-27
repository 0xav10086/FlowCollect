# FlowCollect 项目进度与发布流水线

> 本文档记录三大开源项目 Fork 集成状态与全局 Release 流水线。

---

## 1. 三大开源项目 Fork 集成概览

| 项目 | 角色 | 状态 | 详细方案 |
|------|------|------|----------|
| `0xav10086/metacubexd`（基于 `MetaCubeX/metacubexd`） | 前端面板嵌入 | `[x] 已完成` | → `smart_spend/agent.md` |
| `0xav10086/mihomo_box`（基于 `jieluojun/mihomo_box`） | Android 客户端宿主（替代已归档的 `0xav10086/box_for_magisk`） | `[x] 已完成并实机 E2E 通过` | → `client/agent.md` |
| `0xav10086/clash-verge-rev`（基于 `clash-verge-rev/clash-verge-rev`） | 桌面客户端宿主 | `[x] 核心集成与编译校验完成`（待桌面端发版实机复测） | → `client/agent.md` |

---

## 2. 全局发布（Release）流水线

### 架构总览

```
上游源头                    核心中枢                     数据平面
───────────                ──────────                  ──────────
metacubexd ──┐
             ├──▶ FlowCollect (Tag Release) ──▶ clash-verge-rev (桌面端)
             │         │                         mihomo_box (移动端)
             │         ▼
             │    flow_collect.tgz / GHCR Docker 镜像 (ECS 部署)
             │         │
             └─────────┘
```

### 2.1 FlowCollect 仓库 — Release CI `[x] 已完成`

**触发条件**：推送 `v*` Tag（如 `v1.0.0`）或手动 `workflow_dispatch`。

**工作流文件**：`.github/workflows/release.yml`

**执行步骤**：

1. **编译所有 Sidecar 客户端**（并行矩阵）：
   | 目标 | 环境变量 | 产出文件名 |
   |------|---------|-----------|
   | Windows AMD64 | `GOOS=windows GOARCH=amd64` | `flow_collect_client_windows_amd64.exe` |
   | macOS Intel | `GOOS=darwin GOARCH=amd64` | `flow_collect_client_darwin_amd64` |
   | macOS ARM | `GOOS=darwin GOARCH=arm64` | `flow_collect_client_darwin_arm64` |
   | Linux AMD64 | `GOOS=linux GOARCH=amd64` | `flow_collect_client_linux_amd64` |
   | Android ARM64 | `GOOS=android GOARCH=arm64` | `flow_collect_client_android_arm64` |

   全部采用 `CGO_ENABLED=0` 纯静态编译。

2. **构建 VPS 服务端资源包** (`flow_collect.tgz`)：
   - 编译 `server/` → `flow_server_linux`（`CGO_ENABLED=0 GOOS=linux GOARCH=amd64`）
   - 构建 `smart_spend/` → `dist/`（`npm ci && npm run build`）
   - 下载 `metacubexd`（三级解析：优先 `0xav10086/metacubexd` Release → 仓库内 `smart_spend/metacubexd/` → 上游 `MetaCubeX/metacubexd` Release 回退）
   - 目录组装：
     ```
     flow_collect_staging/
     ├── flow_server_linux        # 服务端可执行文件
     └── web/                     # 所有前端静态资源
         ├── index.html           # smart_spend 构建产物
         ├── js/
         ├── css/
         └── node-panel/          # metacubexd 面板产物
     ```
   - 打包：`tar czf flow_collect.tgz -C flow_collect_staging .`

3. **发布到 GitHub Releases 并推送 GHCR Docker 镜像**：
   - 上传所有客户端二进制 + `flow_collect.tgz`
   - 生成 Release Notes（含平台对照表和部署说明）
   - 构建并推送 `ghcr.io/0xav10086/flow-collect-server:{tag,latest}`（注入 `ARG VERSION`）

**发布命令**：
```bash
cd ~/FlowCollect
git tag v1.2.2
git push origin v1.2.2
```

### 2.2 clash-verge-rev 仓库 — 消费 FlowCollect Release `[x] 已完成`

**已完成改动**：
1. `scripts/prebuild.mjs`：构建前从 FlowCollect 最新 Release 下载对应架构客户端二进制至 `src-tauri/sidecar/flow_collect_client-<target_triple>[.exe]`。
2. Rust 侧 Sidecar 管理器（`src-tauri/src/core/flow_collect.rs`）：新增日志文件 `<app_home_dir>/logs/sidecar/flow_collect.log` 并导出 `get_flow_collect_pid()`。
3. 命令层（`src-tauri/src/cmd/flow_collect.rs`）：修复设备名读取（改用 `gethostname::gethostname()`）、移除 `danger_accept_invalid_certs(true)`、修复 UTF-8 截断。
4. 已通过 `node --check scripts/prebuild.mjs` 与 `cargo check --features clippy` 编译校验（待桌面端发版实机复测）。

**触发方式**：clash-verge-rev 自身的 CI 或手动触发。

### 2.3 mihomo_box 仓库 — 消费 FlowCollect Release `[x] 已完成并实机 E2E 通过`

> 旧仓库 `0xav10086/box_for_magisk` 已归档停用，Android 端宿主正式迁移至 `0xav10086/mihomo_box`（基于 `jieluojun/mihomo_box`）。

**已完成改动**：
1. `build.sh` 与 `.github/workflows/build.yml`：支持从本地/环境变量或 `0xav10086/FlowCollect` 最新 Release 下载 `flow_collect_client_android_arm64`，打包进模块 `bin/flow_collect_client_arm64` 并校验。
2. `customize.sh`：按架构原子替换安装至 `/data/adb/mihomo_box/bin/flow_collect_client`（`0:3005` / `0755`），`config.yaml` 权限收紧为 `0600`，热更新调用 `fc-sync` 平滑重启 Sidecar。
3. `scripts/mihomo.sh`：以 `busybox setuidgid 0:3005` 旁路运行并挂载至 `_start_core_body` / `_stop_core_body`；`fc_pid_is_ours` 兼容 `(deleted)` 与 `grep -qa` cmdline 校验，避免热更新双实例残留。
4. `FlowCollect/client/dns.go`：针对 Android `CGO_ENABLED=0` 环境补充纯 Go UDP DNS 故障切换与本地 Mihomo HTTP 代理回退。
5. 已在 KernelSU 真机完成热更新防 `ETXTBSY`、单实例、`0:3005` UID/GID、DNS 解析与 `[已上报 WS]` 全链路 E2E 验收通过。

### 2.4 metacubexd 仓库 — 上游依赖 `[x] 已有`

**已有机制**：metacubexd 自身的 GitHub Actions 在发布 Release 时自动编译并提供 `compressed-dist.tgz` 静态资源包。

**FlowCollect 消费方式**：在 Release CI 中采用三级解析策略（优先 `0xav10086/metacubexd` Release → 仓库内 `smart_spend/metacubexd/` → 回退上游 `MetaCubeX/metacubexd` Release）。
