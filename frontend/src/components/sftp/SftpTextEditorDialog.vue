<script lang="ts" setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  ChevronDown,
  ChevronUp,
  CircleAlert,
  CircleCheck,
  FilePenLine,
  LoaderCircle,
  Search,
  X,
} from 'lucide-vue-next'
import { SftpReadFile, SftpWriteFile } from '../../../wailsjs/go/main/App'
import { errorText } from '../../lib/api'
import { formatBytes } from '../../lib/sftpFiles'
import './sftpDialogs.css'

interface EditorNotice {
  kind: 'loading' | 'success' | 'error'
  text: string
}

const props = defineProps<{
  sessionId: string
  path: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'confirm-discard', payload: { path: string; name: string }): void
  (e: 'notice', message: string): void
  (e: 'error', message: string): void
}>()

const READ_LIMIT = 2 * 1024 * 1024
const SAVE_LIMIT = 1024 * 1024

const text = ref('')
const original = ref('')
const bytes = ref(0)
const draftBytes = ref(0)
const loading = ref(false)
const saving = ref(false)
const loadFailed = ref(false)
const notice = ref<EditorNotice | null>(null)
const textareaRef = ref<HTMLTextAreaElement | null>(null)
const searchInputRef = ref<HTMLInputElement | null>(null)
const searchOpen = ref(false)
const searchQuery = ref('')
const searchCaseSensitive = ref(false)
const searchIndex = ref(0)

let bytesTimer: number | null = null

const fileName = computed(() => props.path.split('/').pop() || props.path)
const tooBigToSave = computed(() => bytes.value > SAVE_LIMIT)
const dirty = computed(() => text.value !== original.value)

const searchMatches = computed(() => {
  const query = searchQuery.value
  if (!query) return []
  const source = searchCaseSensitive.value ? text.value : text.value.toLocaleLowerCase()
  const needle = searchCaseSensitive.value ? query : query.toLocaleLowerCase()
  const matches: Array<{ start: number; end: number }> = []
  let from = 0
  while (from <= source.length - needle.length) {
    const start = source.indexOf(needle, from)
    if (start < 0) break
    matches.push({ start, end: start + needle.length })
    from = start + Math.max(needle.length, 1)
  }
  return matches
})
const searchCount = computed(() => searchMatches.value.length)
const searchPosition = computed(() => (searchCount.value ? searchIndex.value + 1 : 0))

watch(
  text,
  (val) => {
    if (bytesTimer !== null) window.clearTimeout(bytesTimer)
    bytesTimer = window.setTimeout(() => {
      bytesTimer = null
      draftBytes.value = new TextEncoder().encode(val).length
    }, 250)
  },
  { immediate: true },
)

function visualLineAt(index: number, textarea: HTMLTextAreaElement): number {
  const style = getComputedStyle(textarea)
  const padding = (Number.parseFloat(style.paddingLeft) || 0) + (Number.parseFloat(style.paddingRight) || 0)
  const width = Math.max(1, textarea.clientWidth - padding)
  const canvas = document.createElement('canvas')
  const context = canvas.getContext('2d')
  if (!context) return Math.floor(text.value.slice(0, index).split('\n').length - 1)
  context.font = style.font || `${style.fontSize} ${style.fontFamily}`
  const before = text.value.slice(0, index).split('\n')
  let visualLine = 0
  for (const line of before) {
    visualLine += Math.max(1, Math.ceil(context.measureText(line).width / width))
  }
  return Math.max(0, visualLine - 1)
}

function scrollSearchMatch(match: { start: number; end: number }) {
  const textarea = textareaRef.value
  if (!textarea) return
  const style = getComputedStyle(textarea)
  const lineHeight = Number.parseFloat(style.lineHeight) || Number.parseFloat(style.fontSize) * 1.55 || 18
  const visualLine = visualLineAt(match.start, textarea)
  const target = visualLine * lineHeight - textarea.clientHeight * 0.38
  const maxScroll = Math.max(0, textarea.scrollHeight - textarea.clientHeight)
  textarea.scrollTop = Math.min(maxScroll, Math.max(0, target))
}

function selectSearchMatch(focus = false) {
  const match = searchMatches.value[searchIndex.value]
  if (!match || !textareaRef.value) return
  if (focus) textareaRef.value.focus()
  textareaRef.value.setSelectionRange(match.start, match.end)
  scrollSearchMatch(match)
}

function openSearch() {
  searchOpen.value = true
  void nextTick(() => {
    searchInputRef.value?.focus()
    searchInputRef.value?.select()
    selectSearchMatch()
  })
}

function closeSearch() {
  searchOpen.value = false
  searchQuery.value = ''
  searchIndex.value = 0
  void nextTick(() => textareaRef.value?.focus())
}

function moveSearch(direction: 1 | -1) {
  const count = searchCount.value
  if (!count) return
  searchIndex.value = (searchIndex.value + direction + count) % count
  void nextTick(() => selectSearchMatch(true))
}

function refreshSearch() {
  const count = searchCount.value
  searchIndex.value = count ? Math.min(searchIndex.value, count - 1) : 0
  void nextTick(() => selectSearchMatch())
}

watch([searchQuery, searchCaseSensitive], refreshSearch)

function onEditorKeydown(event: KeyboardEvent) {
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'f') {
    event.preventDefault()
    openSearch()
    return
  }
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
    event.preventDefault()
    if (!loading.value && !saving.value && !loadFailed.value && !tooBigToSave.value) {
      void save()
    }
    return
  }
  if (event.key === 'Escape' && searchOpen.value) {
    event.preventDefault()
    closeSearch()
  }
}

function onSearchKeydown(event: KeyboardEvent) {
  if (event.key === 'Enter') {
    event.preventDefault()
    moveSearch(event.shiftKey ? -1 : 1)
  } else if (event.key === 'Escape') {
    event.preventDefault()
    closeSearch()
  }
}

async function loadContent() {
  if (!props.path || loading.value) return
  loading.value = true
  loadFailed.value = false
  notice.value = { kind: 'loading', text: `正在读取 ${fileName.value}…` }
  try {
    const body = await SftpReadFile(props.sessionId, props.path, READ_LIMIT)
    text.value = body ?? ''
    original.value = text.value
    bytes.value = new TextEncoder().encode(text.value).length
    notice.value = { kind: 'success', text: `已加载 · ${formatBytes(bytes.value)}` }
  } catch (e) {
    loadFailed.value = true
    const message = errorText(e)
    notice.value = { kind: 'error', text: `读取失败：${message}` }
    emit('error', `读取 ${fileName.value}：${message}`)
  } finally {
    loading.value = false
  }
}

async function save() {
  if (!props.sessionId) return
  if (tooBigToSave.value) {
    const msg = `文件超过 1 MB（${formatBytes(bytes.value)}），已禁止保存以免破坏内容`
    notice.value = { kind: 'error', text: msg }
    emit('error', `保存：${msg}`)
    return
  }
  saving.value = true
  notice.value = { kind: 'loading', text: '正在保存到远程主机…' }
  try {
    await SftpWriteFile(props.sessionId, props.path, text.value)
    original.value = text.value
    bytes.value = new TextEncoder().encode(text.value).length
    notice.value = { kind: 'success', text: `保存成功 · ${formatBytes(bytes.value)}` }
    emit('notice', `“${fileName.value}”已保存`)
  } catch (e) {
    const message = errorText(e)
    notice.value = { kind: 'error', text: `保存失败：${message}` }
    emit('error', `保存：${message}`)
  } finally {
    saving.value = false
  }
}

function requestClose() {
  if (saving.value) return
  if (dirty.value) {
    emit('confirm-discard', { path: props.path, name: fileName.value })
    return
  }
  emit('close')
}

watch(() => [props.sessionId, props.path], () => {
  text.value = ''
  original.value = ''
  bytes.value = 0
  loadFailed.value = false
  searchOpen.value = false
  searchQuery.value = ''
  searchIndex.value = 0
  void loadContent()
})

onMounted(() => void loadContent())
onBeforeUnmount(() => {
  if (bytesTimer !== null) window.clearTimeout(bytesTimer)
})

defineExpose({
  openSearch,
  save,
  requestClose,
  canSave: () => !loading.value && !saving.value && !loadFailed.value && !tooBigToSave.value,
})
</script>

<template>
  <div class="sftp-dialog-overlay" @click.self="requestClose">
    <section class="card sftp-glass-dialog editor-dialog" role="dialog" aria-modal="true" aria-labelledby="editor-dialog-title">
      <header class="sftp-dialog-head">
        <span class="sftp-dialog-icon"><FilePenLine :size="18" /></span>
        <span class="sftp-dialog-titles">
          <span class="sftp-dialog-title-row">
            <strong id="editor-dialog-title">{{ fileName }}</strong>
            <span v-if="dirty" class="editor-dirty-pill">未保存</span>
          </span>
          <small :title="path">{{ path }}</small>
        </span>
        <span
          v-if="notice && notice.kind !== 'error'"
          class="sftp-status-pill"
          :class="notice.kind"
          role="status"
          aria-live="polite"
        >
          <LoaderCircle v-if="notice.kind === 'loading'" class="sftp-spin" :size="12" />
          <CircleCheck v-else :size="12" />
          <span>{{ notice.text }}</span>
        </span>
        <button class="mini icon-only sftp-dialog-close" title="关闭" aria-label="关闭文件编辑器" @click="requestClose">
          <X :size="14" />
        </button>
      </header>

      <div class="editor-dialog-body">
        <p v-if="tooBigToSave" class="editor-banner warn">
          <CircleAlert :size="14" />
          <span>文件大小 {{ formatBytes(bytes) }}，超过 1 MB，不适合作为文本编辑（可能是二进制文件），保存已被禁用。</span>
        </p>
        <div v-if="notice && notice.kind === 'error'" class="editor-banner error" role="status" aria-live="polite">
          <CircleAlert :size="14" />
          <span>{{ notice.text }}</span>
        </div>
        <div v-if="searchOpen" class="editor-search" role="search">
          <Search :size="14" aria-hidden="true" />
          <input
            ref="searchInputRef"
            v-model="searchQuery"
            type="search"
            placeholder="搜索当前文件"
            aria-label="搜索当前文件"
            @keydown="onSearchKeydown"
          />
          <span class="editor-search-count" :class="{ empty: searchQuery && !searchCount }">
            {{ searchQuery ? `${searchPosition}/${searchCount}` : '输入关键词' }}
          </span>
          <button
            type="button"
            class="editor-search-option"
            :class="{ active: searchCaseSensitive }"
            :aria-pressed="searchCaseSensitive"
            title="区分大小写"
            @click="searchCaseSensitive = !searchCaseSensitive"
          >Aa</button>
          <button type="button" title="上一个（Shift+Enter）" aria-label="上一个匹配" @click="moveSearch(-1)"><ChevronUp :size="15" /></button>
          <button type="button" title="下一个（Enter）" aria-label="下一个匹配" @click="moveSearch(1)"><ChevronDown :size="15" /></button>
          <button type="button" title="关闭搜索（Esc）" aria-label="关闭搜索" @click="closeSearch"><X :size="15" /></button>
        </div>
        <textarea
          ref="textareaRef"
          v-model="text"
          class="editor"
          spellcheck="false"
          :disabled="loading || loadFailed"
          @keydown="onEditorKeydown"
        ></textarea>
      </div>

      <footer class="sftp-dialog-foot">
        <span class="sftp-foot-meta">
          <span>{{ formatBytes(draftBytes) }}</span>
          <span class="sftp-foot-dot" aria-hidden="true">·</span>
          <span>⌘S 保存 · ⌘F 搜索</span>
        </span>
        <span class="sftp-foot-spacer"></span>
        <button class="btn sftp-btn-glass" type="button" @click="searchOpen ? closeSearch() : openSearch()">
          <Search :size="13" />搜索
        </button>
        <button v-if="loadFailed" class="btn sftp-btn-glass" :disabled="loading" @click="loadContent">重试</button>
        <button class="btn sftp-btn-glass" @click="requestClose">关闭</button>
        <button class="btn sftp-btn-save" :disabled="loading || saving || loadFailed || tooBigToSave" @click="save">
          {{ saving ? '保存中…' : '保存' }}
        </button>
      </footer>
    </section>
  </div>
</template>

<style scoped>
.editor-dirty-pill {
  flex: 0 0 auto;
  padding: 1px 7px;
  border-radius: 999px;
  font-size: 10px;
  font-weight: 600;
  color: #b45309;
  background: rgba(245, 158, 11, 0.15);
  border: 1px solid rgba(245, 158, 11, 0.3);
}
:global(:root[data-theme='dark'] .editor-dirty-pill) {
  color: #fbbf24;
  background: rgba(251, 191, 36, 0.16);
  border-color: rgba(251, 191, 36, 0.28);
}

.editor-dialog-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 14px 18px;
}

.editor-banner {
  display: flex;
  align-items: center;
  gap: 7px;
  margin: 0;
  padding: 8px 11px;
  border-radius: 10px;
  font-size: 11.5px;
  line-height: 1.5;
}
.editor-banner.warn,
.editor-banner.error {
  color: #c23030;
  background: rgba(239, 68, 68, 0.09);
  border: 1px solid rgba(239, 68, 68, 0.22);
}
:global(:root[data-theme='dark'] .editor-banner.warn),
:global(:root[data-theme='dark'] .editor-banner.error) {
  color: #fda4af;
  background: rgba(239, 68, 68, 0.15);
  border-color: rgba(248, 113, 113, 0.26);
}

.editor-search {
  display: flex;
  align-items: center;
  gap: 5px;
  min-height: 34px;
  padding: 4px 6px 4px 9px;
  color: var(--muted-strong);
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: 7px;
}
.editor-search input {
  flex: 1;
  min-width: 0;
  border: 0;
  outline: none;
  color: var(--text);
  background: transparent;
  font: inherit;
  font-size: 12px;
}
.editor-search input::placeholder {
  color: var(--muted);
}
.editor-search-count {
  min-width: 52px;
  color: var(--muted);
  font-size: 11px;
  text-align: center;
  white-space: nowrap;
}
.editor-search-count.empty {
  color: var(--danger-text);
}
.editor-search button {
  display: grid;
  width: 24px;
  height: 24px;
  place-items: center;
  padding: 0;
  color: var(--muted-strong);
  background: transparent;
  border: 0;
  border-radius: 4px;
  cursor: pointer;
}
.editor-search button:hover,
.editor-search button:focus-visible,
.editor-search button.active {
  color: var(--text);
  background: var(--surface-hover);
}
.editor-search-option {
  width: 28px !important;
  font-size: 11px;
  font-weight: 700;
}

.editor {
  flex: 1;
  width: 100%;
  min-height: 0;
  box-sizing: border-box;
  resize: none;
  background: rgba(255, 255, 255, 0.66);
  color: var(--text);
  border: 1px solid rgba(15, 23, 42, 0.1);
  border-radius: 12px;
  padding: 12px 14px;
  font-family: Menlo, Monaco, monospace;
  font-size: 12.5px;
  line-height: 1.62;
  box-shadow: inset 0 1px 3px rgba(15, 23, 42, 0.05);
  outline: none;
  transition: border-color 180ms ease, box-shadow 180ms ease, background 180ms ease;
}
.editor:focus {
  background: rgba(255, 255, 255, 0.82);
  border-color: rgba(37, 118, 91, 0.42);
  box-shadow:
    inset 0 1px 2px rgba(15, 23, 42, 0.04),
    0 0 0 3px rgba(37, 118, 91, 0.12);
}
:global(:root[data-theme='dark'] .editor-dialog .editor) {
  background: rgba(11, 15, 22, 0.68);
  border-color: rgba(255, 255, 255, 0.1);
  box-shadow: inset 0 1px 4px rgba(0, 0, 0, 0.32);
}
:global(:root[data-theme='dark'] .editor-dialog .editor:focus) {
  background: rgba(11, 15, 22, 0.82);
  border-color: rgba(52, 199, 148, 0.46);
  box-shadow:
    inset 0 1px 3px rgba(0, 0, 0, 0.28),
    0 0 0 3px rgba(52, 199, 148, 0.14);
}
</style>
