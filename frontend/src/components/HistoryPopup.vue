<script lang="ts" setup>
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { History as HistoryIcon, Search, X } from 'lucide-vue-next'
import { model } from '../../wailsjs/go/models'
import { ClearHistory, History } from '../../wailsjs/go/main/App'
import { errorText } from '../lib/api'
import WorkbenchHeading from './WorkbenchHeading.vue'

const props = defineProps<{ assetId: string }>()
const emit = defineEmits<{ (e: 'pick', command: string): void; (e: 'close'): void }>()

const entries = ref<model.HistoryEntry[]>([])
const filter = ref('')
const loading = ref(false)
const clearing = ref(false)
const error = ref('')
/** Two-step confirmation for 清空历史; the button arms, then confirms. */
const confirmClear = ref(false)

const active = ref(0)
const listRef = ref<HTMLDivElement | null>(null)
const filterRef = ref<HTMLInputElement | null>(null)

let debounceTimer: number | null = null

async function load() {
  loading.value = true
  error.value = ''
  try {
    const list = await History(props.assetId, filter.value.trim(), 300)
    entries.value = Array.isArray(list) ? list : []
    active.value = entries.value.length > 0 ? 0 : -1
  } catch (e) {
    error.value = `读取历史失败：${errorText(e)}`
    entries.value = []
    active.value = -1
  } finally {
    loading.value = false
  }
}

onMounted(async () => {
  window.addEventListener('keydown', onKeydown, true)
  await load()
  void nextTick(() => filterRef.value?.focus())
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown, true)
  if (debounceTimer !== null) window.clearTimeout(debounceTimer)
})

watch(filter, () => {
  confirmClear.value = false
  if (debounceTimer !== null) window.clearTimeout(debounceTimer)
  debounceTimer = window.setTimeout(() => {
    debounceTimer = null
    void load()
  }, 220)
})

function move(delta: number) {
  if (entries.value.length === 0) return
  const next = active.value + delta
  active.value = Math.min(Math.max(next, 0), entries.value.length - 1)
  void nextTick(() => {
    const row = listRef.value?.querySelector<HTMLElement>(`[data-index="${active.value}"]`)
    row?.scrollIntoView({ block: 'nearest' })
  })
}

function pick(entry: model.HistoryEntry | undefined) {
  if (!entry) return
  emit('pick', entry.command)
}

function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    event.preventDefault()
    emit('close')
    return
  }
  if (event.key === 'ArrowDown') {
    event.preventDefault()
    move(1)
    return
  }
  if (event.key === 'ArrowUp') {
    event.preventDefault()
    move(-1)
    return
  }
  if (event.key === 'Enter') {
    // Let the filter input submit the search instead of picking a row.
    if (event.target === filterRef.value && confirmClear.value) return
    event.preventDefault()
    pick(entries.value[active.value])
  }
}

async function clearAll() {
  if (!confirmClear.value) {
    confirmClear.value = true
    return
  }
  error.value = ''
  clearing.value = true
  try {
    await ClearHistory(props.assetId)
    confirmClear.value = false
    entries.value = []
    active.value = -1
    await load()
  } catch (e) {
    error.value = `清空历史失败：${errorText(e)}`
  } finally {
    clearing.value = false
  }
}

function formatTime(at: string): string {
  if (!at) return ''
  const d = new Date(at)
  if (Number.isNaN(d.getTime())) return at
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(
    d.getMinutes(),
  )}:${pad(d.getSeconds())}`
}
</script>

<template>
  <div class="modal-backdrop">
    <div class="modal" role="dialog" aria-modal="true" aria-label="命令历史">
      <header class="modal-head">
        <WorkbenchHeading
          title="命令历史"
          subtitle="检索这台主机记录过的历史命令，回车即可填入当前终端。"
          eyebrow="COMMAND HISTORY"
          :icon="HistoryIcon"
        />
        <button class="icon-btn" title="关闭（Esc）" aria-label="关闭" @click="emit('close')">
          <X :size="16" />
        </button>
      </header>

      <div class="toolbar">
        <div class="filter-wrap">
          <Search :size="14" />
          <input
            ref="filterRef"
            v-model="filter"
            class="filter"
            placeholder="过滤命令（支持子串）"
            spellcheck="false"
          />
        </div>
        <button
          class="btn"
          :class="{ danger: confirmClear }"
          :disabled="clearing"
          @click="clearAll"
        >
          {{ confirmClear ? (clearing ? '清空中…' : '再次点击确认清空') : '清空历史' }}
        </button>
      </div>

      <div ref="listRef" class="modal-body list">
        <p v-if="loading" class="empty">读取中…</p>
        <template v-else>
          <p v-if="entries.length === 0" class="empty">
            {{ filter.trim() === '' ? '这台主机还没有命令记录。' : '没有匹配的命令。' }}
          </p>
          <button
            v-for="(entry, i) in entries"
            :key="entry.id"
            :data-index="i"
            class="row"
            :class="{ active: i === active }"
            @click="pick(entry)"
            @mouseenter="active = i"
          >
            <code class="cmd">{{ entry.command }}</code>
            <span class="time">{{ formatTime(entry.at) }}</span>
          </button>
        </template>

        <p v-if="error" class="error">{{ error }}</p>
      </div>

      <footer class="modal-foot">
        <span class="foot-hint">↑ ↓ 选择 · Enter 填入 · Esc 关闭</span>
        <button class="btn ghost" @click="emit('close')">关闭</button>
      </footer>
    </div>
  </div>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: var(--modal-overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 45;
}
.modal {
  width: 720px;
  max-width: calc(100vw - 40px);
  height: min(620px, calc(100vh - 40px));
  display: flex;
  flex-direction: column;
  background: var(--glass-fill-strong);
  backdrop-filter: blur(28px) saturate(185%);
  -webkit-backdrop-filter: blur(28px) saturate(185%);
  border: 1px solid var(--glass-stroke);
  border-radius: 20px;
  box-shadow: var(--shadow-popover);
  overflow: hidden;
}
.modal-head {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 16px 20px;
  background: var(--glass-fill);
  border-bottom: 1px solid var(--border);
}
.icon-btn {
  width: 30px;
  height: 30px;
  flex: 0 0 30px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  color: var(--muted);
  cursor: pointer;
}
.icon-btn:hover {
  border-color: var(--border);
  background: var(--surface-hover);
  color: var(--text);
}
.toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 12px 18px;
  background: var(--surface-subtle);
  border-bottom: 1px solid var(--border);
}
.filter-wrap {
  flex: 1;
  min-width: 0;
  height: 36px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 11px;
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 10px;
  color: var(--muted);
}
.filter-wrap:focus-within {
  border-color: var(--accent);
  box-shadow: 0 0 0 3px var(--accent-soft);
}
.filter {
  flex: 1;
  min-width: 0;
  height: 100%;
  box-sizing: border-box;
  background: transparent;
  border: 0;
  color: var(--text);
  padding: 0;
  font-size: 13px;
  outline: none;
}
.btn.danger {
  background: var(--danger);
  border-color: var(--danger);
  color: #fff;
}
.modal-body.list {
  flex: 1;
  min-height: 0;
  overflow-x: hidden;
  overflow-y: auto;
  scrollbar-gutter: stable;
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.row {
  display: flex;
  align-items: baseline;
  gap: 12px;
  width: 100%;
  text-align: left;
  background: transparent;
  border: 1px solid transparent;
  border-radius: 10px;
  padding: 8px 11px;
  color: var(--text);
  cursor: pointer;
  transition: background 120ms ease, border-color 120ms ease;
}
.row:hover {
  background: var(--surface-hover);
}
.row.active {
  background: var(--accent-soft);
  border-color: color-mix(in srgb, var(--accent) 36%, transparent);
}
.cmd {
  flex: 1;
  min-width: 0;
  background: transparent;
  border: none;
  padding: 0;
  font-family: Menlo, Monaco, monospace;
  font-size: 12px;
  color: var(--text);
  white-space: pre-wrap;
  word-break: break-all;
}
.time {
  flex: 0 0 auto;
  font-size: 11px;
  color: var(--muted);
  font-variant-numeric: tabular-nums;
}
.modal-foot {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 12px 20px;
  background: var(--surface-subtle);
  border-top: 1px solid var(--border);
}
.foot-hint {
  flex: 1;
  font-size: 11px;
  color: var(--muted);
}
.error {
  margin: 0;
  padding: 6px 8px;
  color: var(--danger);
  font-size: 12px;
  white-space: pre-wrap;
}
.empty {
  margin: 0;
}
</style>
