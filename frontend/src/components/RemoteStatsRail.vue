<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Activity, LoaderCircle } from 'lucide-vue-next'
import { model } from '../../wailsjs/go/models'
import { SessionStats } from '../../wailsjs/go/main/App'
import { errorText } from '../lib/api'

const props = defineProps<{
  sessionId: string
  active: boolean
  enabled: boolean
}>()

const POLL_MS = 2500

const snapshot = ref<model.RemoteStats | null>(null)
const cpuPercent = ref<number | null>(null)
const uploadRate = ref<number | null>(null)
const downloadRate = ref<number | null>(null)
const loading = ref(false)
const error = ref('')

let previous: model.RemoteStats | null = null
let pollTimer: number | null = null
let pollGeneration = 0

const memoryPercent = computed(() => ratio(snapshot.value?.memoryUsed, snapshot.value?.memoryTotal))
const diskPercent = computed(() => ratio(snapshot.value?.diskUsed, snapshot.value?.diskTotal))
const diskAvailable = computed(() => {
  const current = snapshot.value
  return current ? Math.max(0, Number(current.diskTotal) - Number(current.diskUsed)) : null
})

function ratio(value?: number, total?: number): number | null {
  const current = Number(value)
  const maximum = Number(total)
  if (!Number.isFinite(current) || !Number.isFinite(maximum) || maximum <= 0) return null
  return Math.min(100, Math.max(0, (current / maximum) * 100))
}

function formatPercent(value: number | null): string {
  return value === null ? '--' : `${value.toFixed(value >= 10 ? 0 : 1)}%`
}

function formatBytes(value: number | null, perSecond = false): string {
  if (value === null || !Number.isFinite(value)) return '--'
  const units = ['B', 'K', 'M', 'G', 'T']
  let amount = Math.max(0, value)
  let unit = 0
  while (amount >= 1024 && unit < units.length - 1) {
    amount /= 1024
    unit++
  }
  const digits = amount >= 100 ? 0 : amount >= 10 ? 1 : 2
  return `${amount.toFixed(digits)}${units[unit]}${perSecond ? '/s' : ''}`
}

function memoryTitle(): string {
  const current = snapshot.value
  if (!current) return error.value || '正在读取远程内存'
  return `已用 ${formatBytes(Number(current.memoryUsed))} / 总计 ${formatBytes(Number(current.memoryTotal))}`
}

function diskTitle(): string {
  const current = snapshot.value
  if (!current) return error.value || '正在读取根分区'
  return `可用 ${formatBytes(diskAvailable.value)} / 总计 ${formatBytes(Number(current.diskTotal))}`
}

function applySample(current: model.RemoteStats) {
  if (previous) {
    const elapsed = (Number(current.sampledAt) - Number(previous.sampledAt)) / 1000
    const totalDelta = Number(current.cpuTotal) - Number(previous.cpuTotal)
    const idleDelta = Number(current.cpuIdle) - Number(previous.cpuIdle)
    if (totalDelta > 0 && idleDelta >= 0) {
      cpuPercent.value = Math.min(100, Math.max(0, ((totalDelta - idleDelta) / totalDelta) * 100))
    }
    if (elapsed > 0) {
      downloadRate.value = Math.max(0, (Number(current.networkRxBytes) - Number(previous.networkRxBytes)) / elapsed)
      uploadRate.value = Math.max(0, (Number(current.networkTxBytes) - Number(previous.networkTxBytes)) / elapsed)
    }
  }
  previous = current
  snapshot.value = current
}

function stopPolling() {
  pollGeneration++
  if (pollTimer !== null) window.clearTimeout(pollTimer)
  pollTimer = null
}

async function poll(generation: number) {
  if (generation !== pollGeneration || !props.enabled || !props.active) return
  if (!snapshot.value) loading.value = true
  try {
    const current = await SessionStats(props.sessionId)
    if (generation !== pollGeneration) return
    applySample(current)
    error.value = ''
  } catch (e) {
    if (generation !== pollGeneration) return
    error.value = errorText(e)
  } finally {
    if (generation !== pollGeneration) return
    loading.value = false
    pollTimer = window.setTimeout(() => void poll(generation), POLL_MS)
  }
}

function restartPolling() {
  stopPolling()
  previous = null
  snapshot.value = null
  cpuPercent.value = null
  uploadRate.value = null
  downloadRate.value = null
  error.value = ''
  loading.value = false
  if (!props.enabled || !props.active || !props.sessionId) return
  const generation = pollGeneration
  void poll(generation)
}

watch(() => [props.sessionId, props.active, props.enabled], restartPolling, { immediate: true })

// 窗口不可见时不采样：每次采样都会在远端跑一遍探测命令，
// 应用挂在后台时没必要每 2.5 秒敲一次 SSH。
function onVisibilityChange() {
  if (document.hidden) {
    stopPolling()
    loading.value = false
    return
  }
  restartPolling()
}

onMounted(() => window.addEventListener('visibilitychange', onVisibilityChange))
onBeforeUnmount(() => {
  window.removeEventListener('visibilitychange', onVisibilityChange)
  stopPolling()
})
</script>

<template>
  <aside class="remote-stats" aria-label="远程主机状态" :title="error || '远程主机状态'">
    <header class="stats-head" :class="{ error }">
      <LoaderCircle v-if="loading && !snapshot" class="spin" :size="15" />
      <Activity v-else :size="15" />
      <span class="status-dot"></span>
    </header>

    <div class="stat" :title="snapshot ? `${snapshot.cpuCores} 个逻辑 CPU` : error || '正在读取 CPU 核数'">
      <span>核心</span>
      <strong class="tone-blue">{{ snapshot?.cpuCores || '--' }}</strong>
    </div>
    <div class="stat" :title="`上行速率 ${formatBytes(uploadRate, true)}`">
      <span>上行</span>
      <strong class="tone-orange">{{ formatBytes(uploadRate, true) }}</strong>
    </div>
    <div class="stat" :title="`下行速率 ${formatBytes(downloadRate, true)}`">
      <span>下行</span>
      <strong class="tone-green">{{ formatBytes(downloadRate, true) }}</strong>
    </div>
    <div class="stat" :title="`CPU 使用率 ${formatPercent(cpuPercent)}`">
      <span>CPU</span>
      <strong class="tone-red">{{ formatPercent(cpuPercent) }}</strong>
    </div>
    <div class="stat" :title="memoryTitle()">
      <span>内存</span>
      <strong class="tone-pink">{{ snapshot ? formatBytes(Number(snapshot.memoryUsed)) : '--' }}</strong>
      <small v-if="memoryPercent !== null">{{ formatPercent(memoryPercent) }}</small>
    </div>
    <div class="stat" :title="diskTitle()">
      <span>磁盘</span>
      <strong class="tone-teal">{{ formatBytes(diskAvailable) }}</strong>
      <small v-if="diskPercent !== null">已用 {{ formatPercent(diskPercent) }}</small>
    </div>
  </aside>
</template>

<style scoped>
.remote-stats {
  width: 54px;
  min-width: 54px;
  height: 100%;
  overflow-x: hidden;
  overflow-y: auto;
  scrollbar-width: none;
  background: var(--panel-2);
  border-left: 1px solid var(--border);
  color: var(--muted);
}

.remote-stats::-webkit-scrollbar {
  display: none;
}

.stats-head {
  position: sticky;
  top: 0;
  z-index: 1;
  height: 34px;
  display: grid;
  place-items: center;
  color: var(--muted-strong);
  background: var(--panel-2);
  border-bottom: 1px solid var(--border);
}

.stats-head.error {
  color: var(--danger);
}

.status-dot {
  position: absolute;
  right: 8px;
  bottom: 6px;
  width: 5px;
  height: 5px;
  background: var(--ok);
  border: 1px solid var(--panel-2);
  border-radius: 50%;
}

.stats-head.error .status-dot {
  background: var(--danger);
}

.stat {
  min-height: 52px;
  display: flex;
  align-items: center;
  flex-direction: column;
  gap: 3px;
  padding: 5px 4px;
  border-bottom: 1px solid var(--border);
}

.stat > span {
  height: 13px;
  font-size: 9.5px;
  line-height: 13px;
  white-space: nowrap;
}

.stat strong {
  width: 44px;
  height: 25px;
  display: grid;
  place-items: center;
  overflow: hidden;
  border-radius: 4px;
  color: #fff;
  font-family: Menlo, Monaco, monospace;
  font-size: 8.5px;
  font-weight: 500;
  letter-spacing: 0;
  white-space: nowrap;
}

.stat small {
  height: 10px;
  margin-top: -1px;
  font-size: 8px;
  line-height: 10px;
  white-space: nowrap;
}

.tone-blue { background: #6689df; }
.tone-orange { background: #e8a04b; }
.tone-green { background: #51ad73; }
.tone-red { background: #c95151; }
.tone-pink { background: #df6b7c; }
.tone-teal { background: #55aaa5; }

.spin {
  animation: spin 0.9s linear infinite;
}

@keyframes spin {
  to { transform: rotate(360deg); }
}
</style>
