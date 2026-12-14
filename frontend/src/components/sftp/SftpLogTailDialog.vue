<script lang="ts" setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  ArrowDown,
  CircleAlert,
  FilePenLine,
  FileText,
  Maximize2,
  Minimize2,
  Pause,
  Play,
  RefreshCw,
  Search,
  Trash2,
  WrapText,
  X,
} from 'lucide-vue-next'
import { TailRemoteLog } from '../../../wailsjs/go/main/App'
import { errorText } from '../../lib/api'
import { formatBytes } from '../../lib/sftpFiles'
import './sftpDialogs.css'

const props = defineProps<{
  sessionId: string
  path: string
  name: string
  initialSize?: number
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'open-editor'): void
}>()

const TAIL_POLL_MS = 1500
const TAIL_CHUNK_SIZE = 256 * 1024
const TAIL_MAX_CHARS = 2 * 1024 * 1024

const content = ref('')
const offset = ref(-1)
const size = ref(props.initialSize ?? 0)
const paused = ref(false)
const autoScroll = ref(true)
const wrap = ref(true)
const expanded = ref(false)
const filter = ref('')
const loading = ref(false)
const error = ref('')
const viewportRef = ref<HTMLElement | null>(null)

let pollTimer: number | null = null
let generation = 0

const lines = computed(() => (content.value ? content.value.split('\n') : []))
const filteredLines = computed(() => {
  const needle = filter.value.trim().toLowerCase()
  if (!needle) return lines.value
  return lines.value.filter((line) => line.toLowerCase().includes(needle))
})
const displayText = computed(() => filteredLines.value.join('\n'))

function stopPolling() {
  if (pollTimer !== null) {
    window.clearTimeout(pollTimer)
    pollTimer = null
  }
}

function schedulePoll(gen: number) {
  stopPolling()
  if (paused.value || document.hidden || gen !== generation) return
  pollTimer = window.setTimeout(() => {
    pollTimer = null
    void poll(gen)
  }, TAIL_POLL_MS)
}

function scrollToBottom() {
  if (!autoScroll.value) return
  void nextTick(() => {
    const el = viewportRef.value
    if (el) el.scrollTop = el.scrollHeight
  })
}

function onScroll() {
  const el = viewportRef.value
  if (!el) return
  const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight
  autoScroll.value = distanceFromBottom <= 28
}

function appendChunk(text: string, truncated: boolean) {
  let next = content.value
  if (truncated) {
    next += next ? '\n……日志写入过快，已跳过部分内容……\n' : '……日志文件较大，仅展示末尾最新内容……\n'
  }
  if (text) next += text
  if (next.length > TAIL_MAX_CHARS) {
    let retained = next.slice(-TAIL_MAX_CHARS)
    const nl = retained.indexOf('\n')
    if (nl >= 0) retained = retained.slice(nl + 1)
    next = `……较早日志已从视图清理……\n${retained}`
  }
  content.value = next
  scrollToBottom()
}

async function poll(gen: number) {
  if (!props.sessionId || !props.path || gen !== generation) return
  const requestedPath = props.path
  loading.value = true
  try {
    const chunk = await TailRemoteLog(props.sessionId, requestedPath, offset.value, TAIL_CHUNK_SIZE)
    if (gen !== generation || requestedPath !== props.path) return
    if (chunk.reset) content.value = ''
    if (chunk.content || chunk.truncated) {
      appendChunk(chunk.content || '', chunk.truncated)
    }
    offset.value = chunk.nextOffset
    size.value = chunk.size
    error.value = ''
  } catch (e) {
    if (gen !== generation || requestedPath !== props.path) return
    error.value = errorText(e)
  } finally {
    if (gen === generation) {
      loading.value = false
      schedulePoll(gen)
    }
  }
}

function restart() {
  stopPolling()
  generation += 1
  content.value = ''
  offset.value = -1
  size.value = props.initialSize ?? 0
  paused.value = false
  autoScroll.value = true
  filter.value = ''
  error.value = ''
  void poll(generation)
}

function togglePaused() {
  paused.value = !paused.value
  if (paused.value) stopPolling()
  else void poll(generation)
}

function refreshNow() {
  stopPolling()
  void poll(generation)
}

function onVisibilityChange() {
  if (paused.value) return
  if (document.hidden) stopPolling()
  else void poll(generation)
}

watch(() => [props.sessionId, props.path], restart)

onMounted(() => {
  window.addEventListener('visibilitychange', onVisibilityChange)
  restart()
})

onBeforeUnmount(() => {
  generation += 1
  stopPolling()
  window.removeEventListener('visibilitychange', onVisibilityChange)
})
</script>

<template>
  <div class="sftp-dialog-overlay" @click.self="emit('close')">
    <section
      class="card sftp-glass-dialog log-tail-dialog"
      :class="{ expanded }"
      role="dialog"
      aria-modal="true"
      aria-labelledby="log-tail-title"
    >
      <header class="sftp-dialog-head">
        <span class="sftp-dialog-icon"><FileText :size="18" /></span>
        <span class="sftp-dialog-titles">
          <span class="sftp-dialog-title-row">
            <strong id="log-tail-title">{{ name }}</strong>
            <span v-if="paused" class="sftp-status-pill">已暂停</span>
            <span v-else class="sftp-status-pill success">
              <span class="tail-live-dot" aria-hidden="true"></span>
              <span>实时追踪</span>
            </span>
          </span>
          <small :title="path">{{ path }}</small>
        </span>
        <button
          class="mini icon-only sftp-dialog-close"
          type="button"
          :title="expanded ? '还原窗口大小' : '放大查看'"
          :aria-label="expanded ? '还原窗口大小' : '放大查看'"
          @click="expanded = !expanded"
        >
          <Minimize2 v-if="expanded" :size="14" />
          <Maximize2 v-else :size="14" />
        </button>
        <button class="mini icon-only sftp-dialog-close" type="button" title="关闭（Esc）" aria-label="关闭日志追踪" @click="emit('close')">
          <X :size="14" />
        </button>
      </header>

      <div class="log-tail-toolbar">
        <div class="log-tail-search">
          <Search :size="13" />
          <input
            v-model="filter"
            type="text"
            placeholder="按关键字过滤日志行…"
            aria-label="按关键字过滤日志行"
            spellcheck="false"
          />
          <button v-if="filter" type="button" class="tail-clear-btn" title="清除过滤" @click="filter = ''">
            <X :size="12" />
          </button>
        </div>
        <button type="button" class="btn sftp-btn-glass" :class="{ active: !paused }" @click="togglePaused">
          <Pause v-if="!paused" :size="13" />
          <Play v-else :size="13" />
          <span>{{ paused ? '继续' : '暂停' }}</span>
        </button>
        <button type="button" class="btn sftp-btn-glass" :class="{ active: autoScroll }" @click="autoScroll = !autoScroll; scrollToBottom()">
          <ArrowDown :size="13" />
          <span>滚底</span>
        </button>
        <button type="button" class="btn sftp-btn-glass" :class="{ active: wrap }" @click="wrap = !wrap">
          <WrapText :size="13" />
          <span>换行</span>
        </button>
        <button type="button" class="btn sftp-btn-glass" :disabled="loading" title="立即拉取最新内容" @click="refreshNow">
          <RefreshCw :size="13" :class="{ 'sftp-spin': loading }" />
        </button>
        <button type="button" class="btn sftp-btn-glass" title="清空当前视图" @click="content = ''">
          <Trash2 :size="13" />
        </button>
      </div>

      <p v-if="error" class="log-tail-error" role="alert">
        <CircleAlert :size="14" />
        <span>{{ error }}</span>
      </p>

      <pre
        ref="viewportRef"
        class="log-tail-viewport"
        :class="{ wrap }"
        @scroll="onScroll"
      >{{ displayText || (loading ? '正在拉取远端日志…' : filter ? '当前视图中没有匹配关键字的日志行。' : '日志文件为空，等待新内容写入…') }}</pre>

      <footer class="sftp-dialog-foot">
        <span class="sftp-foot-meta">
          <span>{{ formatBytes(size) }}</span>
          <span class="sftp-foot-dot" aria-hidden="true">·</span>
          <span>{{ filter ? `匹配 ${filteredLines.length} / ${lines.length} 行` : `${lines.length} 行` }}</span>
          <span class="sftp-foot-dot" aria-hidden="true">·</span>
          <span>1.5s 增量轮询</span>
        </span>
        <span class="sftp-foot-spacer"></span>
        <button class="btn sftp-btn-glass" type="button" @click="emit('open-editor')">
          <FilePenLine :size="13" />在线编辑
        </button>
        <button class="btn sftp-btn-save" type="button" @click="emit('close')">关闭</button>
      </footer>
    </section>
  </div>
</template>

<style scoped>
.log-tail-dialog {
  width: min(920px, calc(100vw - 44px));
  height: min(680px, calc(100vh - 44px));
}
.log-tail-dialog.expanded {
  width: calc(100vw - 24px);
  height: calc(100vh - 24px);
}
.tail-live-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--ok);
  box-shadow: 0 0 0 0 color-mix(in srgb, var(--ok) 60%, transparent);
  animation: tailPulse 1.6s ease-out infinite;
}
@keyframes tailPulse {
  0% { box-shadow: 0 0 0 0 color-mix(in srgb, var(--ok) 60%, transparent); }
  70% { box-shadow: 0 0 0 6px transparent; }
  100% { box-shadow: 0 0 0 0 transparent; }
}
.log-tail-toolbar {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 10px 16px;
  border-bottom: 1px solid var(--border);
  background: var(--surface-subtle);
  flex-wrap: wrap;
}
.log-tail-search {
  flex: 1 1 200px;
  min-width: 140px;
  height: 30px;
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 0 9px;
  border-radius: 8px;
  background: var(--input);
  border: 1px solid var(--border);
  color: var(--muted);
}
.log-tail-search:focus-within {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft);
}
.log-tail-search input {
  flex: 1;
  min-width: 0;
  border: 0;
  background: transparent;
  color: var(--text);
  font-size: 12px;
  outline: none;
}
.tail-clear-btn {
  width: 20px;
  height: 20px;
  flex: 0 0 20px;
  display: grid;
  place-items: center;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: var(--muted);
  cursor: pointer;
}
.tail-clear-btn:hover {
  color: var(--text);
  background: var(--surface-hover);
}
.log-tail-error {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0;
  padding: 7px 16px;
  font-size: 11.5px;
  color: var(--danger-text);
  background: var(--danger-bg);
  border-bottom: 1px solid var(--danger-border);
}
.log-tail-viewport {
  flex: 1;
  min-height: 0;
  margin: 0;
  padding: 12px 16px;
  overflow: auto;
  background: var(--terminal-bg);
  color: var(--text);
  font-family: Menlo, Monaco, monospace;
  font-size: 12px;
  line-height: 1.55;
  white-space: pre;
  tab-size: 4;
}
.log-tail-viewport.wrap {
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
