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
      <div v-for="dev in devices" :key="dev.name" class="device-card" :class="{ offline: !dev.isOnline }">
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
            @click="openNodePanel(dev)"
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
          <span>在线 {{ dev.uptimeStr }}</span>
        </div>

        <div class="mini-bar">
          <span
            v-for="(seg, idx) in dev.segments"
            :key="idx"
            :style="{ width: seg.width + '%', backgroundColor: seg.color }"
            :title="`${seg.name}: ${seg.val}`"
          ></span>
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
    >
      <iframe
        v-if="drawerVisible"
        :src="iframeSrc"
        class="metacube-iframe"
        width="100%"
        height="100%"
        frameborder="0"
      />
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'

const props = defineProps<{
  stats: any
  isFake?: boolean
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
  todayTotal: string
  allTimeTotal: string
  activeConns: number
  color: string
  proxyDown: string
  directDown: string
  segments: DeviceSegment[]
}

const DEFAULT_MIHOMO_PORT = (import.meta.env.VITE_MIHOMO_PORT as string) || '9090'
const drawerVisible = ref(false)
const currentDevice = ref<DeviceStat | null>(null)

const iframeSrc = computed(() => {
  if (!currentDevice.value) return ''
  // 若设备名已携带 host:port 则拆分，否则使用环境变量默认端口（绝不持久化 secret）
  const raw = currentDevice.value.name.trim()
  let hostname = raw
  let port = DEFAULT_MIHOMO_PORT
  const bracketMatch = raw.match(/^\[([^\]]+)\]:(\d+)$/)
  if (bracketMatch) {
    hostname = bracketMatch[1]
    port = bracketMatch[2]
  } else {
    const colonIdx = raw.lastIndexOf(':')
    if (colonIdx > 0 && raw.indexOf(':') === colonIdx) {
      const maybePort = raw.slice(colonIdx + 1)
      if (/^\d+$/.test(maybePort)) {
        hostname = raw.slice(0, colonIdx)
        port = maybePort
      }
    }
  }
  return `/node-panel/?hostname=${encodeURIComponent(hostname)}&port=${encodeURIComponent(port)}&secret=`
})

const openNodePanel = (dev: DeviceStat) => {
  currentDevice.value = dev
  drawerVisible.value = true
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
      const statusText = isOnline ? '在线' : `离线 · ${formatLastSeen(Number(d.last_seen || 0))}`

      const todaySum = Number(d.current_up || 0) + Number(d.current_down || 0)
      const allTimeSum = Number(d.total_up || 0) + Number(d.total_down || 0)

      return {
        name: String(d.device_name || 'Unknown'),
        isOnline,
        statusText,
        uptime: Number(d.uptime || 0),
        uptimeStr: formatUptime(Number(d.uptime || 0)),
        todayTotal: formatBytes(todaySum),
        allTimeTotal: formatBytes(allTimeSum),
        activeConns: Number(d.active_connections || 0),
        color: hashColor(String(d.device_name || '')),
        proxyDown: formatBytes(proxyDownBytes),
        directDown: formatBytes(directDownBytes),
        segments,
      }
    })
    .sort((a, b) => {
      if (a.isOnline !== b.isOnline) return a.isOnline ? -1 : 1
      return b.uptime - a.uptime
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
  transition: border-color 0.15s ease, opacity 0.15s ease;
}

.device-card:hover {
  border-color: rgba(56, 189, 248, 0.35);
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

.empty-state {
  text-align: center;
  color: var(--text-muted);
  font-size: 13px;
  padding: 18px 0;
}

.metacube-iframe {
  border: none;
  overflow: hidden;
}
</style>
