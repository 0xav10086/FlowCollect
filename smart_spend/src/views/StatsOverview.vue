<template>
  <section class="overview-section">
    <div class="kpi-grid">
      <ChartContainer
        v-for="card in kpiCards"
        :key="card.id"
        :title="card.title"
        :value="card.value"
        :subtitle="card.subtitle"
        :percentage="card.percentage"
        :color="card.color"
      />
    </div>

    <div v-if="subscriptions.length > 0" class="sub-strip">
      <div v-for="sub in subscriptions" :key="sub.key" class="sub-card">
        <div class="sub-head">
          <span class="sub-name" :title="sub.host">{{ sub.host }}</span>
          <span class="sub-expire tabular-nums" :class="{ warn: sub.daysLeft !== null && sub.daysLeft <= 7 }">
            {{ sub.expireText }}
          </span>
        </div>
        <div class="sub-bar-track">
          <div
            class="sub-bar-fill"
            :class="sub.barClass"
            :style="{ width: Math.min(100, Math.max(0, sub.usedPct)) + '%' }"
          ></div>
        </div>
        <div class="sub-foot tabular-nums">
          <span>已用 {{ sub.usedText }} / {{ sub.totalText }}</span>
          <span>剩余 {{ sub.remainText }} ({{ sub.usedPct }}%)</span>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import ChartContainer from './ChartContainer.vue'

const props = defineProps<{
  stats: any
  isFake?: boolean
}>()

const formatBytes = (bytes: number) => {
  if (!bytes || bytes <= 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(sizes.length - 1, Math.floor(Math.log(bytes) / Math.log(k)))
  return `${parseFloat((bytes / Math.pow(k, i)).toFixed(2))} ${sizes[i]}`
}

const getAirportName = (url: string) => {
  try {
    return new URL(url).hostname.replace(/^www\./, '')
  } catch {
    return 'Proxy Provider'
  }
}

const kpiCards = computed(() => {
  const data = props.stats || {}
  const devices: any[] = Array.isArray(data.device_stats) ? data.device_stats : []
  const nodeStats: any[] = Array.isArray(data.node_stats) ? data.node_stats : []

  const proxyUp = Number(data.summary?.proxy_up || 0)
  const proxyDown = Number(data.summary?.proxy_down || 0)
  const localUp = Number(data.summary?.local_up || 0)
  const localDown = Number(data.summary?.local_down || 0)

  const proxyTotal = proxyUp + proxyDown
  const localTotal = localUp + localDown
  const grandTotal = proxyTotal + localTotal

  const totalDevices = devices.length
  const onlineDevices = devices.filter((d) =>
    typeof d.is_online === 'boolean' ? d.is_online : true
  ).length
  const totalActiveConns = devices.reduce(
    (acc, d) => acc + Number(d.active_connections || 0),
    0
  )

  return [
    {
      id: 'proxy',
      title: '今日代理流量',
      value: formatBytes(proxyTotal),
      subtitle: `↑ ${formatBytes(proxyUp)} · ↓ ${formatBytes(proxyDown)}`,
      percentage: grandTotal > 0 ? Math.round((proxyTotal / grandTotal) * 100) : 0,
      color: 'blue' as const,
    },
    {
      id: 'direct',
      title: '今日直连流量',
      value: formatBytes(localTotal),
      subtitle: `↑ ${formatBytes(localUp)} · ↓ ${formatBytes(localDown)}`,
      percentage: grandTotal > 0 ? Math.round((localTotal / grandTotal) * 100) : 0,
      color: 'orange' as const,
    },
    {
      id: 'devices',
      title: '在线设备',
      value: `${onlineDevices} / ${totalDevices}`,
      subtitle: `活跃连接 ${totalActiveConns}`,
      percentage: totalDevices > 0 ? Math.round((onlineDevices / totalDevices) * 100) : 0,
      color: 'emerald' as const,
    },
    {
      id: 'total',
      title: '今日总流量',
      value: formatBytes(grandTotal),
      subtitle: props.isFake
        ? '演示数据 · 后端暂不可达'
        : `涉及 ${nodeStats.length} 个节点/出口`,
      percentage: grandTotal > 0 ? 100 : 0,
      color: 'pink' as const,
    },
  ]
})

const subscriptions = computed(() => {
  const list: any[] = Array.isArray(props.stats?.sub_stats) ? props.stats.sub_stats : []
  const nowSec = Math.floor(Date.now() / 1000)

  return list.map((sub, idx) => {
    const used = Number(sub.used ?? sub.Used ?? 0)
    const total = Number(sub.total ?? sub.Total ?? 0)
    const remaining = Math.max(0, total - used)
    const usedPct = total > 0 ? Math.round((used / total) * 100) : 0
    const expire = Number(sub.expire ?? sub.Expire ?? 0)
    const daysLeft = expire > 0 ? Math.ceil((expire - nowSec) / 86400) : null
    const host = String(sub.name || '').trim() || getAirportName(sub.SubUrl || sub.sub_url || '')
    const expireLabel = String(sub.expire_label || '').trim()

    let barClass = 'ok'
    if (usedPct >= 90) barClass = 'danger'
    else if (usedPct >= 80) barClass = 'warn'

    return {
      key: sub.id ?? sub.ID ?? `${idx}-${host}`,
      host,
      usedPct,
      usedText: formatBytes(used),
      totalText: formatBytes(total),
      remainText: formatBytes(remaining),
      daysLeft,
      expireText:
        expireLabel ||
        (daysLeft === null
          ? '长期有效'
          : daysLeft <= 0
            ? '已到期'
            : `剩余 ${daysLeft} 天`),
      barClass,
    }
  })
})
</script>

<style scoped>
.overview-section {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
}

.sub-strip {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
  gap: 14px;
}

.sub-card {
  border-radius: 14px;
  background: var(--card-bg);
  border: 1px solid var(--card-border);
  box-shadow: var(--card-shadow);
  backdrop-filter: blur(12px);
  padding: 13px 16px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.sub-head,
.sub-foot {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}

.sub-name {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.sub-expire {
  font-size: 11px;
  color: var(--text-muted);
  white-space: nowrap;
}

.sub-expire.warn {
  color: var(--accent-rose);
  font-weight: 600;
}

.sub-bar-track {
  height: 6px;
  width: 100%;
  border-radius: 999px;
  background: var(--surface-subtle);
  overflow: hidden;
}

.sub-bar-fill {
  height: 100%;
  border-radius: 999px;
  transition: width 0.45s ease;
}

.sub-bar-fill.ok {
  background: linear-gradient(90deg, #38bdf8, #6366f1);
}

.sub-bar-fill.warn {
  background: linear-gradient(90deg, #fbbf24, #f97316);
}

.sub-bar-fill.danger {
  background: linear-gradient(90deg, #fb7185, #ef4444);
}

.sub-foot {
  font-size: 11px;
  color: var(--text-secondary);
}

@media (max-width: 1120px) {
  .kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 640px) {
  .kpi-grid {
    grid-template-columns: minmax(0, 1fr);
    gap: 12px;
  }
}
</style>
