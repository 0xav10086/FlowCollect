<template>
  <div class="kpi-card">
    <div class="kpi-meta">
      <div class="kpi-title" :title="title">{{ title }}</div>
      <div class="kpi-value tabular-nums">{{ value }}</div>
      <div v-if="subtitle" class="kpi-subtitle tabular-nums" :title="subtitle">{{ subtitle }}</div>
    </div>

    <div class="kpi-ring">
      <svg viewBox="0 0 36 36" :class="['circular-chart', color]">
        <path class="circle-bg" :d="circlePath" />
        <path
          class="circle"
          :stroke-dasharray="`${clampedPercent}, 100`"
          :d="circlePath"
        />
        <text x="18" y="20.6" class="percentage tabular-nums">{{ clampedPercent }}%</text>
      </svg>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'

interface Props {
  title: string
  value: string
  subtitle?: string
  percentage: number
  color: 'pink' | 'blue' | 'orange' | 'emerald'
}

const props = defineProps<Props>()

const clampedPercent = computed(() => {
  const val = Number.isFinite(props.percentage) ? Math.round(props.percentage) : 0
  return Math.max(0, Math.min(100, val))
})

const circlePath =
  'M18 2.0845 a 15.9155 15.9155 0 0 1 0 31.831 a 15.9155 15.9155 0 0 1 0 -31.831'
</script>

<style scoped>
.kpi-card {
  border-radius: 16px;
  background: var(--card-bg);
  border: 1px solid var(--card-border);
  box-shadow: var(--card-shadow);
  backdrop-filter: blur(14px);
  padding: 18px 20px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  min-width: 0;
  transition: transform 0.18s ease, background 0.18s ease;
}

.kpi-card:hover {
  transform: translateY(-2px);
  background: var(--card-bg-hover);
}

.kpi-meta {
  min-width: 0;
  flex: 1;
}

.kpi-title {
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 0.04em;
  text-transform: uppercase;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.kpi-value {
  margin-top: 6px;
  color: var(--text-primary);
  font-size: 24px;
  font-weight: 700;
  line-height: 1.2;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.kpi-subtitle {
  margin-top: 5px;
  font-size: 12px;
  color: var(--text-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.kpi-ring {
  width: 62px;
  height: 62px;
  flex-shrink: 0;
}

.circular-chart {
  display: block;
  width: 100%;
  height: 100%;
}

.circle-bg {
  fill: none;
  stroke: var(--surface-subtle);
  stroke-width: 2.4;
}

.circle {
  fill: none;
  stroke-width: 2.6;
  stroke-linecap: round;
  transition: stroke-dasharray 0.5s ease;
}

.circular-chart.orange .circle { stroke: #fbbf24; }
.circular-chart.blue .circle { stroke: #38bdf8; }
.circular-chart.pink .circle { stroke: #f472b6; }
.circular-chart.emerald .circle { stroke: #34d399; }

.percentage {
  fill: var(--text-primary);
  font-size: 8px;
  font-weight: 600;
  text-anchor: middle;
}
</style>
