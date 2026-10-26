<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ArrowDown, ArrowUp, ChevronLeft, ChevronsRight, Clock3, Cpu, HardDrive, LoaderCircle, MemoryStick, Wifi } from 'lucide-vue-next'
import { model } from '../../wailsjs/go/models'
import { SessionStats } from '../../wailsjs/go/main/App'
import { errorText } from '../lib/api'

const props = defineProps<{
  sessionId: string
  active: boolean
  enabled: boolean
  collapsed?: boolean
}>()

const emit = defineEmits<{ (event: 'toggle'): void }>()

const POLL_MS = 2500

const snapshot = ref<model.RemoteStats | null>(null)
const cpuPercent = ref<number | null>(null)
const uploadRate = ref<number | null>(null)
const downloadRate = ref<number | null>(null)
const loading = ref(false)
const error = ref('')
const cpuSamples = ref<number[]>([])
const networkSamples = ref<number[]>([])

let previous: model.RemoteStats | null = null
let pollTimer: number | null = null
let pollGeneration = 0

const memoryPercent = computed(() => ratio(snapshot.value?.memoryUsed, snapshot.value?.memoryTotal))
const diskPercent = computed(() => ratio(snapshot.value?.diskUsed, snapshot.value?.diskTotal))
const diskAvailable = computed(() => {
  const current = snapshot.value
  return current ? Math.max(0, Number(current.diskTotal) - Number(current.diskUsed)) : null
})
const uptime = computed(() => {
  const seconds = snapshot.value?.uptimeSec
  if (seconds === undefined || seconds < 0) return { days: '--', time: '--:--' }
  const hours = Math.floor(seconds / 3600) % 24
  const minutes = Math.floor(seconds / 60) % 60
  return { days: `${Math.floor(seconds / 86400)} 天`, time: `${String(hours).padStart(2, '0')}:${String(minutes).padStart(2, '0')}` }
})

function sparkline(samples: number[], maximum = 100): string {
  return samples.map((value, index) => `${(index / 23) * 48},${22 - Math.min(1, value / maximum) * 19}`).join(' ')
}

const cpuLine = computed(() => sparkline(cpuSamples.value))
const networkLine = computed(() => sparkline(networkSamples.value, Math.max(1, ...networkSamples.value)))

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
  if (cpuPercent.value !== null) cpuSamples.value = [...cpuSamples.value, cpuPercent.value].slice(-24)
  if (downloadRate.value !== null) networkSamples.value = [...networkSamples.value, downloadRate.value + (uploadRate.value ?? 0)].slice(-24)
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
  cpuSamples.value = []
  networkSamples.value = []
  loading.value = false
  if (!props.enabled || !props.active || !props.sessionId || document.hidden) return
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
  <aside class="remote-stats" :class="{ collapsed }" aria-label="远程主机状态">
    <header class="stats-head">
      <button type="button" :title="collapsed ? '展开主机状态' : '收起主机状态'" :aria-label="collapsed ? '展开主机状态' : '收起主机状态'" :aria-expanded="!collapsed" @click="emit('toggle')">
        <ChevronLeft v-if="collapsed" :size="17" />
        <ChevronsRight v-else :size="17" />
      </button>
    </header>
    <div v-show="!collapsed" class="stats-content">
      <p v-if="error" class="stats-error" role="status" :title="error">读取失败</p>
      <div class="stat tone-blue" :title="error || `CPU 使用率 ${formatPercent(cpuPercent)} · ${snapshot?.cpuCores || '--'} 核`">
        <LoaderCircle v-if="loading && !snapshot" class="spin stat-icon" :size="21" />
        <Cpu v-else class="stat-icon" :size="21" />
        <span>CPU</span>
        <strong>{{ formatPercent(cpuPercent) }}</strong>
        <svg class="sparkline" viewBox="0 0 48 25" aria-hidden="true">
          <polygon v-if="cpuSamples.length > 1" :points="`0,25 ${cpuLine} ${((cpuSamples.length - 1) / 23) * 48},25`" />
          <polyline :points="cpuLine" />
        </svg>
      </div>
      <div class="stat tone-purple" :title="memoryTitle()">
        <MemoryStick class="stat-icon" :size="21" />
        <span>内存</span>
        <strong>{{ snapshot ? formatBytes(Number(snapshot.memoryUsed)) : '--' }}</strong>
        <div class="stat-meter" :aria-label="`内存使用率 ${formatPercent(memoryPercent)}`"><i :style="{ width: `${memoryPercent ?? 0}%` }"></i></div>
        <small>{{ formatPercent(memoryPercent) }}</small>
      </div>
      <div class="stat tone-green" :title="diskTitle()">
        <HardDrive class="stat-icon" :size="21" />
        <span>磁盘</span>
        <strong>{{ formatBytes(diskAvailable) }}</strong>
        <div class="stat-meter" :aria-label="`磁盘使用率 ${formatPercent(diskPercent)}`"><i :style="{ width: `${diskPercent ?? 0}%` }"></i></div>
        <small>可用空间</small>
      </div>
      <div class="stat tone-green stat-network" :title="error || `上行 ${formatBytes(uploadRate, true)} · 下行 ${formatBytes(downloadRate, true)}`">
        <Wifi class="stat-icon network-icon" :size="22" />
        <span>网络</span>
        <div class="network-rate upload"><ArrowUp :size="12" /><strong>{{ formatBytes(uploadRate) }}</strong></div>
        <div class="network-rate download"><ArrowDown :size="12" /><strong>{{ formatBytes(downloadRate) }}</strong></div>
        <svg class="sparkline" viewBox="0 0 48 25" aria-hidden="true">
          <polygon v-if="networkSamples.length > 1" :points="`0,25 ${networkLine} ${((networkSamples.length - 1) / 23) * 48},25`" />
          <polyline :points="networkLine" />
        </svg>
      </div>
      <div class="stat stat-uptime" title="远程主机自开机以来的运行时间">
        <Clock3 class="stat-icon" :size="20" />
        <span>运行</span>
        <strong>{{ uptime.days }}</strong>
        <small>{{ uptime.time }}</small>
      </div>
    </div>
  </aside>
</template>

<style scoped>
.remote-stats {
  width: var(--stats-width);
  min-width: var(--stats-width);
  height: 100%;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  background: var(--chrome-bg);
  border-left: 1px solid var(--border);
  color: var(--muted-strong);
}
.stats-head {
  height: 48px;
  flex: 0 0 48px;
  display: grid;
  place-items: center;
}
.stats-head button {
  width: 30px;
  height: 30px;
  padding: 0;
  display: grid;
  place-items: center;
  color: var(--muted-strong);
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 7px;
  cursor: pointer;
}
.stats-head button:hover {
  color: var(--accent);
  border-color: var(--border-strong);
}
.stats-content {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow-y: auto;
  scrollbar-width: none;
}
.stats-content::-webkit-scrollbar { display: none; }
.stat {
  flex: 1 0 104px;
  max-height: 148px;
  display: flex;
  align-items: center;
  flex-direction: column;
  gap: 6px;
  padding: 12px 4px;
  font-size: 11px;
}
.stat > span { color: var(--muted-strong); }
.stat strong {
  font-size: 11px;
  line-height: 16px;
  font-weight: 550;
  font-variant-numeric: tabular-nums;
  max-width: 100%;
  white-space: nowrap;
}
.stat > strong {
  padding: 0 4px;
  border-radius: 4px;
  background: color-mix(in srgb, currentColor 10%, transparent);
}
.stat small {
  color: var(--muted);
  font-size: 10px;
  line-height: 12px;
}
.tone-blue, .network-icon { color: var(--accent); }
.tone-purple { color: #9a4aff; }
.tone-green { color: #13b860; }
.stat-meter {
  width: 34px;
  height: 7px;
  overflow: hidden;
  margin-top: 4px;
  border-radius: 5px;
  background: color-mix(in srgb, currentColor 12%, transparent);
}
.stat-meter i { display: block; height: 100%; background: currentColor; border-radius: inherit; }
.sparkline { width: 48px; height: 25px; flex-shrink: 0; }
.sparkline polyline { fill: none; stroke: currentColor; stroke-width: 1.4; stroke-linecap: round; stroke-linejoin: round; }
.sparkline polygon { fill: currentColor; opacity: 0.12; }
.network-rate { display: flex; align-items: center; gap: 3px; width: 100%; justify-content: center; }
.network-rate strong { font-size: 10px; }
.network-rate.upload { color: #e98526; }
.stat-network { flex-basis: 128px; }
.stat-uptime { flex-basis: 94px; }
.stat-uptime > strong { background: transparent; }
.stats-error { margin: 0; color: var(--danger); text-align: center; font-size: 9px; }
.spin { animation: spin 0.9s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
@media (max-height: 720px) {
  .stat { flex-basis: 84px; gap: 4px; padding-block: 8px; }
  .stat-network { flex-basis: 110px; }
  .stat-uptime { flex-basis: 74px; }
}
</style>
