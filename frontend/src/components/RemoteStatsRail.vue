<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ArrowDown, ArrowUp, ChevronDown, ChevronUp, Cpu, HardDrive, LoaderCircle, MemoryStick, Wifi } from 'lucide-vue-next'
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
const unsupported = ref(false)
const cpuSamples = ref<number[]>([])
const networkSamples = ref<number[]>([])
const detailOpen = ref(false)

let previous: model.RemoteStats | null = null
let pollTimer: number | null = null
let pollGeneration = 0
let consecutiveErrors = 0

function isUnsupportedStatsError(message: string): boolean {
  return /requires Linux \/proc|exit status 64|\/proc/i.test(message)
}

const memoryPercent = computed(() => ratio(snapshot.value?.memoryUsed, snapshot.value?.memoryTotal))
const diskPercent = computed(() => ratio(snapshot.value?.diskUsed, snapshot.value?.diskTotal))
const diskAvailable = computed(() => {
  const current = snapshot.value
  return current ? Math.max(0, Number(current.diskTotal) - Number(current.diskUsed)) : null
})

function severityTone(percent: number | null): 'ok' | 'warn' | 'crit' {
  if (percent === null) return 'ok'
  if (percent >= 85) return 'crit'
  if (percent >= 75) return 'warn'
  return 'ok'
}

const cpuTone = computed(() => severityTone(cpuPercent.value))
const memoryTone = computed(() => severityTone(memoryPercent.value))
const diskTone = computed(() => severityTone(diskPercent.value))
const overallTone = computed<'ok' | 'warn' | 'crit'>(() => {
  const tones = [cpuTone.value, memoryTone.value, diskTone.value]
  if (tones.includes('crit')) return 'crit'
  if (tones.includes('warn')) return 'warn'
  return 'ok'
})

const uptime = computed(() => {
  const seconds = snapshot.value?.uptimeSec
  if (seconds === undefined || seconds < 0) return { days: '--', time: '--:--' }
  const hours = Math.floor(seconds / 3600) % 24
  const minutes = Math.floor(seconds / 60) % 60
  return { days: `${Math.floor(seconds / 86400)} 天`, time: `${String(hours).padStart(2, '0')}:${String(minutes).padStart(2, '0')}` }
})

function sparkline(samples: number[], maximum = 100, width = 56, height = 16): string {
  if (!samples.length) return ''
  const divisor = Math.max(1, samples.length - 1)
  return samples
    .map((value, index) => `${((index / divisor) * width).toFixed(1)},${(height - Math.min(1, value / maximum) * (height - 3) - 1).toFixed(1)}`)
    .join(' ')
}

const cpuLine = computed(() => sparkline(cpuSamples.value, 100, 56, 16))
const cpuDetailLine = computed(() => sparkline(cpuSamples.value, 100, 220, 42))
const networkLine = computed(() => sparkline(networkSamples.value, Math.max(1, ...networkSamples.value), 180, 34))

function ratio(value?: number, total?: number): number | null {
  const current = Number(value)
  const maximum = Number(total)
  if (!Number.isFinite(current) || !Number.isFinite(maximum) || maximum <= 0) return null
  return Math.min(100, Math.max(0, (current / maximum) * 100))
}

function formatPercent(value: number | null): string {
  return value === null ? '--' : `${value.toFixed(value >= 10 ? 1 : 1)}%`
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
  if (generation !== pollGeneration || !props.enabled || !props.active || unsupported.value) return
  if (!snapshot.value) loading.value = true
  let nextDelay = POLL_MS
  try {
    const current = await SessionStats(props.sessionId)
    if (generation !== pollGeneration) return
    applySample(current)
    error.value = ''
    consecutiveErrors = 0
  } catch (e) {
    if (generation !== pollGeneration) return
    const message = errorText(e)
    error.value = message
    if (isUnsupportedStatsError(message)) {
      unsupported.value = true
      return
    }
    consecutiveErrors++
    nextDelay = Math.min(POLL_MS * 2 ** Math.min(consecutiveErrors, 3), 15000)
  } finally {
    if (generation !== pollGeneration) return
    loading.value = false
    if (!unsupported.value) {
      pollTimer = window.setTimeout(() => void poll(generation), nextDelay)
    }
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
  unsupported.value = false
  consecutiveErrors = 0
  cpuSamples.value = []
  networkSamples.value = []
  loading.value = false
  if (!props.enabled || !props.active || !props.sessionId || document.hidden) return
  const generation = pollGeneration
  void poll(generation)
}

watch(() => [props.sessionId, props.active, props.enabled], restartPolling, { immediate: true })
watch(() => props.collapsed, (isCollapsed) => {
  if (isCollapsed) detailOpen.value = false
})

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
  <section class="telemetry-hud-wrap" :class="{ collapsed }" aria-label="远程主机状态">
    <!-- Expandable Asymmetric Bento Detail Drawer (1.22fr 1.22fr 1fr) -->
    <Transition name="hud-drawer">
      <div v-if="detailOpen && !collapsed" class="telemetry-bento">
        <div class="bento-card glass-specular">
          <div class="bento-head">
            <span class="bento-title"><Cpu :size="14" />CPU 实时负载</span>
            <strong class="bento-value" :class="`tone-${cpuTone}`">{{ formatPercent(cpuPercent) }}</strong>
          </div>
          <svg v-if="cpuSamples.length > 1" class="bento-wave" :class="`tone-${cpuTone}`" viewBox="0 0 220 42" aria-hidden="true">
            <line class="wave-grid" x1="0" y1="2" x2="220" y2="2" />
            <line class="wave-grid" x1="0" y1="21" x2="220" y2="21" />
            <polygon :points="`0,42 ${cpuDetailLine} 220,42`" />
            <polyline :points="cpuDetailLine" />
          </svg>
          <div v-else class="bento-wave-wait">等待下次采样绘制 CPU 趋势…</div>
          <div class="bento-foot">
            <span>{{ snapshot?.cpuCores || '--' }} 核心</span>
            <span>采样间隔 2.5s</span>
          </div>
        </div>

        <div class="bento-card glass-specular">
          <div class="bento-head">
            <span class="bento-title"><MemoryStick :size="14" />内存与磁盘健康度</span>
            <span v-if="diskTone === 'crit' || memoryTone === 'crit'" class="bento-pill crit">{{ diskTone === 'crit' ? '磁盘高水位' : '内存高水位' }}</span>
            <span v-else-if="diskTone === 'warn' || memoryTone === 'warn'" class="bento-pill warn">资源关注</span>
            <span v-else class="bento-pill ok">运行正常</span>
          </div>
          <div class="bento-meters">
            <div class="meter-row">
              <div class="meter-label">
                <span>内存 (RAM)</span>
                <strong :class="`tone-${memoryTone}`">{{ snapshot ? `${formatBytes(Number(snapshot.memoryUsed))} / ${formatBytes(Number(snapshot.memoryTotal))} · ${formatPercent(memoryPercent)}` : '--' }}</strong>
              </div>
              <div class="hud-meter"><i :class="`tone-${memoryTone}`" :style="{ width: `${memoryPercent ?? 0}%` }"></i></div>
            </div>
            <div class="meter-row">
              <div class="meter-label">
                <span>根分区 (/)</span>
                <strong :class="`tone-${diskTone}`">{{ diskPercent !== null ? `${formatPercent(diskPercent)} · 余 ${formatBytes(diskAvailable)}` : '--' }}</strong>
              </div>
              <div class="hud-meter"><i :class="`tone-${diskTone}`" :style="{ width: `${diskPercent ?? 0}%` }"></i></div>
            </div>
          </div>
        </div>

        <div class="bento-card glass-specular">
          <div class="bento-head">
            <span class="bento-title"><Wifi :size="14" />网络吞吐</span>
            <span class="bento-sub">{{ uptime.days }} {{ uptime.time }}</span>
          </div>
          <svg v-if="networkSamples.length > 1" class="bento-wave compact" viewBox="0 0 180 34" aria-hidden="true">
            <line class="wave-grid" x1="0" y1="17" x2="180" y2="17" />
            <polygon :points="`0,34 ${networkLine} 180,34`" />
            <polyline :points="networkLine" />
          </svg>
          <div v-else class="bento-wave-wait compact">等待网络吞吐采样…</div>
          <div class="bento-rates">
            <span class="rate-up"><ArrowUp :size="12" />{{ formatBytes(uploadRate, true) }}</span>
            <span class="rate-down"><ArrowDown :size="12" />{{ formatBytes(downloadRate, true) }}</span>
          </div>
        </div>
      </div>
    </Transition>

    <!-- Bottom Horizontal Live Telemetry HUD Bar -->
    <footer class="telemetry-hud glass-specular">
      <div v-if="!collapsed" class="hud-metrics">
        <p v-if="unsupported" class="hud-unsupported" role="status" :title="error">当前主机不支持资源监控</p>
        <p v-else-if="error" class="hud-error" role="status" :title="error">监控读取异常</p>

        <div class="hud-item" :title="error || `CPU 使用率 ${formatPercent(cpuPercent)} · ${snapshot?.cpuCores || '--'} 核`">
          <LoaderCircle v-if="loading && !snapshot" class="spin hud-accent" :size="13" />
          <span v-else class="hud-dot" :class="cpuTone"></span>
          <span class="hud-label">CPU</span>
          <strong class="hud-val" :class="cpuTone === 'ok' ? '' : `tone-${cpuTone}`">{{ formatPercent(cpuPercent) }}</strong>
          <svg v-if="cpuSamples.length > 1" class="hud-spark" :class="`tone-${cpuTone}`" viewBox="0 0 56 16" aria-hidden="true">
            <polyline :points="cpuLine" />
          </svg>
        </div>

        <div class="hud-item" :title="memoryTitle()">
          <MemoryStick :size="13" class="hud-icon" />
          <span class="hud-label">内存</span>
          <div class="hud-meter sm"><i :class="`tone-${memoryTone}`" :style="{ width: `${memoryPercent ?? 0}%` }"></i></div>
          <strong class="hud-val" :class="`tone-${memoryTone}`">
            {{ snapshot ? `${formatBytes(Number(snapshot.memoryUsed))}/${formatBytes(Number(snapshot.memoryTotal))} · ${formatPercent(memoryPercent)}` : '--' }}
          </strong>
        </div>

        <div class="hud-item" :title="diskTitle()">
          <HardDrive :size="13" class="hud-icon" />
          <span class="hud-label">磁盘</span>
          <div class="hud-meter sm"><i :class="`tone-${diskTone}`" :style="{ width: `${diskPercent ?? 0}%` }"></i></div>
          <strong class="hud-val" :class="`tone-${diskTone}`">
            {{ diskPercent !== null ? `${formatPercent(diskPercent)} (余${formatBytes(diskAvailable)})` : '--' }}
          </strong>
        </div>

        <div class="hud-item hud-net" :title="error || `上行 ${formatBytes(uploadRate, true)} · 下行 ${formatBytes(downloadRate, true)}`">
          <span class="hud-label">网络</span>
          <span class="rate-up"><ArrowUp :size="11" />{{ formatBytes(uploadRate, true) }}</span>
          <span class="rate-down"><ArrowDown :size="11" />{{ formatBytes(downloadRate, true) }}</span>
        </div>
      </div>

      <div v-else class="hud-collapsed-summary">
        <span class="hud-dot" :class="overallTone"></span>
        <span>CPU {{ formatPercent(cpuPercent) }}</span>
        <span>·</span>
        <span>内存 {{ formatPercent(memoryPercent) }}</span>
        <span>·</span>
        <span>磁盘 {{ formatPercent(diskPercent) }}</span>
      </div>

      <div class="hud-actions">
        <span v-if="!collapsed" class="hud-uptime" title="远程主机自开机以来的运行时间">
          运行 <strong>{{ uptime.days }} {{ uptime.time }}</strong>
        </span>
        <button
          v-if="!collapsed"
          type="button"
          class="hud-btn"
          :class="{ active: detailOpen }"
          :aria-expanded="detailOpen"
          @click="detailOpen = !detailOpen"
        >
          <span>详细</span>
          <ChevronUp v-if="!detailOpen" :size="12" />
          <ChevronDown v-else :size="12" />
        </button>
        <button
          type="button"
          class="hud-btn icon"
          :title="collapsed ? '展开主机监控栏' : '收起主机监控栏'"
          :aria-label="collapsed ? '展开主机监控栏' : '收起主机监控栏'"
          :aria-expanded="!collapsed"
          @click="emit('toggle')"
        >
          <ChevronUp v-if="collapsed" :size="13" />
          <ChevronDown v-else :size="13" />
        </button>
      </div>
    </footer>
  </section>
</template>

<style scoped>
.telemetry-hud-wrap {
  display: flex;
  flex-direction: column;
  gap: 8px;
  flex: 0 0 auto;
  min-width: 0;
}

.telemetry-bento {
  display: grid;
  grid-template-columns: 1.22fr 1.22fr 1fr;
  gap: 10px;
}

.bento-card {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 8px;
  padding: 12px 14px;
  border-radius: 16px;
  border: 1px solid var(--glass-stroke);
  background: var(--glass-fill);
  box-shadow: var(--glass-shadow);
  backdrop-filter: blur(26px) saturate(185%);
  -webkit-backdrop-filter: blur(26px) saturate(185%);
}

.bento-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.bento-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  font-weight: 600;
  color: var(--text);
}

.bento-value {
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}

.bento-sub {
  font-size: 11px;
  color: var(--muted);
  font-variant-numeric: tabular-nums;
}

.bento-wave {
  width: 100%;
  height: 40px;
  overflow: visible;
}
.bento-wave.compact {
  height: 32px;
}
.bento-wave-wait {
  height: 40px;
  display: grid;
  place-items: center;
  border: 1px dashed var(--border);
  border-radius: 10px;
  font-size: 11px;
  color: var(--muted);
}
.bento-wave-wait.compact {
  height: 32px;
}
.bento-wave .wave-grid {
  stroke: var(--border);
  stroke-width: 1;
  stroke-dasharray: 2.5 3.5;
}
.bento-wave polyline {
  fill: none;
  stroke: var(--accent);
  stroke-width: 1.8;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.bento-wave polygon {
  fill: var(--accent);
  opacity: 0.14;
}
.bento-wave.tone-warn polyline { stroke: var(--warning); }
.bento-wave.tone-warn polygon { fill: var(--warning); }
.bento-wave.tone-crit polyline { stroke: var(--danger); }
.bento-wave.tone-crit polygon { fill: var(--danger); }

.bento-foot {
  display: flex;
  justify-content: space-between;
  font-size: 11px;
  color: var(--muted);
}

.bento-pill {
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 10.5px;
  font-weight: 600;
}
.bento-pill.ok {
  color: var(--ok);
  background: color-mix(in srgb, var(--ok) 14%, transparent);
}
.bento-pill.warn {
  color: var(--warning);
  background: color-mix(in srgb, var(--warning) 15%, transparent);
}
.bento-pill.crit {
  color: var(--danger);
  background: color-mix(in srgb, var(--danger) 15%, transparent);
}

.bento-meters {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.meter-row {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.meter-label {
  display: flex;
  justify-content: space-between;
  font-size: 11px;
  color: var(--muted-strong);
  font-variant-numeric: tabular-nums;
}

.bento-rates {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
}

.telemetry-hud {
  height: 42px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 0 12px;
  border-radius: 15px;
  border: 1px solid var(--glass-stroke);
  background: var(--glass-fill);
  box-shadow: var(--glass-shadow);
  backdrop-filter: blur(24px) saturate(180%);
  -webkit-backdrop-filter: blur(24px) saturate(180%);
  overflow-x: auto;
  scrollbar-width: none;
}
.telemetry-hud::-webkit-scrollbar { display: none; }

.telemetry-hud-wrap.collapsed .telemetry-hud {
  height: 32px;
}

.hud-metrics {
  display: flex;
  align-items: center;
  gap: 14px;
  min-width: 0;
  flex: 1;
  overflow-x: auto;
  scrollbar-width: none;
}
.hud-metrics::-webkit-scrollbar { display: none; }

.hud-item {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  white-space: nowrap;
  font-size: 11.5px;
}

.hud-icon {
  color: var(--muted);
  flex: 0 0 auto;
}
.hud-label {
  color: var(--muted);
}
.hud-val {
  color: var(--text);
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}

.hud-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex: 0 0 7px;
}
.hud-dot.ok {
  background: var(--ok);
  box-shadow: 0 0 8px color-mix(in srgb, var(--ok) 65%, transparent);
}
.hud-dot.warn {
  background: var(--warning);
  box-shadow: 0 0 8px color-mix(in srgb, var(--warning) 65%, transparent);
}
.hud-dot.crit {
  background: var(--danger);
  box-shadow: 0 0 8px color-mix(in srgb, var(--danger) 70%, transparent);
}

.hud-spark {
  width: 56px;
  height: 16px;
  flex: 0 0 56px;
}
.hud-spark polyline {
  fill: none;
  stroke: var(--accent);
  stroke-width: 1.6;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.hud-spark.tone-warn polyline { stroke: var(--warning); }
.hud-spark.tone-crit polyline { stroke: var(--danger); }

.hud-meter {
  width: 100%;
  height: 5px;
  border-radius: 999px;
  overflow: hidden;
  background: var(--surface-tab);
}
.hud-meter.sm {
  width: 48px;
}
.hud-meter i {
  display: block;
  height: 100%;
  border-radius: inherit;
  transition: width 420ms var(--ease-out);
}

.tone-ok,
.hud-meter i.tone-ok {
  color: var(--ok);
}
.hud-meter i.tone-ok {
  background: var(--ok);
}
.tone-warn {
  color: var(--warning);
}
.hud-meter i.tone-warn {
  background: var(--warning);
}
.tone-crit {
  color: var(--danger);
}
.hud-meter i.tone-crit {
  background: var(--danger);
}

.hud-net {
  gap: 8px;
  font-variant-numeric: tabular-nums;
}
.rate-up,
.rate-down {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  font-weight: 600;
}
.rate-up { color: #e98526; }
.rate-down { color: var(--ok); }

.hud-collapsed-summary {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 11px;
  color: var(--muted-strong);
  font-variant-numeric: tabular-nums;
}

.hud-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 0 0 auto;
}
.hud-uptime {
  font-size: 11px;
  color: var(--muted);
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}
.hud-uptime strong {
  color: var(--muted-strong);
  font-weight: 500;
}

.hud-btn {
  height: 24px;
  padding: 0 8px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: 1px solid var(--border);
  border-radius: 7px;
  background: var(--surface-tab);
  color: var(--muted-strong);
  font-size: 11px;
  cursor: pointer;
  transition: color 140ms ease, background 140ms ease, border-color 140ms ease;
}
.hud-btn.icon {
  width: 24px;
  padding: 0;
  justify-content: center;
}
.hud-btn:hover,
.hud-btn.active {
  color: var(--accent);
  background: var(--accent-soft);
  border-color: var(--border-strong);
}

.hud-error {
  margin: 0;
  color: var(--danger);
  font-size: 11px;
  white-space: nowrap;
}
.hud-unsupported {
  margin: 0;
  color: var(--muted);
  font-size: 11px;
  white-space: nowrap;
}

.hud-accent {
  color: var(--accent);
}
.spin {
  animation: spin 0.9s linear infinite;
}
@keyframes spin {
  to { transform: rotate(360deg); }
}

.hud-drawer-enter-active,
.hud-drawer-leave-active {
  transition: opacity 220ms var(--ease-out), transform 220ms var(--ease-out);
}
.hud-drawer-enter-from,
.hud-drawer-leave-to {
  opacity: 0;
  transform: translateY(8px);
}

@media (max-width: 1180px) {
  .hud-uptime {
    display: none;
  }
}

@media (max-width: 1080px) {
  .hud-meter.sm {
    display: none;
  }
  .hud-metrics {
    gap: 11px;
  }
}

@media (max-width: 960px) {
  .telemetry-bento {
    grid-template-columns: 1fr;
  }
}
</style>
