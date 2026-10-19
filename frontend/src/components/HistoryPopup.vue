<script lang="ts" setup>
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { model } from '../../wailsjs/go/models'
import { ClearHistory, History } from '../../wailsjs/go/main/App'
import { errorText } from '../lib/api'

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
    <div class="modal">
      <header class="modal-head">
        <h2>命令历史</h2>
        <button class="mini" title="关闭（Esc）" @click="emit('close')">✕</button>
      </header>

      <div class="toolbar">
        <input
          ref="filterRef"
          v-model="filter"
          class="filter"
          placeholder="过滤命令（支持子串）"
          spellcheck="false"
        />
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
  width: 680px;
  max-width: calc(100vw - 40px);
  height: min(600px, calc(100vh - 40px));
  display: flex;
  flex-direction: column;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 12px;
  box-shadow: var(--shadow-popover);
  overflow: hidden;
}
.modal-head {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 16px;
  border-bottom: 1px solid var(--border);
}
.modal-head h2 {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
}
.toolbar {
  display: flex;
  gap: 8px;
  padding: 10px 16px;
  border-bottom: 1px solid var(--border);
}
.filter {
  flex: 1;
  min-width: 0;
  height: 34px;
  box-sizing: border-box;
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 7px;
  color: var(--text);
  padding: 8px 10px;
  font-size: 13px;
  outline: none;
}
.filter:focus {
  border-color: var(--accent);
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
  padding: 8px;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.row {
  display: flex;
  align-items: baseline;
  gap: 12px;
  width: 100%;
  text-align: left;
  background: transparent;
  border: 1px solid transparent;
  border-radius: 7px;
  padding: 7px 9px;
  color: var(--text);
  cursor: pointer;
}
.row:hover {
  background: var(--surface-hover);
}
.row.active {
  background: var(--surface-hover);
  border-color: var(--border-strong);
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
}
.modal-foot {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 12px 16px;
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
