<template>
  <div class="app-shell" :class="{ 'light-mode': !isDark }">
    <div class="app-inner">
      <MainHeader
        :is-fake="isFake"
        :main-sub-file="mainSubFile"
        :last-updated="lastUpdated"
        :loading="loading"
        @refresh="fetchStats"
      />

      <StatsOverview :stats="stats" :is-fake="isFake" />

      <main class="dashboard-grid">
        <section class="grid-main">
          <LineChart />
        </section>

        <aside class="grid-side">
          <FlowDistribution :stats="stats" :is-fake="isFake" />
          <EquipmentStatus :stats="stats" :is-fake="isFake" />
        </aside>
      </main>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onUnmounted } from 'vue'
import { useDark } from '@vueuse/core'
import { apiFetch } from '@/utils/http'
import MainHeader from '@/views/MainHeader.vue'
import StatsOverview from '@/views/StatsOverview.vue'
import LineChart from '@/views/LineChart.vue'
import FlowDistribution from '@/views/FlowDistribution.vue'
import EquipmentStatus from '@/views/EquipmentStatus.vue'

const isDark = useDark()
const stats = ref<any>(null)
const isFake = ref(false)
const mainSubFile = ref('PowerBy0xav10086')
const lastUpdated = ref('')
const loading = ref(false)

let pollTimer: number | null = null

const fetchStats = async () => {
  if (loading.value) return
  loading.value = true
  try {
    const data = await apiFetch('/api/stats')
    stats.value = data
    isFake.value = false
    if (data?.main_sub_file) {
      mainSubFile.value = String(data.main_sub_file)
    }
  } catch {
    try {
      const fakeData = await apiFetch('/api/fake/stats')
      stats.value = fakeData
      isFake.value = true
    } catch (err) {
      console.error('Failed to fetch dashboard stats:', err)
    }
  } finally {
    lastUpdated.value = new Date().toLocaleTimeString('zh-CN', { hour12: false })
    loading.value = false
  }
}

onMounted(() => {
  fetchStats()
  pollTimer = window.setInterval(fetchStats, 10_000)
})

onUnmounted(() => {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
})
</script>

<style scoped>
.app-shell {
  --bg-canvas: radial-gradient(circle at 15% 15%, #0f2152 0%, #07112e 45%, #04091b 100%);
  --card-bg: rgba(13, 24, 54, 0.72);
  --card-bg-hover: rgba(18, 33, 72, 0.84);
  --card-border: rgba(148, 163, 184, 0.14);
  --card-shadow: 0 12px 32px rgba(2, 6, 23, 0.4);
  --surface-subtle: rgba(148, 163, 184, 0.08);
  --text-primary: #f1f5f9;
  --text-secondary: #94a3b8;
  --text-muted: #64748b;
  --accent: #38bdf8;
  --accent-indigo: #6366f1;
  --accent-emerald: #34d399;
  --accent-amber: #fbbf24;
  --accent-rose: #fb7185;

  min-height: 100vh;
  width: 100%;
  background: var(--bg-canvas);
  color: var(--text-primary);
  transition: background 0.25s ease, color 0.25s ease;
}

.app-shell.light-mode {
  --bg-canvas: linear-gradient(135deg, #f1f5f9 0%, #e2e8f0 50%, #eef2ff 100%);
  --card-bg: rgba(255, 255, 255, 0.86);
  --card-bg-hover: rgba(255, 255, 255, 0.96);
  --card-border: rgba(15, 23, 42, 0.08);
  --card-shadow: 0 8px 24px rgba(15, 23, 42, 0.06);
  --surface-subtle: rgba(15, 23, 42, 0.05);
  --text-primary: #0f172a;
  --text-secondary: #475569;
  --text-muted: #64748b;
  --accent: #0284c7;
  --accent-indigo: #4f46e5;
  --accent-emerald: #059669;
  --accent-amber: #d97706;
  --accent-rose: #e11d48;
}

.app-inner {
  max-width: 1480px;
  margin: 0 auto;
  padding: 20px 24px 32px;
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.dashboard-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.85fr) minmax(360px, 1fr);
  gap: 20px;
  align-items: start;
}

.grid-main {
  min-width: 0;
}

.grid-side {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 20px;
}

@media (max-width: 1120px) {
  .dashboard-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 640px) {
  .app-inner {
    padding: 14px 14px 24px;
    gap: 14px;
  }
}
</style>
