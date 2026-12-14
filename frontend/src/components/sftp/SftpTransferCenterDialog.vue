<script lang="ts" setup>
import { computed, ref } from 'vue'
import { ArrowUp, FolderOpen, LoaderCircle, Upload, X } from 'lucide-vue-next'
import { formatBytes } from '../../lib/sftpFiles'
import './sftpDialogs.css'

export interface SftpTransferItem {
  key: string
  id: string
  name: string
  direction: string
  current: number
  total: number
  done: boolean
  error: string
  srcPath: string
  dstPath: string
  cancelling: boolean
}

export interface SftpTransferStats {
  running: number
  completed: number
  failed: number
  current: number
  total: number
  percent: number
}

const props = defineProps<{
  open: boolean
  transfers: SftpTransferItem[]
  stats: SftpTransferStats
  uploadBusy: boolean
  canUpload: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'open-downloaded', row: SftpTransferItem): void
  (e: 'cancel', row: SftpTransferItem): void
  (e: 'drop', key: string): void
  (e: 'upload-file'): void
}>()

const filter = ref<'all' | 'download' | 'upload' | 'copy'>('all')

const detailedTransfers = computed(() =>
  [...props.transfers].reverse().filter((row) => filter.value === 'all' || row.direction === filter.value),
)
const downloadCount = computed(() => props.transfers.filter((row) => row.direction === 'download').length)
const uploadCount = computed(() => props.transfers.filter((row) => row.direction === 'upload').length)
const copyCount = computed(() => props.transfers.filter((row) => row.direction === 'copy').length)

function percent(row: SftpTransferItem): number {
  if (row.error) return 100
  if (row.done) return 100
  if (row.total <= 0) return 0
  return Math.min(100, Math.max(0, (row.current / row.total) * 100))
}

function transferLabel(row: SftpTransferItem): string {
  if (row.error) return row.error.includes('传输已取消') ? '已取消' : '失败'
  if (!row.done) return row.direction === 'copy' ? '复制中' : '进行中'
  return '完成'
}
</script>

<template>
  <Transition name="transfer-dock" appear>
    <div v-if="open" class="sftp-dialog-overlay transfer-dock-overlay" @click.self="emit('close')">
      <section class="card transfer-center transfer-center-glass" role="dialog" aria-modal="true" aria-labelledby="transfer-center-title">
        <header class="transfer-center-head">
          <div class="transfer-center-icon" aria-hidden="true">
            <ArrowUp :size="18" />
          </div>
          <div class="transfer-center-titles">
            <strong id="transfer-center-title">传输任务</strong>
            <small>
              <i v-if="stats.running > 0" class="transfer-pulse-dot" aria-hidden="true"></i>
              <span>运行 {{ stats.running }} · 完成 {{ stats.completed }} · 失败 {{ stats.failed }}</span>
            </small>
          </div>
          <button class="mini icon-only" title="收起到右上角" aria-label="收起传输任务窗口" @click="emit('close')">
            <X :size="14" />
          </button>
        </header>

        <div class="transfer-center-toolbar" role="tablist" aria-label="传输类型筛选">
          <button class="transfer-open" :class="{ active: filter === 'all' }" :aria-pressed="filter === 'all'" @click="filter = 'all'">
            <span>全部</span><span class="transfer-count">{{ transfers.length }}</span>
          </button>
          <button class="transfer-open" :class="{ active: filter === 'upload' }" :aria-pressed="filter === 'upload'" @click="filter = 'upload'">
            <span>上传</span><span class="transfer-count">{{ uploadCount }}</span>
          </button>
          <button class="transfer-open" :class="{ active: filter === 'download' }" :aria-pressed="filter === 'download'" @click="filter = 'download'">
            <span>下载</span><span class="transfer-count">{{ downloadCount }}</span>
          </button>
          <button class="transfer-open" :class="{ active: filter === 'copy' }" :aria-pressed="filter === 'copy'" @click="filter = 'copy'">
            <span>复制</span><span class="transfer-count">{{ copyCount }}</span>
          </button>
        </div>

        <div v-if="transfers.length > 0" class="transfer-overall">
          <div>
            <span>总体进度</span>
            <strong>{{ formatBytes(stats.current) }} / {{ formatBytes(stats.total) }}</strong>
          </div>
          <span class="t-bar"><span class="t-fill" :class="{ 'is-active': stats.running > 0 }" :style="{ width: `${stats.percent}%` }"></span></span>
        </div>

        <div class="transfer-detail-list">
          <article
            v-for="row in detailedTransfers"
            :key="row.key"
            class="transfer-detail-row"
            :class="{ bad: !!row.error, done: row.done && !row.error, active: !row.done && !row.error }"
          >
            <div class="transfer-detail-main">
              <span class="transfer-direction" :class="row.direction">{{ row.direction === 'download' ? '下载' : row.direction === 'copy' ? '复制' : '上传' }}</span>
              <strong :title="row.name">{{ row.name }}</strong>
              <span class="transfer-detail-size">{{ formatBytes(row.current) }} / {{ formatBytes(row.total) }}</span>
              <span class="transfer-detail-state" :class="{ bad: !!row.error, ok: row.done && !row.error }">{{ transferLabel(row) }}</span>
              <button
                v-if="row.direction === 'download' && row.done && !row.error"
                class="mini icon-only"
                title="打开下载文件"
                aria-label="打开下载文件"
                @click="emit('open-downloaded', row)"
              ><FolderOpen :size="13" /></button>
              <button
                v-if="!row.done && !row.error"
                class="mini icon-only"
                :class="{ cancelling: row.cancelling }"
                :title="row.cancelling ? '正在取消…' : '取消传输'"
                aria-label="取消传输"
                :disabled="row.cancelling"
                @click="emit('cancel', row)"
              >
                <LoaderCircle v-if="row.cancelling" class="sftp-spin" :size="12" />
                <X v-else :size="12" />
              </button>
              <button v-else class="mini icon-only" title="移除记录" aria-label="移除传输记录" @click="emit('drop', row.key)">
                <X :size="12" />
              </button>
            </div>
            <span class="t-bar"><span class="t-fill" :class="{ 'is-active': !row.done && !row.error, 'is-bad': !!row.error }" :style="{ width: `${percent(row)}%` }"></span></span>
            <div class="transfer-paths">
              <span><b>来源</b><code :title="row.srcPath">{{ row.srcPath || '—' }}</code></span>
              <span><b>目标</b><code :title="row.dstPath">{{ row.dstPath || '—' }}</code></span>
            </div>
            <p v-if="row.error" class="transfer-detail-error">{{ row.error }}</p>
          </article>
          <div v-if="detailedTransfers.length === 0" class="transfer-center-empty">
            <span class="transfer-center-empty-icon"><Upload :size="20" /></span>
            <strong>当前没有传输任务</strong>
            <span>可直接拖入文件到面板，或点击下方按钮选择上传</span>
            <button class="btn sftp-btn-save transfer-empty-upload" :disabled="uploadBusy || !canUpload" @click="emit('upload-file')">
              <Upload :size="13" />选择文件上传
            </button>
          </div>
        </div>

        <footer class="transfer-center-foot">
          <span>关闭后收起至右上角，进行中的传输不会中断</span>
        </footer>
      </section>
    </div>
  </Transition>
</template>

<style scoped>
.transfer-dock-overlay {
  --wails-drop-target: drop;
}
.card.transfer-center.transfer-center-glass {
  --wails-drop-target: drop;
  width: min(640px, 92vw);
  height: auto;
  min-height: 360px;
  max-height: min(560px, 82vh);
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  padding: 0;
  border-radius: 16px;
  background: rgba(248, 251, 254, 0.86);
  backdrop-filter: blur(26px) saturate(185%);
  -webkit-backdrop-filter: blur(26px) saturate(185%);
  border: 1px solid rgba(255, 255, 255, 0.78);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.9),
    0 24px 60px rgba(15, 23, 42, 0.18),
    0 4px 14px rgba(15, 23, 42, 0.08);
  transform-origin: 84% 6%;
}
.card.transfer-center.transfer-center-glass.wails-drop-target-active {
  border-color: rgba(34, 160, 114, 0.75);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.9),
    0 0 0 3px rgba(34, 160, 114, 0.22),
    0 24px 60px rgba(15, 23, 42, 0.18);
}
:global(:root[data-theme='dark'] .card.transfer-center.transfer-center-glass) {
  background: rgba(22, 27, 36, 0.86);
  border-color: rgba(255, 255, 255, 0.12);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.12),
    0 28px 68px rgba(0, 0, 0, 0.58),
    0 4px 16px rgba(0, 0, 0, 0.34);
}
.transfer-center-head {
  flex: 0 0 58px;
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 0 18px;
  border-bottom: 1px solid var(--border);
}
.transfer-center-icon {
  width: 36px;
  height: 36px;
  flex: 0 0 36px;
  display: grid;
  place-items: center;
  border-radius: 10px;
  color: var(--accent);
  background: linear-gradient(155deg, rgba(45, 190, 138, 0.18), rgba(37, 118, 91, 0.08));
  border: 1px solid rgba(37, 118, 91, 0.2);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.65);
}
:global(:root[data-theme='dark'] .transfer-center-icon) {
  background: linear-gradient(155deg, rgba(52, 199, 148, 0.2), rgba(37, 118, 91, 0.09));
  border-color: rgba(52, 199, 148, 0.24);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.12);
}
.transfer-center-titles {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.transfer-center-titles strong {
  color: var(--text);
  font-size: 14px;
  font-weight: 600;
  white-space: nowrap;
}
.transfer-center-titles small {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--muted);
  font-size: 11px;
  white-space: nowrap;
}
.transfer-pulse-dot {
  position: relative;
  display: inline-block;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #22a072;
  box-shadow: 0 0 8px rgba(34, 160, 114, 0.55);
}
.transfer-pulse-dot::after {
  content: '';
  position: absolute;
  inset: -3px;
  border-radius: 50%;
  border: 1.5px solid rgba(34, 160, 114, 0.55);
  animation: transferPulseRing 1.9s cubic-bezier(0.22, 0.61, 0.36, 1) infinite;
}
.transfer-center-toolbar {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 10px 18px;
  background: rgba(15, 23, 42, 0.02);
  border-bottom: 1px solid rgba(15, 23, 42, 0.06);
}
:global(:root[data-theme='dark'] .transfer-center-toolbar) {
  background: rgba(255, 255, 255, 0.02);
  border-bottom-color: rgba(255, 255, 255, 0.07);
}
.transfer-open {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 26px;
  padding: 0 9px;
  color: var(--muted);
  background: transparent;
  border: 1px solid transparent;
  border-radius: 999px;
  font-size: 10.5px;
  font-weight: 500;
  cursor: pointer;
  transition: color 180ms ease, background 180ms ease, border-color 180ms ease, box-shadow 180ms ease;
}
.transfer-open:hover {
  color: var(--text);
  background: rgba(37, 118, 91, 0.06);
}
.transfer-open.active {
  color: var(--accent);
  background: rgba(37, 118, 91, 0.12);
  border-color: rgba(37, 118, 91, 0.18);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.45);
}
:global(:root[data-theme='dark'] .transfer-open.active) {
  background: rgba(52, 199, 148, 0.14);
  border-color: rgba(52, 199, 148, 0.24);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.1);
}
.transfer-count {
  padding: 0 5px;
  font-variant-numeric: tabular-nums;
  border-radius: 999px;
  background: rgba(37, 118, 91, 0.11);
  font-size: 9.5px;
  line-height: 15px;
}
.transfer-overall {
  flex: 0 0 66px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 9px;
  padding: 0 18px;
  background: var(--panel-2);
  border-bottom: 1px solid var(--border);
}
.transfer-overall > div {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  color: var(--muted);
  font-size: 11px;
}
.transfer-overall strong {
  color: var(--text);
  font-family: Menlo, Monaco, monospace;
  font-size: 11px;
  font-weight: 500;
}
.transfer-detail-list {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 0 18px;
}
.transfer-detail-row {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 13px 0;
  border-bottom: 1px solid var(--border);
}
.transfer-detail-row:last-child { border-bottom: 0; }
.transfer-detail-main {
  display: grid;
  grid-template-columns: 48px minmax(130px, 1fr) 128px 54px 26px;
  align-items: center;
  gap: 9px;
}
.transfer-detail-main > strong {
  overflow: hidden;
  color: var(--text);
  font-size: 12px;
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.transfer-direction {
  display: inline-grid;
  width: 44px;
  height: 22px;
  place-items: center;
  border-radius: 4px;
  font-size: 10px;
}
.transfer-direction.upload,
.transfer-direction.copy { color: var(--accent); background: var(--accent-soft); }
.transfer-direction.download { color: var(--success-text); background: var(--success-bg); }
.transfer-detail-size {
  color: var(--muted);
  font-family: Menlo, Monaco, monospace;
  font-size: 10.5px;
  text-align: right;
  white-space: nowrap;
}
.transfer-detail-state { color: var(--muted); font-size: 11px; text-align: right; }
.transfer-detail-state.ok { color: var(--ok); }
.transfer-detail-state.bad { color: var(--danger-text); }
.transfer-paths { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.transfer-paths > span { min-width: 0; display: flex; align-items: center; gap: 6px; }
.transfer-paths b { flex: 0 0 auto; color: var(--muted); font-size: 10px; font-weight: 500; }
.transfer-paths code {
  min-width: 0;
  overflow: hidden;
  color: var(--muted-strong);
  font-size: 10px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.transfer-detail-error {
  margin: 0;
  padding: 6px 8px;
  color: var(--danger-text);
  background: var(--danger-bg);
  border-left: 2px solid var(--danger-border);
  font-size: 10.5px;
  line-height: 1.45;
  word-break: break-word;
}
.t-bar {
  position: relative;
  display: block;
  height: 6px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.08);
  box-shadow: inset 0 1px 2px rgba(15, 23, 42, 0.09);
  overflow: hidden;
}
:global(:root[data-theme='dark'] .t-bar) {
  background: rgba(255, 255, 255, 0.09);
  box-shadow: inset 0 1px 2px rgba(0, 0, 0, 0.35);
}
.t-fill {
  position: relative;
  display: block;
  height: 100%;
  background: linear-gradient(90deg, #1b7e5d 0%, #27a97c 68%, #34c794 100%);
  border-radius: inherit;
  transition: width 180ms cubic-bezier(0.22, 0.61, 0.36, 1);
  overflow: hidden;
}
.t-fill.is-active { box-shadow: 0 0 10px rgba(40, 184, 134, 0.42); }
.t-fill.is-active::before {
  content: '';
  position: absolute;
  inset: 0;
  background: linear-gradient(90deg, rgba(255, 255, 255, 0) 0%, rgba(255, 255, 255, 0.52) 50%, rgba(255, 255, 255, 0) 100%);
  transform: translateX(-100%);
  animation: transferLiquidShimmer 1.65s cubic-bezier(0.35, 0, 0.25, 1) infinite;
}
.t-fill.is-bad { background: linear-gradient(90deg, #c93b3b, #ef5350); box-shadow: none; }
.transfer-center-empty {
  flex: 1;
  min-height: 180px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  text-align: center;
  color: var(--muted);
  padding: 20px 16px;
}
.transfer-center-empty-icon {
  width: 48px;
  height: 48px;
  display: grid;
  place-items: center;
  border-radius: 14px;
  color: var(--accent);
  background: linear-gradient(155deg, rgba(45, 190, 138, 0.14), rgba(37, 118, 91, 0.05));
  border: 1px solid rgba(37, 118, 91, 0.16);
  margin-bottom: 4px;
}
.transfer-center-empty strong { color: var(--text); font-size: 13px; font-weight: 600; }
.transfer-empty-upload { margin-top: 6px; display: inline-flex; align-items: center; gap: 6px; }
.transfer-center-empty span:last-child { font-size: 11.5px; color: var(--muted); }
.transfer-center-foot {
  flex: 0 0 54px;
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  padding: 0 18px;
  border-top: 1px solid var(--border);
}
.transfer-center-foot > span { flex: 1; color: var(--muted); font-size: 10.5px; }

.transfer-dock-enter-active,
.transfer-dock-leave-active {
  transition: opacity 220ms cubic-bezier(0.22, 0.61, 0.36, 1);
}
.transfer-dock-enter-active .transfer-center-glass {
  transition: transform 280ms cubic-bezier(0.22, 1.12, 0.36, 1), opacity 200ms ease;
}
.transfer-dock-leave-active .transfer-center-glass {
  transition: transform 220ms cubic-bezier(0.4, 0, 1, 1), opacity 180ms ease;
}
.transfer-dock-enter-from,
.transfer-dock-leave-to { opacity: 0; }
.transfer-dock-enter-from .transfer-center-glass,
.transfer-dock-leave-to .transfer-center-glass {
  opacity: 0;
  transform: translate(18vw, -22vh) scale(0.28);
}

@keyframes transferLiquidShimmer {
  0% { transform: translateX(-110%); }
  100% { transform: translateX(220%); }
}
@keyframes transferPulseRing {
  0% { transform: scale(0.75); opacity: 0.75; }
  75%, 100% { transform: scale(1.9); opacity: 0; }
}
@media (prefers-reduced-motion: reduce) {
  .transfer-pulse-dot::after,
  .t-fill.is-active::before { animation: none !important; }
}
</style>
