<template>
  <div class="panel-card">
    <div class="panel-header">
      <div>
        <h2>设备状态</h2>
        <span class="panel-subtitle">{{ isFake ? '演示数据' : `${onlineCount} 在线 / ${devices.length} 总计` }}</span>
      </div>
      <span class="conn-badge tabular-nums">{{ totalConns }} 连接</span>
    </div>

    <div v-if="devices.length > 0" class="device-list">
      <div
        v-for="dev in devices"
        :key="dev.name"
        class="device-card"
        :class="{ offline: !dev.isOnline, selected: selectedDevice === dev.name }"
        @click="$emit('select-device', dev.name)"
        title="点击筛选该设备的流量趋势"
      >
        <div class="device-top">
          <div class="device-avatar" :style="{ backgroundColor: dev.color }">
            {{ dev.name.charAt(0).toUpperCase() }}
            <span class="presence-dot" :class="dev.isOnline ? 'online' : 'offline'"></span>
          </div>

          <div class="device-title-wrap">
            <div class="device-name-row">
              <span class="device-name" :title="dev.name">{{ dev.name }}</span>
              <span class="status-label" :class="dev.isOnline ? 'online' : 'offline'">
                {{ dev.statusText }}
              </span>
            </div>
            <div class="device-sub tabular-nums">
              今日 {{ dev.todayTotal }} · 累计 {{ dev.allTimeTotal }} · {{ dev.activeConns }} 活跃
            </div>
          </div>

          <button
            class="panel-btn"
            @click.stop="openNodePanel(dev)"
            :title="`打开 ${dev.name} 实时节点面板`"
          >
            <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2">
              <polyline points="22 12 18 12 15 21 9 3 6 12 2 12" />
            </svg>
          </button>
        </div>

        <div class="device-split tabular-nums">
          <span>代理 ↓{{ dev.proxyDown }}</span>
          <span>直连 ↓{{ dev.directDown }}</span>
          <span :title="dev.activeTooltip">{{ dev.activeLabel }}</span>
        </div>

        <div class="mini-bar">
          <span
            v-for="(seg, idx) in dev.segments"
            :key="idx"
            :style="{ width: seg.width + '%', backgroundColor: seg.color }"
            :title="`${seg.name}: ${seg.val}`"
          ></span>
        </div>

        <div v-if="dev.topNodes.length > 0" class="top-node-pills tabular-nums">
          <span v-for="pill in dev.topNodes" :key="pill.name" class="node-pill">
            <span class="node-pill-dot" :style="{ backgroundColor: pill.color }"></span>
            <span class="node-pill-name">{{ pill.name }}</span>
            <span class="node-pill-val">{{ pill.val }}</span>
          </span>
        </div>
      </div>
    </div>
    <div v-else class="empty-state">暂未检测到上报设备</div>

    <el-drawer
      v-model="drawerVisible"
      :title="`实时节点状态 — ${currentDevice?.name || ''}`"
      size="85%"
      direction="ltr"
      :destroy-on-close="true"
      append-to-body
      @closed="onDrawerClosed"
    >
      <div class="drawer-body">
        <form class="endpoint-bar" @submit.prevent="connectEndpoint">
          <label class="ep-field">
            <span>Host</span>
            <input
              v-model.trim="endpointHost"
              type="text"
              placeholder="例如 127.0.0.1 或内网地址"
              autocomplete="off"
            />
          </label>
          <label class="ep-field ep-port">
            <span>Port</span>
            <input
              v-model.trim="endpointPort"
              type="text"
              placeholder="9090"
              inputmode="numeric"
              autocomplete="off"
            />
          </label>
          <label class="ep-field">
            <span>Secret（仅内存）</span>
            <input
              v-model="endpointSecret"
              type="password"
              placeholder="留空则无鉴权"
              autocomplete="new-password"
            />
          </label>
          <button type="submit" class="ep-connect-btn">连接</button>
        </form>

        <iframe
          v-if="drawerVisible && connectedSrc"
          :key="connectedSrc"
          :src="connectedSrc"
          class="metacube-iframe"
          width="100%"
          height="100%"
          frameborder="0"
        />
        <div v-else class="endpoint-placeholder">
          请输入该设备 Clash/Mihomo External Controller 的 Host 与 Port 后点击“连接”。
          <br />
          <span class="placeholder-note">浏览器仅记住 Host 与 Port，绝不会持久化 Secret。</span>
        </div>
      </div>
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'

const props = defineProps<{
  stats: any
  isFake?: boolean
  selectedDevice?: string
}>()

defineEmits<{
  (e: 'select-device', name: string): void
}>()

interface DeviceSegment {
  width: number
  color: string
  name: string
  val: string
}

interface DeviceStat {
  name: string
  isOnline: boolean
  statusText: string
  uptime: number
  uptimeStr: string
  activeDays: number
  activeLabel: string
  activeTooltip: string
  todayBytes: number
  lastSeen: number
  todayTotal: string
  allTimeTotal: string
  activeConns: number
  color: string
  proxyDown: string
  directDown: string
  segments: DeviceSegment[]
  topNodes: DeviceSegment[]
}

const DEFAULT_MIHOMO_PORT = (import.meta.env.VITE_MIHOMO_PORT as string) || '9090'
const ENDPOINTS_STORAGE_KEY = 'flow_mihomo_endpoints'
const drawerVisible = ref(false)
const currentDevice = ref<DeviceStat | null>(null)
const endpointHost = ref('')
const endpointPort = ref(DEFAULT_MIHOMO_PORT)
const endpointSecret = ref('')
const connectedSrc = ref('')

const loadSavedEndpoints = (): Record<string, { host: string; port: string }> => {
  try {
    const raw = localStorage.getItem(ENDPOINTS_STORAGE_KEY)
    return raw ? JSON.parse(raw) : {}
  } catch {
    return {}
  }
}

const saveEndpointHostPort = (deviceName: string, host: string, port: string) => {
  try {
    const map = loadSavedEndpoints()
    // 严格仅持久化 host 与 port，绝不存储 secret
    map[deviceName] = { host, port }
    localStorage.setItem(ENDPOINTS_STORAGE_KEY, JSON.stringify(map))
  } catch {
    // ignore storage errors
  }
}

const parseDeviceHostPort = (raw: string): { host: string; port: string } | null => {
  const s = raw.trim()
  const bracketMatch = s.match(/^\[([^\]]+)\]:(\d+)$/)
  if (bracketMatch) {
    return { host: bracketMatch[1], port: bracketMatch[2] }
  }
  const colonIdx = s.lastIndexOf(':')
  if (colonIdx > 0 && s.indexOf(':') === colonIdx) {
    const maybePort = s.slice(colonIdx + 1)
    if (/^\d+$/.test(maybePort)) {
      return { host: s.slice(0, colonIdx), port: maybePort }
    }
  }
  return null
}

const buildPanelUrl = (host: string, port: string, secret: string) =>
  `/node-panel/?hostname=${encodeURIComponent(host)}&port=${encodeURIComponent(port)}&secret=${encodeURIComponent(secret)}`

const connectEndpoint = () => {
  if (!currentDevice.value || !endpointHost.value) return
  const port = /^\d+$/.test(endpointPort.value) ? endpointPort.value : DEFAULT_MIHOMO_PORT
  endpointPort.value = port
  saveEndpointHostPort(currentDevice.value.name, endpointHost.value, port)
  connectedSrc.value = buildPanelUrl(endpointHost.value, port, endpointSecret.value)
}

const openNodePanel = (dev: DeviceStat) => {
  currentDevice.value = dev
  endpointSecret.value = ''
  connectedSrc.value = ''

  const saved = loadSavedEndpoints()[dev.name]
  const parsed = parseDeviceHostPort(dev.name)
  if (saved?.host) {
    endpointHost.value = saved.host
    endpointPort.value = saved.port || DEFAULT_MIHOMO_PORT
    connectedSrc.value = buildPanelUrl(endpointHost.value, endpointPort.value, '')
  } else if (parsed) {
    endpointHost.value = parsed.host
    endpointPort.value = parsed.port
    connectedSrc.value = buildPanelUrl(endpointHost.value, endpointPort.value, '')
  } else {
    endpointHost.value = ''
    endpointPort.value = DEFAULT_MIHOMO_PORT
  }
  drawerVisible.value = true
}

const onDrawerClosed = () => {
  endpointSecret.value = ''
  connectedSrc.value = ''
}

const PALETTE = ['#38bdf8', '#818cf8', '#34d399', '#fbbf24', '#f472b6', '#fb923c', '#22d3ee', '#a78bfa']
const hashColor = (name: string) => {
  let hash = 0
  for (let i = 0; i < name.length; i++) {
    hash = (hash * 31 + name.charCodeAt(i)) >>> 0
  }
  return PALETTE[hash % PALETTE.length]
}

const formatBytes = (bytes: number) => {
  if (!bytes || bytes <= 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(sizes.length - 1, Math.floor(Math.log(bytes) / Math.log(k)))
  return `${parseFloat((bytes / Math.pow(k, i)).toFixed(2))} ${sizes[i]}`
}

const formatUptime = (seconds: number) => {
  if (!seconds || seconds < 0) return '0m'
  const d = Math.floor(seconds / 86400)
  const h = Math.floor((seconds % 86400) / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  if (d > 0) return `${d}d ${h}h`
  if (h > 0) return `${h}h ${m}m`
  return `${m}m`
}

const formatLastSeen = (unixSec: number) => {
  if (!unixSec) return '无记录'
  const diffSec = Math.max(0, Math.floor(Date.now() / 1000) - unixSec)
  if (diffSec < 60) return `${diffSec}s 前`
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m 前`
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h 前`
  return `${Math.floor(diffSec / 86400)}d 前`
}

const loadNodeColors = (): Record<string, string> => {
  try {
    const raw = localStorage.getItem('flow_node_colors')
    return raw ? JSON.parse(raw) : {}
  } catch {
    return {}
  }
}

const devices = computed<DeviceStat[]>(() => {
  const list: any[] = Array.isArray(props.stats?.device_stats) ? props.stats.device_stats : []
  const nodeColorMap = loadNodeColors()

  return list
    .map((d) => {
      const nodeUsage: any[] = Array.isArray(d.node_usage) ? d.node_usage : []
      let proxyDownBytes = 0
      let directDownBytes = 0
      const totalNodeBytes = nodeUsage.reduce(
        (acc, n) => acc + Number(n.up_value || 0) + Number(n.down_value || 0),
        0
      )

      const segments: DeviceSegment[] = nodeUsage
        .map((node) => {
          const up = Number(node.up_value || 0)
          const down = Number(node.down_value || 0)
          const nodeTotal = up + down
          const lowerNodeName = String(node.name || '').toLowerCase()
          if (lowerNodeName === 'direct' || lowerNodeName === 'ua3f') directDownBytes += down
          else proxyDownBytes += down

          return {
            width: totalNodeBytes > 0 ? (nodeTotal / totalNodeBytes) * 100 : 0,
            color: nodeColorMap[node.name] || hashColor(String(node.name || '')),
            name: String(node.name || 'UNKNOWN'),
            val: formatBytes(nodeTotal),
          }
        })
        .sort((a, b) => b.width - a.width)

      const isOnline = typeof d.is_online === 'boolean' ? d.is_online : true
      const lastSeen = Number(d.last_seen || 0)
      const firstSeen = Number(d.first_seen || 0)
      const activeDays = Number(d.active_days || 0)
      const uptime = Number(d.uptime || 0)
      const uptimeStr = formatUptime(uptime)
      const statusText = isOnline ? '在线' : `离线 · ${formatLastSeen(lastSeen)}`

      const firstSeenDateStr = firstSeen > 0
        ? new Date(firstSeen * 1000).toLocaleDateString('zh-CN')
        : ''
      const activeLabel = activeDays > 0 ? `活跃 ${activeDays} 天` : `已运行 ${uptimeStr}`
      const activeTooltip = firstSeenDateStr
        ? `首次上报 ${firstSeenDateStr} · 跨度 ${uptimeStr}`
        : `跨度 ${uptimeStr}`

      const todaySum = Number(d.current_up || 0) + Number(d.current_down || 0)
      const allTimeSum = Number(d.total_up || 0) + Number(d.total_down || 0)

      return {
        name: String(d.device_name || 'Unknown'),
        isOnline,
        statusText,
        uptime,
        uptimeStr,
        activeDays,
        activeLabel,
        activeTooltip,
        todayBytes: todaySum,
        lastSeen,
        todayTotal: formatBytes(todaySum),
        allTimeTotal: formatBytes(allTimeSum),
        activeConns: Number(d.active_connections || 0),
        color: hashColor(String(d.device_name || '')),
        proxyDown: formatBytes(proxyDownBytes),
        directDown: formatBytes(directDownBytes),
        segments,
        topNodes: segments.slice(0, 2),
      }
    })
    .sort((a, b) => {
      if (a.isOnline !== b.isOnline) return a.isOnline ? -1 : 1
      if (b.todayBytes !== a.todayBytes) return b.todayBytes - a.todayBytes
      return b.lastSeen - a.lastSeen
    })
})

const onlineCount = computed(() => devices.value.filter((d) => d.isOnline).length)
const totalConns = computed(() => devices.value.reduce((acc, d) => acc + d.activeConns, 0))
</script>

<style scoped>
.panel-card {
  border-radius: 16px;
  background: var(--card-bg);
  border: 1px solid var(--card-border);
  box-shadow: var(--card-shadow);
  backdrop-filter: blur(14px);
  padding: 18px 20px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.panel-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 10px;
}

.panel-header h2 {
  margin: 0;
  font-size: 16px;
  font-weight: 700;
  color: var(--text-primary);
}

.panel-subtitle {
  display: block;
  margin-top: 2px;
  font-size: 12px;
  color: var(--text-muted);
}

.conn-badge {
  font-size: 12px;
  font-weight: 600;
  color: var(--accent-emerald);
  background: rgba(52, 211, 153, 0.14);
  padding: 4px 10px;
  border-radius: 999px;
  white-space: nowrap;
}

.device-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  max-height: 290px;
  overflow-y: auto;
  padding-right: 4px;
}

.device-card {
  border-radius: 12px;
  background: var(--surface-subtle);
  border: 1px solid var(--card-border);
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  cursor: pointer;
  transition: border-color 0.15s ease, opacity 0.15s ease, background 0.15s ease;
}

.device-card:hover {
  border-color: rgba(56, 189, 248, 0.35);
}

.device-card.selected {
  border-color: var(--accent);
  background: rgba(56, 189, 248, 0.08);
}

.device-card.offline {
  opacity: 0.72;
}

.device-top {
  display: flex;
  align-items: center;
  gap: 10px;
}

.device-avatar {
  position: relative;
  width: 36px;
  height: 36px;
  border-radius: 10px;
  color: #fff;
  font-weight: 700;
  font-size: 15px;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.presence-dot {
  position: absolute;
  right: -2px;
  bottom: -2px;
  width: 10px;
  height: 10px;
  border-radius: 50%;
  border: 2px solid #0b142d;
}

.presence-dot.online {
  background: #34d399;
}

.presence-dot.offline {
  background: #64748b;
}

.device-title-wrap {
  flex: 1;
  min-width: 0;
}

.device-name-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.device-name {
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.status-label {
  font-size: 10px;
  font-weight: 600;
  white-space: nowrap;
}

.status-label.online {
  color: var(--accent-emerald);
}

.status-label.offline {
  color: var(--text-muted);
}

.device-sub {
  margin-top: 2px;
  font-size: 11px;
  color: var(--text-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.panel-btn {
  width: 30px;
  height: 30px;
  border-radius: 8px;
  border: 1px solid rgba(56, 189, 248, 0.35);
  background: rgba(56, 189, 248, 0.12);
  color: var(--accent);
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  transition: transform 0.15s ease, background 0.15s ease;
}

.panel-btn:hover {
  transform: scale(1.06);
  background: rgba(56, 189, 248, 0.22);
}

.device-split {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  font-size: 11px;
  color: var(--text-muted);
}

.mini-bar {
  width: 100%;
  height: 5px;
  border-radius: 999px;
  display: flex;
  overflow: hidden;
  background: rgba(148, 163, 184, 0.14);
}

.mini-bar span {
  height: 100%;
}

.top-node-pills {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.node-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 7px;
  border-radius: 999px;
  background: rgba(148, 163, 184, 0.1);
  font-size: 10px;
  color: var(--text-secondary);
  max-width: 100%;
}

.node-pill-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
}

.node-pill-name {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 96px;
}

.node-pill-val {
  color: var(--text-muted);
  white-space: nowrap;
}

.empty-state {
  text-align: center;
  color: var(--text-muted);
  font-size: 13px;
  padding: 18px 0;
}

.drawer-body {
  display: flex;
  flex-direction: column;
  height: 100%;
  gap: 10px;
}

.endpoint-bar {
  display: flex;
  align-items: flex-end;
  gap: 10px;
  flex-wrap: wrap;
  padding: 10px 12px;
  border-radius: 10px;
  background: rgba(148, 163, 184, 0.1);
  border: 1px solid rgba(148, 163, 184, 0.25);
}

.ep-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
  flex: 1;
  min-width: 140px;
  font-size: 11px;
  color: #64748b;
}

.ep-port {
  flex: 0 0 92px;
  min-width: 92px;
}

.ep-field input {
  height: 32px;
  padding: 0 10px;
  border-radius: 7px;
  border: 1px solid rgba(148, 163, 184, 0.4);
  font-size: 13px;
  outline: none;
}

.ep-connect-btn {
  height: 32px;
  padding: 0 16px;
  border-radius: 7px;
  border: none;
  background: linear-gradient(135deg, #38bdf8, #6366f1);
  color: #fff;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}

.endpoint-placeholder {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  color: #64748b;
  font-size: 13px;
  line-height: 1.8;
  border: 1px dashed rgba(148, 163, 184, 0.35);
  border-radius: 10px;
  padding: 24px;
}

.placeholder-note {
  font-size: 12px;
  color: #94a3b8;
}

.metacube-iframe {
  flex: 1;
  border: none;
  overflow: hidden;
  border-radius: 8px;
}
</style>
