# FlowCollect 客户端子系统法典

> **Agent 读取指令**：接管客户端相关任务前，必须先阅读本文件。
> 本文档定义了 Android 端（`mihomo_box`，替代已归档的 `box_for_magisk`）和桌面端（`clash-verge-rev`）的集成架构与实施细节。

## 1. 客户端架构总览

客户端以 **Sidecar（旁路守护进程）** 模式存在，不是独立给用户双击运行的带界面软件。
它是被集成到魔改版的宿主客户端（桌面的 `clash-verge-rev`、Android 的 `mihomo_box`）中。
宿主程序在拉起核心（如 Mihomo）时，会在后台静默拉起这个 Sidecar 进程，共同完成代理与数据上报。

### 1.1 Android 客户端架构：`0xav10086/mihomo_box` `[x] 集成并实机 E2E 通过`

- **仓库演进**：原 `0xav10086/box_for_magisk` 已归档停用，现基于 `jieluojun/mihomo_box` 维护 `0xav10086/mihomo_box`。
- **目标**：实现底层的透明代理与无感上报。
- **集成思路**：在 KernelSU/Magisk 模块 `scripts/mihomo.sh` 启动/停止 Mihomo 代理内核时，同步启停 FlowCollect Sidecar（`root:net_admin` / `0:3005` 旁路身份），失败绝不阻断代理核心。

### 1.2 桌面客户端架构：`0xav10086/clash-verge-rev` `[x] 核心集成与编译校验完成`

- **目标**：为现有 GUI 增加无感上报功能。
- **集成思路**：在 `clash-verge-rev` 原有的 Tauri 后端架构上集成 FlowCollect Sidecar 管理模块与 Unix IPC 探测，待桌面端发版实机复测。

---

## 2. Android 客户端架构细纲（`0xav10086/mihomo_box`）

### 关键路径与权限规范

| 项目 | 路径 / 值 | 说明 |
|------|-----------|------|
| 活跃模块目录 | `/data/adb/modules/mihomo_box` | 含 `scripts/mihomo.sh`、`customize.sh`、`post-fs-data.sh`、`uninstall.sh` |
| Sidecar 二进制 | `/data/adb/mihomo_box/bin/flow_collect_client` | 权限 `0:3005`（`root:net_admin`）/ `0755` |
| 运行配置 | `/data/adb/mihomo_box/config.yaml` | 权限收紧为 `0600`，复用 `x-flow-collect` 扩展字段 |
| PID 文件 | `/data/adb/mihomo_box/run/flow_collect.pid` | 由 `scripts/mihomo.sh` 管理，`post-fs-data.sh` 启动前清理 |
| 日志文件 | `/data/adb/mihomo_box/run/flow_collect.log` | 每次启动轮转重置，可通过 `mihomo.sh fc-logs 50` 查看 |

### 核心实现要点

1. **配置查找优先级**（`client/client.go`）：
   - `-c <path>` 参数 → `FLOW_COLLECT_CONFIG` 环境变量 → 当前/相对/可执行文件目录候选 → `/data/adb/mihomo_box/config.yaml` → `/data/adb/box/clash/config.yaml`（兼容旧路径）。
2. **Android 纯 Go DNS 与本地代理回退**（`client/dns.go`、`client/client.go`）：
   - `CGO_ENABLED=0 GOOS=android GOARCH=arm64` 构建无 Bionic `netd` 解析能力且设备无 `/etc/resolv.conf`，会默认回落至 `[::1]:53` 导致建连失败。
   - 仅在 `runtime.GOOS == "android"` 或缺失 `/etc/resolv.conf` 时启用自定义纯 Go UDP DNS 解析器（`PreferGo: true`），候选顺序：`x-flow-collect.dns-servers` → `dns.default-nameserver`（过滤 DoH/DoT/域名/system）→ 公共 DNS 兜底，单服超时 2.5s 自动切换。
   - WebSocket 建连（携带 `Authorization: Bearer <token>` 请求头）优先直连；直连失败且配置了 `mixed-port` / `port` 时，自动回退通过本地 Mihomo HTTP 代理建连。
   - `writeBackDeviceID()` 仅作用域限定在顶层 `x-flow-collect:` 块，并具备自身写回忽略与 200ms 防抖。
   - `insecure-skip-verify` 默认为 `false`（显式开启才跳过证书校验）。
3. **Sidecar 生命周期共管**（`mihomo_box/scripts/mihomo.sh`，纯 POSIX `sh`）：
   - `fc_pid_is_ours()`：`readlink /proc/<pid>/exe` 同时匹配 `"$FC_BIN"` 和 `"$FC_BIN (deleted)"`（防止热更新原子替换后漏杀旧进程）；`cmdline` 回退使用 `grep -qa`（避开 Android `mksh` / `busybox ash` 下 `read` 遇 `\0` 结尾 EOF 返回 `1` 的陷阱）。
   - `fc_running()` / `fc_sweep_stale()` / `fc_stop()` / `fc_start()`：使用 `busybox setuidgid 0:3005`（复用 TProxy GID 旁路）配合 `setsid` + `detach_pid` 脱离会话；挂载于 `_start_core_body()` 与 `_stop_core_body()`，无冗余 stdout。
   - 提供 CLI 子命令：`fc-start`（短暂轮询 `execve` 就绪）、`fc-stop`、`fc-sync`、`fc-status`、`fc-logs [N]`。
4. **热更新防 `ETXTBSY` 与清理**：
   - `customize.sh`：通过 `cp ... .tmp && mv -f` 原子替换二进制并清理 `$MODPATH/bin`，热更新末尾执行 `fc-sync` 平滑切换新进程而不中断 Mihomo 核心；同时执行 `chmod 600 "$WORKDIR/config.yaml"`。
   - `post-fs-data.sh` / `uninstall.sh`：软重启或卸载前安全停止残留 Sidecar 并清理 PID 文件。
5. **打包与 CI**（`mihomo_box/build.sh`、`.github/workflows/build.yml`）：
   - `build.sh` 支持通过 `FLOW_COLLECT_BIN_ARM64`、本地 `../FlowCollect/client/bin/` 或 `0xav10086/FlowCollect` 最新 Release 下载并打入 `bin/flow_collect_client_arm64`（`.gitignore` 忽略二进制）。
   - `.github/workflows/build.yml` 自动下载并校验 zip 内必需条目包含 `bin/flow_collect_client_arm64`。
6. **交叉编译指令**：
   ```bash
   cd client && CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build -tags client -ldflags="-s -w" -o flow_collect_client_android_arm64 .
   ```
   > 注：Go 在 `GOOS=android` 下生成 PIE 可执行文件，按平台规范引用 `/system/bin/linker64`。

### 真机端到端验收记录（`2308CPXD0C` / KernelSU / `arm64-v8a`）

- `[x]` 运行中热更新无 `Text file busy`，Mihomo PID 保持不中断
- `[x]` 热更新后 `flow_collect_client` 单实例且无 `(deleted)` 残留进程
- `[x]` 运行时 `UID:GID` 为 `0:3005`，二进制权限 `0755 0:3005`，`config.yaml` 权限 `0600 0:0`
- `[x]` 纯 Go DNS 正常解析，WebSocket 首次直连建连成功并持续出现 `[已上报 WS]` 记录
- `[x]` 国内外代理连通性正常（`CN_HTTP=200`、`INTL_HTTP=204`）

### 归档参考：`0xav10086/box_for_magisk`（已停用）

旧版模块路径为 `/data/adb/box/bin/flow_collect_client` 与 `/data/adb/box/clash/config.yaml`，仓库已在 GitHub 归档，不再维护。

---

## 3. 桌面客户端架构细纲

### 前置准备

工作区：
- `~/FlowCollect`（FlowCollect 主仓库，含 `client/` 和 `server/`）
- `~/clash-verge-rev`（独立 clone 的 clash-verge-rev 仓库）

集成目标：在 Clash Verge Rev 的 Tauri 后端中，实现 Clash/Mihomo 核心 + FlowCollect 审计上报进程的 Sidecar 共存。当用户开启代理/启动核心时，静默拉起 FC 客户端；退出时一并销毁。

### Step 1: 跨平台交叉编译（Release CI 产出） `[x] 已完成`

- `.github/workflows/release.yml` 使用 `CGO_ENABLED=0` 并行矩阵编译 `windows/amd64`、`darwin/amd64`、`darwin/arm64`、`linux/amd64`、`android/arm64` 五平台二进制并上传至 GitHub Releases（严禁混入 `smart_spend/dist/`）。
- `client/api_unix.go` 已对齐 Unix IPC 候选路径：`FLOW_COLLECT_IPC_PATH` → `/tmp/verge/verge-mihomo.sock` → `~/.config/verge/...` → Linux/macOS Tauri data_dir 路径；`client/client.go` 已加固 `mihomoClientLock` 与失败重置机制。

### Step 2: Rust 侧修改 — FlowCollect Sidecar 管理模块 `[x] 已完成`

- `src-tauri/src/core/flow_collect.rs`：新增 `open_sidecar_log()` 输出至 `<app_home_dir>/logs/sidecar/flow_collect.log`，导出 `pid()` / `get_flow_collect_pid()`。
- `src-tauri/src/cmd/flow_collect.rs`：改用 `gethostname::gethostname()` 读取本机设备名（修复原 `/api/devices` 取首条记录的 Bug），移除 `danger_accept_invalid_certs(true)`，修复 UTF-8 字符串截断问题。

### Step 3: Hook 到 CoreManager 生命周期 & 编译校验 `[x] 已完成`

- 已完成 `cargo check --features clippy` 编译校验通过（退出码 0）。

### Step 4: Tauri 资源打包与预构建脚本 `[x] 已完成`

- `scripts/prebuild.mjs` 从 FlowCollect 最新 Release 下载对应平台二进制至 `src-tauri/sidecar/`；已通过 `node --check scripts/prebuild.mjs` 校验。

### Step 5: 桌面端端到端测试 `[ ] 待真机发版复测`

- **验收步骤**：
  1. 安装 Clash Verge Rev（含 FC 集成版）。
  2. 在 `config.yaml` 中配置 `x-flow-collect` 字段（`remote-server`、`remote-token`、`device-id`）。
  3. 开启系统代理 / 启动核心，确认 FC 客户端自动拉起。
  4. 访问服务端 `/api/stats` 与 Dashboard，确认该设备上线并有持续流量数据。
  5. 关闭核心 / 退出 Clash Verge Rev，确认 FC 进程被销毁且无残留。
