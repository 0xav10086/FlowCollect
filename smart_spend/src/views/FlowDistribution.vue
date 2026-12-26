<template>
  <div class="panel-card">
    <div class="panel-header">
      <div>
        <h2>节点流量分布</h2>
        <span class="panel-subtitle">{{ isFake ? '演示数据' : '今日真实累计' }}</span>
      </div>
      <span class="total-badge tabular-nums">{{ totalFormatted }}</span>
    </div>

    <div class="stack-bar" v-if="items.length > 0">
      <span
        v-for="item in items"
        :key="item.name"
        class="stack-seg"
        :style="{ width: item.percent + '%', backgroundColor: item.color }"
        :title="`${item.name}: ${item.formatted} (${item.percent}%)`"
      ></span>
    </div>

    <div v-if="items.length > 0" class="node-list">
      <div v-for="item in items" :key="item.name" class="node-row">
        <span class="node-dot" :style="{ backgroundColor: item.color }"></span>
        <span class="node-name" :title="item.name">{{ item.name }}</span>
        <span class="node-tag" :class="item.isDirect ? 'direct' : 'proxy'">
          {{ item.isDirect ? '直连' : '代理' }}
        </span>
        <span class="node-val tabular-nums">{{ item.formatted }}</span>
        <span class="node-pct tabular-nums">{{ item.percent }}%</span>
      </div>
    </div>
    <div v-else class="empty-state">今日暂无节点流量记录</div>
  </div>
</template>

<script setup lang="ts">
import { computed, watch } from 'vue'

const props = defineProps<{
  stats: any
  isFake?: boolean
}>()

const PALETTE = [
  '#38bdf8',
  '#818cf8',
  '#34d399',
  '#fbbf24',
  '#f472b6',
  '#fb923c',
  '#22d3ee',
  '#a78bfa',
  '#4ade80',
  '#f87171',
]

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

const isDirectName = (name: string) => {
  const lower = name.toLowerCase()
  return lower === 'direct' || lower === 'ua3f'
}

const rawRows = computed(() => {
  const data = props.stats
  if (!data) return []

  if (Array.isArray(data.node_stats)) {
    return data.node_stats.map((item: any) => ({
      name: String(item.node_name || 'UNKNOWN'),
      value: Number(item.total || 0),
    }))
  }

  if (Array.isArray(data.node_distribution)) {
    return data.node_distribution.map((item: any) => ({
      name: String(item.name || 'UNKNOWN'),
      value: Number(item.up_value || 0) + Number(item.down_value || 0),
    }))
  }

  return []
})

const totalBytes = computed(() => rawRows.value.reduce((acc, r) => acc + r.value, 0))
const totalFormatted = computed(() => formatBytes(totalBytes.value))

const items = computed(() => {
  const total = totalBytes.value
  return rawRows.value
    .slice()
    .sort((a, b) => b.value - a.value)
    .map((row) => ({
      name: row.name,
      value: row.value,
      formatted: formatBytes(row.value),
      percent: total > 0 ? Math.round((row.value / total) * 100) : 0,
      color: hashColor(row.name),
      isDirect: isDirectName(row.name),
    }))
})

watch(
  items,
  (list) => {
    const colorMap: Record<string, string> = {}
    for (const item of list) {
      colorMap[item.name] = item.color
    }
    try {
      localStorage.setItem('flow_node_colors', JSON.stringify(colorMap))
    } catch {
      // ignore storage errors
    }
  },
  { immediate: true }
)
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

.total-badge {
  font-size: 12px;
  font-weight: 600;
  color: var(--accent);
  background: var(--surface-subtle);
  padding: 4px 10px;
  border-radius: 999px;
  white-space: nowrap;
}

.stack-bar {
  display: flex;
  width: 100%;
  height: 8px;
  border-radius: 999px;
  overflow: hidden;
  background: var(--surface-subtle);
}

.stack-seg {
  height: 100%;
  transition: width 0.4s ease;
}

.node-list {
  display: flex;
  flex-direction: column;
  gap: 9px;
  max-height: 220px;
  overflow-y: auto;
  padding-right: 4px;
}

.node-row {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
}

.node-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex-shrink: 0;
}

.node-name {
  flex: 1;
  min-width: 0;
  color: var(--text-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.node-tag {
  font-size: 10px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 999px;
  flex-shrink: 0;
}

.node-tag.proxy {
  background: rgba(56, 189, 248, 0.14);
  color: var(--accent);
}

.node-tag.direct {
  background: rgba(251, 191, 36, 0.16);
  color: var(--accent-amber);
}

.node-val {
  color: var(--text-secondary);
  font-size: 12px;
  white-space: nowrap;
}

.node-pct {
  color: var(--text-muted);
  font-size: 11px;
  width: 34px;
  text-align: right;
  flex-shrink: 0;
}

.empty-state {
  text-align: center;
  color: var(--text-muted);
  font-size: 13px;
  padding: 18px 0;
}
</style>
