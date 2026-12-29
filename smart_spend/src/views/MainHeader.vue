<template>
  <header class="main-header">
    <div class="brand">
      <div class="brand-logo" aria-hidden="true">
        <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2">
          <polyline points="22 12 18 12 15 21 9 3 6 12 2 12" />
        </svg>
      </div>
      <div class="brand-text">
        <h1>FlowCollect Dashboard</h1>
        <div class="status-row">
          <span class="status-pill" :class="isFake ? 'demo' : 'live'">
            <span class="status-dot"></span>
            {{ isFake ? 'Demo 演示数据' : 'Live 实时' }}
          </span>
          <span v-if="lastUpdated" class="updated-at tabular-nums">更新于 {{ lastUpdated }}</span>
        </div>
      </div>
    </div>

    <div class="action-group">
      <button class="pill-btn primary" @click="dialogVisible = true">
        <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2">
          <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
          <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
        </svg>
        <span>订阅与更新</span>
      </button>

      <button class="icon-btn" :class="{ spinning: loading }" @click="$emit('refresh')" title="立即刷新">
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2">
          <polyline points="23 4 23 10 17 10" />
          <polyline points="1 20 1 14 7 14" />
          <path d="M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15" />
        </svg>
      </button>

      <button class="icon-btn" @click="toggleTheme()" :title="isDark ? '切换浅色模式' : '切换深色模式'">
        <svg v-if="isDark" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2">
          <circle cx="12" cy="12" r="5" />
          <line x1="12" y1="1" x2="12" y2="3" />
          <line x1="12" y1="21" x2="12" y2="23" />
          <line x1="4.22" y1="4.22" x2="5.64" y2="5.64" />
          <line x1="18.36" y1="18.36" x2="19.78" y2="19.78" />
          <line x1="1" y1="12" x2="3" y2="12" />
          <line x1="21" y1="12" x2="23" y2="12" />
          <line x1="4.22" y1="19.78" x2="5.64" y2="18.36" />
          <line x1="18.36" y1="5.64" x2="19.78" y2="4.22" />
        </svg>
        <svg v-else viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2">
          <path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z" />
        </svg>
      </button>

      <button class="icon-btn" @click="goToGithub" title="GitHub">
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2">
          <path d="M9 19c-5 1.5-5-2.5-7-3m14 6v-3.87a3.37 3.37 0 0 0-.94-2.61c3.14-.35 6.44-1.54 6.44-7A5.44 5.44 0 0 0 20 4.77 5.07 5.07 0 0 0 19.91 1S18.73.65 16 2.48a13.38 13.38 0 0 0-7 0C6.27.65 5.09 1 5.09 1A5.07 5.07 0 0 0 5 4.77a5.44 5.44 0 0 0-1.5 3.78c0 5.42 3.3 6.61 6.44 7A3.37 3.37 0 0 0 9 18.13V22" />
        </svg>
      </button>

      <button class="icon-btn danger" @click="handleLogout" title="退出登录">
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2">
          <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
          <polyline points="16 17 21 12 16 7" />
          <line x1="21" y1="12" x2="9" y2="12" />
        </svg>
      </button>
    </div>

    <el-dialog v-model="dialogVisible" title="订阅链接与云端更新" width="460px" append-to-body>
      <div class="dialog-body">
        <p class="dialog-tip">链接会自动附带当前登录凭证写入剪贴板（不在界面中明文回显）。</p>

        <template v-if="deviceTemplateList.length > 0">
          <div class="section-label">分设备专属订阅（独立 device-id）</div>
          <div class="device-tpl-list">
            <div v-for="tpl in deviceTemplateList" :key="tpl.output" class="device-tpl-row">
              <div class="device-tpl-info">
                <span class="device-tpl-id">{{ tpl.device_id || tpl.output }}</span>
                <span class="profile-badge" :class="tpl.profile === 'android' ? 'android' : 'desktop'">
                  {{ tpl.profile === 'android' ? 'Android' : tpl.profile === 'desktop' ? 'Desktop' : (tpl.profile || 'Default') }}
                </span>
              </div>
              <el-button size="small" type="success" plain @click="copyTemplateUrl(tpl.output, tpl.device_id || tpl.output)">
                复制
              </el-button>
            </div>
          </div>

          <div class="dialog-divider"></div>
          <div class="section-label">通用模板</div>
          <div class="quick-btn-row">
            <el-button class="flex-btn" plain @click="copyLink('desktop')">
              母模板（{{ desktopFile }}）
            </el-button>
            <el-button class="flex-btn" plain @click="copyLink('dynamic')">
              动态订阅（/sub）
            </el-button>
          </div>
        </template>

        <template v-else>
          <el-button class="full-btn" type="success" @click="copyLink('desktop')">
            复制桌面端订阅（{{ desktopFile }}）
          </el-button>
          <el-button class="full-btn" type="success" plain @click="copyLink('android')">
            复制 Android 端订阅（{{ androidFile }}）
          </el-button>
          <el-button class="full-btn" plain @click="copyLink('dynamic')">
            复制动态拼接订阅（/sub）
          </el-button>
        </template>

        <div class="dialog-divider"></div>

        <el-button class="full-btn" type="primary" :loading="updating" @click="triggerUpdate">
          触发云端节点与规则集更新
        </el-button>
      </div>
    </el-dialog>
  </header>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { useRouter } from 'vue-router'
import { useDark, useToggle } from '@vueuse/core'
import { ElMessage, ElMessageBox } from 'element-plus'
import { apiPost } from '@/utils/http'

interface DeviceTemplateItem {
  output: string
  profile: string
  device_id: string
}

const props = defineProps<{
  isFake?: boolean
  mainSubFile?: string
  deviceTemplates?: DeviceTemplateItem[]
  lastUpdated?: string
  loading?: boolean
}>()

defineEmits<{
  (e: 'refresh'): void
}>()

const router = useRouter()
const isDark = useDark()
const toggleTheme = useToggle(isDark)

const dialogVisible = ref(false)
const updating = ref(false)

const desktopFile = computed(() => (props.mainSubFile || 'PowerBy0xav10086').trim())
const androidFile = computed(() => `${desktopFile.value}-android`)
const deviceTemplateList = computed(() =>
  Array.isArray(props.deviceTemplates) ? props.deviceTemplates : []
)

const getSubBaseUrl = () => {
  const configured = (import.meta.env.VITE_SUB_BASE_URL as string) || ''
  if (configured) {
    return configured.replace(/\/+$/, '')
  }
  return window.location.origin
}

const encodeTemplatePath = (relPath: string) =>
  relPath
    .split('/')
    .filter(Boolean)
    .map(encodeURIComponent)
    .join('/')

const copyToClipboard = async (url: string, label: string) => {
  try {
    await navigator.clipboard.writeText(url)
    ElMessage.success(`${label}已复制到剪贴板（凭证已隐藏）`)
    dialogVisible.value = false
  } catch {
    ElMessage.error('复制失败，请检查浏览器剪贴板权限')
  }
}

const copyTemplateUrl = async (output: string, labelName: string) => {
  const token = localStorage.getItem('token') || ''
  if (!token) {
    ElMessage.error('请先登录后再复制订阅链接')
    router.push('/')
    return
  }
  const base = getSubBaseUrl()
  const encodedPath = encodeTemplatePath(output)
  const url = `${base}/templates/${encodedPath}?token=${encodeURIComponent(token)}`
  await copyToClipboard(url, `${labelName} 订阅链接`)
}

const copyLink = async (kind: 'desktop' | 'android' | 'dynamic') => {
  const token = localStorage.getItem('token') || ''
  if (!token) {
    ElMessage.error('请先登录后再复制订阅链接')
    router.push('/')
    return
  }

  const base = getSubBaseUrl()
  const encodedToken = encodeURIComponent(token)
  let url = ''
  let label = ''

  if (kind === 'desktop') {
    url = `${base}/templates/${encodeTemplatePath(desktopFile.value)}?token=${encodedToken}`
    label = '桌面端订阅链接'
  } else if (kind === 'android') {
    url = `${base}/templates/${encodeTemplatePath(androidFile.value)}?token=${encodedToken}`
    label = 'Android 端订阅链接'
  } else {
    url = `${base}/sub?token=${encodedToken}`
    label = '动态订阅链接'
  }

  await copyToClipboard(url, label)
}

const triggerUpdate = async () => {
  try {
    await ElMessageBox.confirm(
      '此操作将在服务端后台抓取最新节点并重编规则集，确认继续？',
      '触发更新',
      { confirmButtonText: '确定', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }

  updating.value = true
  try {
    const data = await apiPost('/api/trigger-update', {})
    ElMessage.success(data?.message || '更新任务已在后台触发')
    dialogVisible.value = false
  } catch (error: any) {
    ElMessage.error(error?.message || '触发失败，请检查登录状态或服务端日志')
  } finally {
    updating.value = false
  }
}

const handleLogout = () => {
  localStorage.removeItem('token')
  router.push('/')
}

const goToGithub = () => {
  window.open('https://github.com/0xav10086/FlowCollect', '_blank')
}
</script>

<style scoped>
.main-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 16px;
  flex-wrap: wrap;
}

.brand {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}

.brand-logo {
  width: 40px;
  height: 40px;
  border-radius: 12px;
  background: linear-gradient(135deg, var(--accent), var(--accent-indigo));
  color: #fff;
  display: flex;
  align-items: center;
  justify-content: center;
  box-shadow: 0 6px 18px rgba(56, 189, 248, 0.3);
  flex-shrink: 0;
}

.brand-text h1 {
  margin: 0;
  font-size: 20px;
  font-weight: 700;
  letter-spacing: -0.02em;
  color: var(--text-primary);
  line-height: 1.25;
}

.status-row {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 3px;
  flex-wrap: wrap;
}

.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 2px 9px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
}

.status-pill.live {
  background: rgba(52, 211, 153, 0.14);
  color: var(--accent-emerald);
}

.status-pill.demo {
  background: rgba(251, 191, 36, 0.16);
  color: var(--accent-amber);
}

.status-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
  animation: pulse 2s ease-in-out infinite;
}

.updated-at {
  font-size: 11px;
  color: var(--text-muted);
}

.action-group {
  display: flex;
  align-items: center;
  gap: 8px;
}

.pill-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 8px 14px;
  border-radius: 10px;
  border: 1px solid transparent;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: transform 0.15s ease, opacity 0.15s ease, box-shadow 0.15s ease;
}

.pill-btn.primary {
  background: linear-gradient(135deg, var(--accent), var(--accent-indigo));
  color: #fff;
  box-shadow: 0 4px 14px rgba(56, 189, 248, 0.25);
}

.pill-btn:hover {
  transform: translateY(-1px);
  opacity: 0.94;
}

.icon-btn {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  border: 1px solid var(--card-border);
  background: var(--card-bg);
  color: var(--text-secondary);
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: background 0.15s ease, color 0.15s ease, border-color 0.15s ease;
  backdrop-filter: blur(12px);
}

.icon-btn:hover {
  background: var(--card-bg-hover);
  color: var(--text-primary);
}

.icon-btn.danger:hover {
  color: var(--accent-rose);
  border-color: rgba(251, 113, 133, 0.35);
}

.icon-btn.spinning svg {
  animation: spin 0.9s linear infinite;
}

.dialog-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.dialog-tip {
  margin: 0 0 4px;
  font-size: 12px;
  color: #64748b;
  line-height: 1.5;
}

.dialog-divider {
  height: 1px;
  background: rgba(148, 163, 184, 0.25);
  margin: 4px 0;
}

.full-btn {
  width: 100%;
  margin-left: 0 !important;
}

.section-label {
  font-size: 12px;
  font-weight: 600;
  color: #475569;
}

.device-tpl-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 240px;
  overflow-y: auto;
}

.device-tpl-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 10px;
  border-radius: 8px;
  border: 1px solid rgba(148, 163, 184, 0.25);
  background: rgba(148, 163, 184, 0.06);
}

.device-tpl-info {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.device-tpl-id {
  font-size: 13px;
  font-weight: 500;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.profile-badge {
  font-size: 10px;
  font-weight: 600;
  padding: 1px 7px;
  border-radius: 999px;
  flex-shrink: 0;
}

.profile-badge.android {
  background: rgba(52, 211, 153, 0.16);
  color: #059669;
}

.profile-badge.desktop {
  background: rgba(56, 189, 248, 0.16);
  color: #0284c7;
}

.quick-btn-row {
  display: flex;
  gap: 8px;
}

.flex-btn {
  flex: 1;
  margin-left: 0 !important;
}

@keyframes pulse {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.4; }
}

@keyframes spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}

@media (max-width: 640px) {
  .pill-btn span {
    display: none;
  }
  .pill-btn {
    padding: 8px 10px;
  }
}
</style>
