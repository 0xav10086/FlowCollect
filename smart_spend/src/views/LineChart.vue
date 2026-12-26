<template>
  <div class="panel-card chart-panel">
    <div class="panel-header">
      <div>
        <h2>流量趋势</h2>
        <span class="panel-subtitle">{{ rangeSubtitle }}</span>
      </div>

      <div class="range-pills">
        <button
          v-for="opt in rangeOptions"
          :key="opt.value"
          class="range-pill"
          :class="{ active: currentRange === opt.value }"
          @click="selectRange(opt.value)"
        >
          {{ opt.label }}
        </button>
      </div>
    </div>

    <div class="chart-stage" ref="stageRef">
      <div ref="chartEl" class="echart-box"></div>
      <div v-if="!hasData && !loading" class="empty-overlay">
        暂无该时段的历史流量记录，等待客户端上报中…
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { useDark } from '@vueuse/core'
import * as echarts from 'echarts'
import { apiFetch } from '@/utils/http'

type RangeKey = '1h' | '24h' | '7d'

interface HistoryPoint {
  timestamp: number
  label: string
  proxy_up: number
  proxy_down: number
  direct_up: number
  direct_down: number
  total_up: number
  total_down: number
}

const isDark = useDark()
const currentRange = ref<RangeKey>('24h')
const points = ref<HistoryPoint[]>([])
const loading = ref(false)

const stageRef = ref<HTMLElement | null>(null)
const chartEl = ref<HTMLElement | null>(null)
let chart: echarts.ECharts | null = null
let resizeObserver: ResizeObserver | null = null
let pollTimer: number | null = null

const rangeOptions: { label: string; value: RangeKey; sub: string; pollMs: number }[] = [
  { label: '1H', value: '1h', sub: '近 1 小时（2 分钟粒度）', pollMs: 15_000 },
  { label: '24H', value: '24h', sub: '近 24 小时（1 小时粒度）', pollMs: 60_000 },
  { label: '7D', value: '7d', sub: '近 7 天（6 小时粒度）', pollMs: 60_000 },
]

const rangeSubtitle = computed(
  () => rangeOptions.find((o) => o.value === currentRange.value)?.sub || ''
)

const hasData = computed(() =>
  points.value.some((p) => p.total_up > 0 || p.total_down > 0)
)

const formatBytes = (bytes: number) => {
  if (!bytes || bytes <= 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(sizes.length - 1, Math.floor(Math.log(bytes) / Math.log(k)))
  return `${parseFloat((bytes / Math.pow(k, i)).toFixed(2))} ${sizes[i]}`
}

const renderChart = () => {
  if (!chart) return

  const dark = isDark.value
  const textColor = dark ? '#94a3b8' : '#475569'
  const splitColor = dark ? 'rgba(148, 163, 184, 0.12)' : 'rgba(15, 23, 42, 0.08)'
  const tooltipBg = dark ? 'rgba(9, 17, 40, 0.94)' : 'rgba(255, 255, 255, 0.96)'
  const tooltipBorder = dark ? 'rgba(56, 189, 248, 0.35)' : 'rgba(2, 132, 199, 0.25)'
  const tooltipText = dark ? '#f1f5f9' : '#0f172a'

  const labels = points.value.map((p) => p.label)
  const proxyDown = points.value.map((p) => p.proxy_down)
  const proxyUp = points.value.map((p) => p.proxy_up)
  const directTotal = points.value.map((p) => p.direct_up + p.direct_down)

  const option: echarts.EChartsOption = {
    backgroundColor: 'transparent',
    animationDuration: 450,
    grid: {
      top: 42,
      right: 18,
      bottom: 28,
      left: 66,
    },
    tooltip: {
      trigger: 'axis',
      backgroundColor: tooltipBg,
      borderColor: tooltipBorder,
      borderWidth: 1,
      textStyle: { color: tooltipText, fontSize: 12 },
      axisPointer: {
        type: 'line',
        lineStyle: { color: dark ? 'rgba(148,163,184,0.4)' : 'rgba(15,23,42,0.25)', type: 'dashed' },
      },
      formatter: (params: any) => {
        const list = Array.isArray(params) ? params : []
        if (list.length === 0) return ''
        const rows = list
          .map(
            (item: any) =>
              `<div style="display:flex;justify-content:space-between;gap:16px;margin-top:4px;">` +
              `<span>${item.marker}${item.seriesName}</span>` +
              `<strong style="font-variant-numeric:tabular-nums;">${formatBytes(Number(item.value || 0))}</strong>` +
              `</div>`
          )
          .join('')
        return `<div style="font-weight:600;margin-bottom:4px;">${list[0].axisValue}</div>${rows}`
      },
    },
    legend: {
      top: 4,
      right: 4,
      itemWidth: 12,
      itemHeight: 8,
      textStyle: { color: textColor, fontSize: 12 },
    },
    xAxis: {
      type: 'category',
      boundaryGap: false,
      data: labels,
      axisLine: { lineStyle: { color: splitColor } },
      axisTick: { show: false },
      axisLabel: { color: textColor, fontSize: 11 },
    },
    yAxis: {
      type: 'value',
      minInterval: 1,
      splitNumber: 4,
      splitLine: { lineStyle: { color: splitColor, type: 'dashed' } },
      axisLabel: {
        color: textColor,
        fontSize: 11,
        formatter: (val: number) => formatBytes(val),
      },
    },
    series: [
      {
        name: '代理下行',
        type: 'line',
        smooth: 0.35,
        showSymbol: false,
        symbolSize: 6,
        lineStyle: { width: 2.4, color: '#38bdf8' },
        itemStyle: { color: '#38bdf8' },
        areaStyle: {
          color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
            { offset: 0, color: 'rgba(56, 189, 248, 0.34)' },
            { offset: 1, color: 'rgba(56, 189, 248, 0.02)' },
          ]),
        },
        data: proxyDown,
      },
      {
        name: '代理上行',
        type: 'line',
        smooth: 0.35,
        showSymbol: false,
        symbolSize: 6,
        lineStyle: { width: 2, color: '#34d399' },
        itemStyle: { color: '#34d399' },
        areaStyle: {
          color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
            { offset: 0, color: 'rgba(52, 211, 153, 0.24)' },
            { offset: 1, color: 'rgba(52, 211, 153, 0.01)' },
          ]),
        },
        data: proxyUp,
      },
      {
        name: '直连流量',
        type: 'line',
        smooth: 0.35,
        showSymbol: false,
        symbolSize: 6,
        lineStyle: { width: 1.8, type: 'dashed', color: '#fbbf24' },
        itemStyle: { color: '#fbbf24' },
        areaStyle: {
          color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
            { offset: 0, color: 'rgba(251, 191, 36, 0.14)' },
            { offset: 1, color: 'rgba(251, 191, 36, 0.0)' },
          ]),
        },
        data: directTotal,
      },
    ],
  }

  chart.setOption(option, true)
}

const fetchHistory = async () => {
  loading.value = true
  try {
    const data = await apiFetch(`/api/history?range=${currentRange.value}`)
    points.value = Array.isArray(data?.points) ? data.points : []
  } catch (err) {
    console.error('Failed to fetch history:', err)
    points.value = []
  } finally {
    loading.value = false
    renderChart()
  }
}

const schedulePoll = () => {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
  const ms = rangeOptions.find((o) => o.value === currentRange.value)?.pollMs || 60_000
  pollTimer = window.setInterval(fetchHistory, ms)
}

const selectRange = (range: RangeKey) => {
  if (currentRange.value === range) return
  currentRange.value = range
  fetchHistory()
  schedulePoll()
}

watch(isDark, () => {
  renderChart()
})

onMounted(() => {
  if (chartEl.value) {
    chart = echarts.init(chartEl.value)
  }
  if (stageRef.value) {
    resizeObserver = new ResizeObserver(() => {
      chart?.resize()
    })
    resizeObserver.observe(stageRef.value)
  }
  fetchHistory()
  schedulePoll()
})

onUnmounted(() => {
  if (pollTimer) clearInterval(pollTimer)
  resizeObserver?.disconnect()
  chart?.dispose()
  chart = null
})
</script>

<style scoped>
.panel-card {
  border-radius: 16px;
  background: var(--card-bg);
  border: 1px solid var(--card-border);
  box-shadow: var(--card-shadow);
  backdrop-filter: blur(14px);
  padding: 20px;
}

.chart-panel {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 460px;
}

.panel-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  margin-bottom: 12px;
  flex-wrap: wrap;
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

.range-pills {
  display: inline-flex;
  padding: 3px;
  border-radius: 10px;
  background: var(--surface-subtle);
  border: 1px solid var(--card-border);
  gap: 2px;
}

.range-pill {
  padding: 5px 12px;
  border-radius: 7px;
  border: none;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  transition: background 0.15s ease, color 0.15s ease;
}

.range-pill:hover {
  color: var(--text-primary);
}

.range-pill.active {
  background: linear-gradient(135deg, var(--accent), var(--accent-indigo));
  color: #fff;
}

.chart-stage {
  position: relative;
  flex: 1;
  min-height: 360px;
  width: 100%;
}

.echart-box {
  width: 100%;
  height: 100%;
  min-height: 360px;
}

.empty-overlay {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 13px;
  color: var(--text-muted);
  pointer-events: none;
}

@media (max-width: 640px) {
  .chart-panel {
    min-height: 360px;
    padding: 16px;
  }
  .chart-stage,
  .echart-box {
    min-height: 270px;
  }
}
</style>
