<script lang="ts" setup>
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { SearchAddon, type ISearchOptions } from '@xterm/addon-search'
import { Unicode11Addon } from '@xterm/addon-unicode11'
import { WebglAddon } from '@xterm/addon-webgl'
import { ArrowDown, ChevronDown, ChevronUp, Clipboard, ClipboardPaste, Search, ShieldAlert, X } from 'lucide-vue-next'
import '@xterm/xterm/css/xterm.css'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import { BroadcastWrite, ClientLog, ReadySession, ResizeSession, SessionCwd, WriteSession } from '../../wailsjs/go/main/App'
import {
  b64Decode,
  b64Encode,
  highlightChunk,
  type HighlightRuleLike,
  type SessionDataEvent,
} from '../lib/api'
import { isRemotePathDrag, readRemotePathDragPaths, remotePathsText } from '../lib/remotePathDrag'
import { shouldRecordTerminalCommand } from '../lib/terminalHistory'
import { detectDangerousCommand, extractTerminalLineCommand, type DangerousCommandMatch } from '../lib/commandGuard'

const props = defineProps<{
  sessionId: string
  active: boolean
  fontFamily?: string
  fontSize?: number
  lineHeight?: number
  scrollback?: number
  cursorBlink?: boolean
  cursorStyle?: string
  rules?: HighlightRuleLike[]
  broadcastIds?: string[]
  confirmMultiLinePaste?: boolean
  copyOnSelect?: boolean
  theme?: 'light' | 'dark'
  pureTerm?: boolean
  environment?: string
  hostLabel?: string
}>()

const emit = defineEmits<{
  (e: 'command', command: string): void
  (e: 'notice', message: string): void
  (e: 'feedback', message: string): void
}>()

interface PendingDangerousCommand {
  command: string
  matches: DangerousCommandMatch[]
  mode: 'enter' | 'execute' | 'paste'
  payload: string
  scope: 'prod' | 'broadcast'
}

const host = ref<HTMLDivElement | null>(null)
const pendingPaste = ref('')
const pendingDanger = ref<PendingDangerousCommand | null>(null)
const dangerCancelBtn = ref<HTMLButtonElement | null>(null)
const contextMenu = ref<{ x: number; y: number; hasSelection: boolean } | null>(null)
const contextMenuEl = ref<HTMLElement | null>(null)
const searchInput = ref<HTMLInputElement | null>(null)
const searchOpen = ref(false)
const searchQuery = ref('')
const searchCaseSensitive = ref(false)
const searchRegex = ref(false)
const searchWholeWord = ref(false)
const searchResult = ref({ index: 0, count: 0 })
const searchError = ref('')
const isScrolledUp = ref(false)
const scrollLinesAbove = ref(0)

let term: Terminal | null = null
let fit: FitAddon | null = null
let search: SearchAddon | null = null
let webgl: WebglAddon | null = null
let searchResultListener: { dispose(): void } | null = null
let webglContextLossListener: { dispose(): void } | null = null
let scrollListener: { dispose(): void } | null = null
let writeParsedListener: { dispose(): void } | null = null
let bufferChangeListener: { dispose(): void } | null = null
let offData: (() => void) | null = null
let observer: ResizeObserver | null = null
let lineBuffer = ''
let bypassingGuard = false

const DARK_THEME = {
  background: '#090c12',
  foreground: '#e2e8f0',
  cursor: '#e2d4b7',
  cursorAccent: '#090c12',
  selectionBackground: 'rgba(226, 212, 183, 0.24)',
  black: '#1c1f26',
  red: '#f87171',
  green: '#34d399',
  yellow: '#fbbf24',
  blue: '#60a5fa',
  magenta: '#c084fc',
  cyan: '#38bdf8',
  white: '#e2e8f0',
  brightBlack: '#64748b',
  brightRed: '#fca5a5',
  brightGreen: '#6ee7b7',
  brightYellow: '#fcd34d',
  brightBlue: '#93c5fd',
  brightMagenta: '#d8b4fe',
  brightCyan: '#7dd3fc',
  brightWhite: '#ffffff',
  scrollbarSliderBackground: 'transparent',
  scrollbarSliderHoverBackground: 'transparent',
  scrollbarSliderActiveBackground: 'transparent',
  overviewRulerBorder: '#00000000',
}

const LIGHT_THEME = {
  background: '#f8fbff',
  foreground: '#16202a',
  cursor: '#147e52',
  cursorAccent: '#f8fbff',
  selectionBackground: 'rgba(20, 126, 82, 0.18)',
  black: '#1f2937',
  red: '#c53c43',
  green: '#147e52',
  yellow: '#9a5b04',
  blue: '#165ecc',
  magenta: '#8838a8',
  cyan: '#0e7490',
  white: '#64748b',
  brightBlack: '#6b7280',
  brightRed: '#b42318',
  brightGreen: '#15803d',
  brightYellow: '#a16207',
  brightBlue: '#1d4ed8',
  brightMagenta: '#9333ea',
  brightCyan: '#0891b2',
  brightWhite: '#0f172a',
  scrollbarSliderBackground: 'transparent',
  scrollbarSliderHoverBackground: 'transparent',
  scrollbarSliderActiveBackground: 'transparent',
  overviewRulerBorder: '#00000000',
}

function terminalTheme() {
  return props.theme === 'light' ? LIGHT_THEME : DARK_THEME
}

function searchOptions(incremental = false): ISearchOptions {
  return {
    caseSensitive: searchCaseSensitive.value,
    regex: searchRegex.value,
    wholeWord: searchWholeWord.value,
    incremental,
    decorations: {
      matchBackground: '#665c20',
      matchBorder: '#d9b300',
      matchOverviewRuler: '#d9b300',
      activeMatchBackground: '#c97918',
      activeMatchBorder: '#ffd666',
      activeMatchColorOverviewRuler: '#f59e0b',
    },
  }
}

async function openSearch() {
  if (props.pureTerm) return
  searchOpen.value = true
  await nextTick()
  searchInput.value?.focus()
  searchInput.value?.select()
}

function closeSearch() {
  searchOpen.value = false
  searchError.value = ''
  searchResult.value = { index: 0, count: 0 }
  search?.clearDecorations()
  term?.focus()
}

function runSearch(direction: 'next' | 'previous' = 'next', incremental = false) {
  const query = searchQuery.value
  if (!query || !search) {
    search?.clearDecorations()
    searchResult.value = { index: 0, count: 0 }
    searchError.value = ''
    return
  }
  try {
    searchError.value = ''
    if (direction === 'previous') search.findPrevious(query, searchOptions())
    else search.findNext(query, searchOptions(incremental))
  } catch {
    search.clearDecorations()
    searchResult.value = { index: 0, count: 0 }
    searchError.value = '正则表达式无效'
  }
}

function onSearchKeydown(event: KeyboardEvent) {
  event.stopPropagation()
  if (event.key === 'Escape') {
    event.preventDefault()
    closeSearch()
    return
  }
  if (event.key === 'Enter') {
    event.preventDefault()
    runSearch(event.shiftKey ? 'previous' : 'next')
  }
}

function onWindowKeydown(event: KeyboardEvent) {
  if (!props.active || props.pureTerm || !event.metaKey || event.altKey || event.ctrlKey) return
  if (event.key.toLowerCase() !== 'f') return
  // SFTP dialogs (especially the online editor) own Cmd/Ctrl+F while open.
  // This listener runs on window capture, so check the DOM before the
  // terminal search can consume the shortcut underneath the dialog.
  if (document.querySelector('.sftp .overlay, body > .overlay')) return
  event.preventDefault()
  event.stopPropagation()
  void openSearch()
}

let lastSentCols = 0
let lastSentRows = 0
let resizeFitTimer: number | null = null
let resizeSessionTimer: number | null = null

function syncSize() {
  if (!term || !fit) return
  try {
    fit.fit()
  } catch {
    // Hidden pane (display:none) has no measurable size yet.
    return
  }
  const cols = term.cols
  const rows = term.rows
  if (cols < 2 || rows < 1 || (cols === lastSentCols && rows === lastSentRows)) return
  if (resizeSessionTimer !== null) window.clearTimeout(resizeSessionTimer)
  resizeSessionTimer = window.setTimeout(() => {
    resizeSessionTimer = null
    lastSentCols = cols
    lastSentRows = rows
    void ResizeSession(props.sessionId, cols, rows).catch(() => {})
  }, 40)
}

function scheduleSyncSize() {
  if (resizeFitTimer !== null) window.clearTimeout(resizeFitTimer)
  resizeFitTimer = window.setTimeout(() => {
    resizeFitTimer = null
    syncSize()
  }, 95)
}

/** Send keystrokes to this session, or to every broadcast target at once. */
let droppingRemotePath = false
function send(data: string) {
  if (!data) return
  const targets = droppingRemotePath ? [] : props.broadcastIds ?? []
  const payload = b64Encode(data)
  if (targets.length > 1 && targets.includes(props.sessionId)) {
    void BroadcastWrite(targets, payload).catch((e) => emit('notice', String(e)))
  } else {
    void WriteSession(props.sessionId, payload).catch((e) => emit('notice', `发送失败：${String(e)}`))
  }
}

function currentTerminalLine(): string {
  if (!term) return ''
  const buffer = term.buffer.active
  const line = buffer.getLine(buffer.baseY + buffer.cursorY)
  return line ? line.translateToString(true) : ''
}

/** Rebuild the command line the user typed so it can be recorded as history. */
function trackCommand(data: string) {
  if (data.startsWith('\x1b')) return // arrow keys, function keys, mouse reports
  const alternateBuffer = term?.buffer.active.type === 'alternate'
  if (alternateBuffer) {
    lineBuffer = ''
    return
  }
  for (const ch of data) {
    if (ch === '\r' || ch === '\n') {
      const command = lineBuffer
      lineBuffer = ''
      if (shouldRecordTerminalCommand(command, { alternateBuffer, currentLine: currentTerminalLine() })) {
        emit('command', command)
      }
    } else if (ch === '\x7f' || ch === '\b') {
      lineBuffer = lineBuffer.slice(0, -1)
    } else if (ch === '\x03' || ch === '\x04' || ch === '\x15') {
      lineBuffer = ''
    } else if (ch >= ' ') {
      lineBuffer += ch
    }
  }
}

function applyFont() {
  if (!term) return
  term.options.fontFamily = props.fontFamily || 'Menlo, Monaco, monospace'
  term.options.fontSize = props.fontSize || 13
  term.options.lineHeight = props.lineHeight || 1.25
  requestAnimationFrame(() => syncSize())
}

function guardActive(): boolean {
  if (props.pureTerm) return false
  if (props.environment === 'prod') return true
  const ids = props.broadcastIds ?? []
  return ids.length > 1 && ids.includes(props.sessionId)
}

function guardScope(): 'prod' | 'broadcast' {
  const ids = props.broadcastIds ?? []
  return ids.length > 1 && ids.includes(props.sessionId) ? 'broadcast' : 'prod'
}

function armDangerGuard(command: string, matches: DangerousCommandMatch[], mode: PendingDangerousCommand['mode'], payload: string) {
  pendingDanger.value = {
    command,
    matches,
    mode,
    payload,
    scope: guardScope(),
  }
  void nextTick(() => dangerCancelBtn.value?.focus())
}

function onPasteEvent(event: ClipboardEvent) {
  const text = event.clipboardData?.getData('text') ?? ''
  if (!text) return
  event.preventDefault()
  if (props.confirmMultiLinePaste && text.includes('\n')) {
    pendingPaste.value = text
    return
  }
  if (guardActive() && /[\r\n]/.test(text)) {
    const hits = detectDangerousCommand(text)
    if (hits.length > 0) {
      armDangerGuard(text.trim(), hits, 'paste', text)
      return
    }
  }
  term?.paste(text)
}

async function openContextMenu(event: MouseEvent) {
  event.preventDefault()
  event.stopPropagation()
  const width = 164
  const height = 78
  const margin = 8
  contextMenu.value = {
    x: Math.max(margin, Math.min(event.clientX, window.innerWidth - width - margin)),
    y: Math.max(margin, Math.min(event.clientY, window.innerHeight - height - margin)),
    hasSelection: term?.hasSelection() ?? false,
  }
  await nextTick()
  contextMenuEl.value?.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus()
}

function closeContextMenu() {
  contextMenu.value = null
}

function closeContextMenuOnPointer(event: PointerEvent) {
  if (!contextMenu.value) return
  const target = event.target as Node | null
  if (target && contextMenuEl.value?.contains(target)) return
  closeContextMenu()
}

function navigateContextMenu(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    event.preventDefault()
    closeContextMenu()
    term?.focus()
    return
  }
  if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
  const buttons = Array.from(contextMenuEl.value?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? [])
  if (buttons.length === 0) return
  event.preventDefault()
  const current = buttons.indexOf(document.activeElement as HTMLButtonElement)
  let next = current
  if (event.key === 'Home') next = 0
  else if (event.key === 'End') next = buttons.length - 1
  else if (event.key === 'ArrowDown') next = current < 0 ? 0 : (current + 1) % buttons.length
  else next = current <= 0 ? buttons.length - 1 : current - 1
  buttons[next]?.focus()
}

onMounted(() => {
  if (!host.value) return

  term = new Terminal({
    cursorBlink: props.cursorBlink ?? true,
    cursorStyle: (props.cursorStyle as 'block' | 'bar' | 'underline') ?? 'block',
    fontSize: props.fontSize || 13,
    lineHeight: props.lineHeight || 1.25,
    fontFamily: props.fontFamily || 'Menlo, Monaco, monospace',
    scrollback: props.scrollback || 10000,
    theme: terminalTheme(),
    // Hide the visual scrollbar rail while keeping wheel/trackpad scrollback active.
    overviewRuler: { width: 0 },
    allowProposedApi: true,
  })

  // 中文与 emoji 必须使用同一套现代宽度表，否则远端与本地会对光标列数产生分歧。
  const unicode11 = new Unicode11Addon()
  term.loadAddon(unicode11)
  search = new SearchAddon()
  term.loadAddon(search)
  fit = new FitAddon()
  term.loadAddon(fit)
  term.open(host.value)
  term.unicode.activeVersion = '11'

  try {
    const addon = new WebglAddon()
    const contextLossListener = addon.onContextLoss(() => {
      // WKWebView can reclaim a WebGL context while the app is in the
      // background. Releasing the addon restores xterm's built-in renderer.
      contextLossListener.dispose()
      addon.dispose()
      if (webgl === addon) webgl = null
      if (webglContextLossListener === contextLossListener) webglContextLossListener = null
    })
    try {
      term.loadAddon(addon)
    } catch (error) {
      contextLossListener.dispose()
      addon.dispose()
      throw error
    }
    webgl = addon
    webglContextLossListener = contextLossListener
  } catch {
    // WebGL is an acceleration path only; unsupported WKWebView/GPU setups use
    // xterm's built-in renderer without interrupting the SSH terminal.
    webglContextLossListener?.dispose()
    webglContextLossListener = null
    webgl?.dispose()
    webgl = null
  }

  searchResultListener = search.onDidChangeResults((result) => {
    searchResult.value = {
      index: result.resultIndex >= 0 ? result.resultIndex + 1 : 0,
      count: result.resultCount,
    }
  })

  term.attachCustomKeyEventHandler((event) => {
    if (props.pureTerm || event.type !== 'keydown') return true
    if (event.metaKey && !event.altKey && !event.ctrlKey && event.key.toLowerCase() === 'f') {
      event.preventDefault()
      void openSearch()
      return false
    }
    return true
  })

  term.onData((data: string) => {
    if (pendingDanger.value) return
    if (!bypassingGuard && guardActive() && term?.buffer.active.type !== 'alternate' && !data.startsWith('\x1b')) {
      if (data === '\r' || data === '\n') {
        const candidate = lineBuffer.trim() || extractTerminalLineCommand(currentTerminalLine())
        const hits = detectDangerousCommand(candidate)
        if (hits.length > 0) {
          armDangerGuard(candidate, hits, 'enter', data)
          return
        }
      } else if (data.includes('\r') || data.includes('\n')) {
        const candidate = `${lineBuffer}${data}`.replace(/[\r\n]+/g, '\n').trim()
        const hits = detectDangerousCommand(candidate)
        if (hits.length > 0) {
          armDangerGuard(candidate, hits, 'paste', data)
          return
        }
      }
    }
    trackCommand(data)
    send(data)
  })
  term.onSelectionChange(() => {
    if (contextMenu.value) contextMenu.value.hasSelection = term?.hasSelection() ?? false
    if (props.copyOnSelect && term?.hasSelection()) void copySelection()
  })
  scrollListener = term.onScroll(() => updateScrollState())
  writeParsedListener = term.onWriteParsed(() => updateScrollState())
  bufferChangeListener = term.buffer.onBufferChange(() => updateScrollState())
  host.value.addEventListener('paste', onPasteEvent)
  window.addEventListener('pointerdown', closeContextMenuOnPointer)
  window.addEventListener('keydown', onWindowKeydown, true)

  // Subscribe before telling the backend we are ready so the buffered banner
  // is not delivered into the void.
  offData = EventsOn('session:data', (event: SessionDataEvent) => {
    if (!event || event.sessionID !== props.sessionId) return
    const text = textDecoder.decode(b64Decode(event.dataB64))
    if (!props.active) {
      // 隐藏的标签暂停解析与写入，攒到可见时一次补上；攒太多就直接写，
      // 内存优先于完美回放。
      pausedOutput += text
      pausedBytes += text.length
      if (pausedBytes > MAX_PAUSED_OUTPUT) flushPausedOutput()
      return
    }
    writeOutput(text)
  })
  void ReadySession(props.sessionId).catch(() => {})

  observer = new ResizeObserver(() => {
    if (props.active) scheduleSyncSize()
  })
  observer.observe(host.value)

  if (props.active) {
    requestAnimationFrame(() => {
      syncSize()
      term?.focus()
      reportLayout()
    })
  }
})

// 隐藏标签的输出先攒在这里，切回可见时一次补上（见 session:data 处理）。
const textDecoder = new TextDecoder()
const MAX_PAUSED_OUTPUT = 4 * 1024 * 1024
let pausedOutput = ''
let pausedBytes = 0

function writeOutput(text: string) {
  const rules = props.rules ?? []
  term?.write(rules.length ? highlightChunk(text, rules) : text)
}

function flushPausedOutput() {
  const text = pausedOutput
  pausedOutput = ''
  pausedBytes = 0
  if (text) writeOutput(text)
}

let layoutReported = false

/**
 * Report the geometry the terminal actually measured. A pane that collapses to
 * zero height leaves the user staring at an empty rectangle while the logs stay
 * silent, so this makes that failure observable (the headless self-test asserts
 * on it).
 */
function reportLayout() {
  if (layoutReported) return
  const size = getLayout()
  if (size.width < 80 || size.height < 60 || size.rows < 3) {
    void ClientLog('error', `terminal layout collapsed: ${size.width}x${size.height} cols=${size.cols} rows=${size.rows}`)
    return
  }
  layoutReported = true
  void ClientLog('info', `terminal ready: ${size.width}x${size.height} cols=${size.cols} rows=${size.rows}`)
}

watch(
  () => props.active,
  (isActive) => {
    if (!isActive) {
      closeContextMenu()
      return
    }
    // 切回可见标签：把隐藏期间攒下的输出补进终端。
    flushPausedOutput()
    requestAnimationFrame(() => {
      syncSize()
      term?.focus()
    })
  },
)

watch(() => [props.fontFamily, props.fontSize, props.lineHeight], applyFont)
watch(() => props.scrollback, (value) => {
  if (term && value) term.options.scrollback = value
})
watch(() => props.theme, () => {
  if (term) term.options.theme = terminalTheme()
})
watch(searchQuery, () => {
  if (searchOpen.value) runSearch('next', true)
})
watch([searchCaseSensitive, searchRegex, searchWholeWord], () => {
  if (searchOpen.value) runSearch('next')
})

onBeforeUnmount(() => {
  offData?.()
  searchResultListener?.dispose()
  webglContextLossListener?.dispose()
  scrollListener?.dispose()
  writeParsedListener?.dispose()
  bufferChangeListener?.dispose()
  observer?.disconnect()
  if (resizeFitTimer !== null) {
    window.clearTimeout(resizeFitTimer)
    resizeFitTimer = null
  }
  if (resizeSessionTimer !== null) {
    window.clearTimeout(resizeSessionTimer)
    resizeSessionTimer = null
  }
  host.value?.removeEventListener('paste', onPasteEvent)
  window.removeEventListener('pointerdown', closeContextMenuOnPointer)
  window.removeEventListener('keydown', onWindowKeydown, true)
  term?.dispose()
  term = null
  fit = null
  search = null
  webgl = null
})

// ---------- exposed toolbox, used by the session toolbar ----------

function getSelection(): string {
  return term?.getSelection() ?? ''
}

async function copySelection(): Promise<number> {
  const text = getSelection()
  if (!text) return 0
  try {
    await navigator.clipboard.writeText(text)
    return text.length
  } catch {
    emit('notice', '复制失败：剪贴板不可用')
    return 0
  }
}

/** Paste from the system clipboard, honouring the multi-line confirmation. */
async function pasteFromClipboard(): Promise<void> {
  try {
    const text = await navigator.clipboard.readText()
    if (!text) return
    if (props.confirmMultiLinePaste && text.includes('\n')) {
      pendingPaste.value = text
      return
    }
    term?.paste(text)
  } catch {
    emit('notice', '粘贴失败：请在系统设置中允许剪贴板读取权限')
  }
}

async function copyFromContextMenu() {
  const count = await copySelection()
  closeContextMenu()
  term?.focus()
  if (count > 0) emit('feedback', `已复制 ${count} 个字符`)
}

async function pasteFromContextMenu() {
  closeContextMenu()
  await pasteFromClipboard()
  term?.focus()
}

function clear() {
  term?.clear()
}

function focus() {
  term?.focus()
}

function write(text: string) {
  term?.paste(text)
}

function onRemotePathDragOver(event: DragEvent) {
  if (!isRemotePathDrag(event.dataTransfer)) return
  event.preventDefault()
  event.stopPropagation()
  event.dataTransfer.dropEffect = 'copy'
}

async function onRemotePathDrop(event: DragEvent) {
  if (!isRemotePathDrag(event.dataTransfer)) return
  event.preventDefault()
  event.stopPropagation()
  if (!term) return
  const target = term
  const sessionId = props.sessionId
  try {
    // DataTransfer is readable only during the synchronous drop callback.
    const paths = readRemotePathDragPaths(event.dataTransfer)
    // Query the actual destination pane, not the shared tab or SFTP directory.
    const cwd = await SessionCwd(sessionId).catch(() => '')
    if (term !== target || props.sessionId !== sessionId) return
    const text = remotePathsText(paths, cwd)
    // Use xterm paste (including bracketed-paste support), never execute().
    // An explicit drop targets this pane only, even with broadcast enabled.
    droppingRemotePath = true
    term.paste(text)
    term.focus()
  } catch (e) {
    emit('notice', `拖入路径失败：${String(e)}`)
  } finally {
    droppingRemotePath = false
  }
}

/** Inject input through xterm's user-input path for the packaged self-test. */
function simulateInput(text: string) {
  term?.input(text, true)
}

/**
 * Execute a command through the terminal input path without treating it as a
 * clipboard paste. Bracketed-paste shells deliberately do not execute pasted
 * newlines, which made toolbar commands appear to do nothing.
 */
function executeNow(text: string) {
  if (!text) return
  const normalized = text.replace(/\r\n?/g, '\n').replace(/\n/g, '\r').replace(/\r+$/, '') + '\r'
  trackCommand(normalized)
  send(normalized)
  term?.focus()
}

function execute(text: string) {
  if (!text) return
  if (guardActive()) {
    const hits = detectDangerousCommand(text)
    if (hits.length > 0) {
      armDangerGuard(text.trim(), hits, 'execute', text)
      return
    }
  }
  executeNow(text)
}

/** Measured geometry, used by the layout self-check. */
function getLayout() {
  const el = host.value
  return {
    width: el?.clientWidth ?? 0,
    height: el?.clientHeight ?? 0,
    cols: term?.cols ?? 0,
    rows: term?.rows ?? 0,
  }
}

/** Last rendered lines, used for log export and for the headless self-test. */
function getBufferText(maxLines = 400): string {
  if (!term) return ''
  const buffer = term.buffer.active
  const start = Math.max(0, buffer.length - maxLines)
  const lines: string[] = []
  for (let i = start; i < buffer.length; i++) {
    const line = buffer.getLine(i)
    if (line) lines.push(line.translateToString(true))
  }
  return lines.join('\n')
}

function updateScrollState() {
  if (!term) {
    isScrolledUp.value = false
    scrollLinesAbove.value = 0
    return
  }
  const buffer = term.buffer.active
  if (buffer.type === 'alternate') {
    isScrolledUp.value = false
    scrollLinesAbove.value = 0
    return
  }
  const diff = Math.max(0, buffer.baseY - buffer.viewportY)
  scrollLinesAbove.value = diff
  isScrolledUp.value = diff > 2
}

function scrollToBottom() {
  term?.scrollToBottom()
  term?.focus()
  updateScrollState()
}

function confirmDanger() {
  const pending = pendingDanger.value
  pendingDanger.value = null
  if (!pending) return
  if (pending.mode === 'execute') {
    executeNow(pending.payload)
    return
  }
  if (pending.mode === 'paste') {
    bypassingGuard = true
    try {
      term?.paste(pending.payload)
    } finally {
      bypassingGuard = false
    }
    term?.focus()
    return
  }
  trackCommand(pending.payload)
  send(pending.payload)
  term?.focus()
}

function cancelDanger() {
  const pending = pendingDanger.value
  pendingDanger.value = null
  if (pending?.mode === 'enter') {
    lineBuffer = ''
    send('\x03')
  }
  term?.focus()
}

function confirmPaste() {
  const text = pendingPaste.value
  pendingPaste.value = ''
  if (text) {
    bypassingGuard = true
    try {
      term?.paste(text)
    } finally {
      bypassingGuard = false
    }
  }
}

defineExpose({ copySelection, pasteFromClipboard, clear, focus, openSearch, closeSearch, getSelection, write, simulateInput, execute, getLayout, getBufferText })
</script>

<template>
  <div class="term-wrap">
    <div ref="host" class="term-host" @contextmenu.prevent.stop="openContextMenu" @dragover.capture="onRemotePathDragOver" @drop.capture="onRemotePathDrop"></div>

    <Transition name="glass-popover">
      <button
        v-if="isScrolledUp"
        type="button"
        class="scroll-bottom-pill"
        :title="`上方还有 ${scrollLinesAbove} 行新输出，点击回到底部`"
        @click="scrollToBottom"
      >
        <ArrowDown :size="13" />
        <span>回到底部</span>
      </button>
    </Transition>

    <Transition name="glass-popover">
    <section v-if="searchOpen" class="terminal-search" role="search" @keydown="onSearchKeydown">
      <Search :size="15" aria-hidden="true" />
      <input
        ref="searchInput"
        v-model="searchQuery"
        type="text"
        placeholder="在终端中搜索"
        aria-label="在终端回滚内容中搜索"
        autocomplete="off"
        spellcheck="false"
      />
      <span class="search-count" :class="{ error: searchError }">{{ searchError || `${searchResult.index}/${searchResult.count}` }}</span>
      <button type="button" title="上一个匹配（⇧Enter）" aria-label="上一个匹配" @click="runSearch('previous')">
        <ChevronUp :size="15" />
      </button>
      <button type="button" title="下一个匹配（Enter）" aria-label="下一个匹配" @click="runSearch('next')">
        <ChevronDown :size="15" />
      </button>
      <button type="button" title="关闭搜索（Esc）" aria-label="关闭搜索" @click="closeSearch">
        <X :size="15" />
      </button>
      <div class="search-options" aria-label="搜索选项">
        <button type="button" :class="{ active: searchCaseSensitive }" :aria-pressed="searchCaseSensitive" @click="searchCaseSensitive = !searchCaseSensitive">区分大小写</button>
        <button type="button" :class="{ active: searchRegex }" :aria-pressed="searchRegex" @click="searchRegex = !searchRegex">正则</button>
        <button type="button" :class="{ active: searchWholeWord }" :aria-pressed="searchWholeWord" @click="searchWholeWord = !searchWholeWord">全词</button>
      </div>
    </section>
    </Transition>

    <div v-if="pendingPaste" class="paste-guard">
      <div class="paste-card">
        <div class="paste-title">多行粘贴内容，请确认</div>
        <div v-if="guardActive() && detectDangerousCommand(pendingPaste).length" class="danger-tags">
          <span v-for="hit in detectDangerousCommand(pendingPaste)" :key="hit.id" class="danger-tag">
            <ShieldAlert :size="12" />{{ hit.label }}
          </span>
        </div>
        <pre class="paste-body">{{ pendingPaste.slice(0, 2000) }}</pre>
        <div class="paste-actions">
          <button class="btn ghost" @click="pendingPaste = ''">取消</button>
          <button
            class="btn"
            :class="guardActive() && detectDangerousCommand(pendingPaste).length ? 'danger' : 'primary'"
            @click="confirmPaste"
          >{{ guardActive() && detectDangerousCommand(pendingPaste).length ? '确认粘贴高危内容' : '粘贴' }}</button>
        </div>
      </div>
    </div>

    <div
      v-if="pendingDanger"
      class="paste-guard danger-guard"
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="danger-guard-title"
      @keydown.esc.prevent="cancelDanger"
    >
      <div class="paste-card danger-card">
        <div class="danger-head">
          <span class="danger-icon" aria-hidden="true"><ShieldAlert :size="18" /></span>
          <div>
            <div id="danger-guard-title" class="paste-title">
              {{ pendingDanger.scope === 'broadcast' ? '多端广播高危命令拦截' : '生产环境高危命令拦截' }}
            </div>
            <p class="danger-sub">
              {{
                pendingDanger.scope === 'broadcast'
                  ? `当前已开启输入广播（${props.broadcastIds?.length ?? 0} 个会话），该命令将同时下发至多台主机`
                  : `当前主机「${props.hostLabel || '生产环境'}」标记为生产环境，请确认风险后再执行`
              }}
            </p>
          </div>
        </div>
        <div class="danger-tags">
          <span v-for="hit in pendingDanger.matches" :key="hit.id" class="danger-tag" :title="hit.reason">
            {{ hit.label }}
          </span>
        </div>
        <pre class="paste-body danger-body">{{ pendingDanger.command.slice(0, 1200) }}</pre>
        <p class="danger-reason">{{ pendingDanger.matches[0]?.reason }}</p>
        <div class="paste-actions">
          <button ref="dangerCancelBtn" type="button" class="btn ghost" @click="cancelDanger">
            {{ pendingDanger.mode === 'enter' ? '取消并中断 (^C)' : '取消执行' }}
          </button>
          <button type="button" class="btn danger" @click="confirmDanger">确认仍要执行</button>
        </div>
      </div>
    </div>

    <Teleport to="body">
      <Transition name="glass-popover">
      <section
        v-if="contextMenu"
        ref="contextMenuEl"
        class="terminal-context-menu"
        :style="{ left: `${contextMenu.x}px`, top: `${contextMenu.y}px` }"
        role="menu"
        aria-label="终端剪贴板操作"
        @contextmenu.prevent
        @keydown="navigateContextMenu"
      >
        <button type="button" role="menuitem" :disabled="!contextMenu.hasSelection" @click="copyFromContextMenu">
          <Clipboard :size="14" />
          <span>复制</span>
          <kbd>⌘C</kbd>
        </button>
        <button type="button" role="menuitem" @click="pasteFromContextMenu">
          <ClipboardPaste :size="14" />
          <span>粘贴</span>
          <kbd>⌘V</kbd>
        </button>
      </section>
      </Transition>
    </Teleport>
  </div>
</template>

<style scoped>
.term-wrap {
  position: relative;
  width: 100%;
  height: 100%;
  box-sizing: border-box;
  padding: 10px 12px;
  background: var(--terminal-bg);
}

.term-host {
  width: 100%;
  height: 100%;
  padding: 0;
  background: transparent;
}

.term-host :deep(.xterm-viewport) {
  scrollbar-width: none;
}

.term-host :deep(.xterm-viewport::-webkit-scrollbar) {
  display: none !important;
}

.term-host :deep(.xterm-scrollable-element > .scrollbar.vertical) {
  width: 7px !important;
  opacity: 0;
  transition: opacity 180ms ease;
}

.term-wrap:hover :deep(.xterm-scrollable-element > .scrollbar.vertical),
.term-host :deep(.xterm-scrollable-element > .scrollbar.vertical.visible),
.term-host :deep(.xterm-scrollable-element > .scrollbar.vertical:hover) {
  opacity: 0.9;
}

.term-host :deep(.xterm-scrollable-element > .scrollbar.vertical > .slider) {
  width: 5px !important;
  left: 1px !important;
  border-radius: 999px;
  background: var(--scrollbar) !important;
}

.term-host :deep(.xterm-scrollable-element > .scrollbar.vertical > .slider:hover),
.term-host :deep(.xterm-scrollable-element > .scrollbar.vertical > .slider.active) {
  background: var(--scrollbar-hover) !important;
}

.scroll-bottom-pill {
  position: absolute;
  right: 16px;
  bottom: 14px;
  z-index: 10;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 11px;
  border-radius: 999px;
  border: 1px solid var(--glass-stroke);
  background: var(--glass-fill-strong);
  backdrop-filter: blur(18px) saturate(180%);
  -webkit-backdrop-filter: blur(18px) saturate(180%);
  color: var(--text);
  font-size: 11.5px;
  font-weight: 550;
  box-shadow: var(--shadow-popover);
  cursor: pointer;
  transition: transform 160ms var(--ease-out), border-color 160ms ease, color 160ms ease;
}

.scroll-bottom-pill:hover {
  color: var(--accent);
  border-color: var(--border-strong);
  transform: translateY(-1px);
}

.scroll-bottom-pill:active {
  transform: translateY(0);
}

.terminal-search {
  position: absolute;
  z-index: 12;
  top: 10px;
  right: 12px;
  width: min(510px, calc(100% - 24px));
  min-height: 38px;
  box-sizing: border-box;
  display: grid;
  grid-template-columns: 18px minmax(0, 1fr) 56px 30px 30px 30px;
  align-items: center;
  gap: 4px;
  padding: 5px 6px 5px 10px;
  color: var(--text);
  background: var(--glass-fill-strong);
  backdrop-filter: blur(24px) saturate(180%);
  -webkit-backdrop-filter: blur(24px) saturate(180%);
  border: 1px solid var(--glass-stroke);
  border-radius: 12px;
  box-shadow: var(--shadow-popover);
}

.terminal-search > svg {
  color: var(--muted);
}

.terminal-search input {
  width: 100%;
  height: 28px;
  box-sizing: border-box;
  padding: 0 8px;
  color: var(--text);
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  outline: none;
  font: inherit;
  font-size: 12px;
}

.terminal-search input:focus {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft);
}

.search-count {
  overflow: hidden;
  color: var(--muted);
  font-size: 11px;
  text-align: center;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.search-count.error {
  color: var(--danger);
}

.terminal-search > button {
  width: 30px;
  height: 28px;
  display: grid;
  place-items: center;
  padding: 0;
  color: var(--muted-strong);
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  cursor: pointer;
}

.terminal-search > button:hover,
.terminal-search > button:focus-visible {
  color: var(--text);
  background: var(--surface-hover);
  border-color: var(--border);
  outline: none;
}

.search-options {
  grid-column: 2 / -1;
  height: 24px;
  display: flex;
  align-items: center;
  gap: 4px;
}

.search-options button {
  height: 22px;
  padding: 0 7px;
  color: var(--muted);
  background: transparent;
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  font-size: 10.5px;
  cursor: pointer;
}

.search-options button.active {
  color: var(--accent);
  background: var(--accent-soft);
  border-color: var(--accent);
}

.terminal-context-menu {
  position: fixed;
  z-index: 100;
  width: 164px;
  box-sizing: border-box;
  padding: 5px;
  overflow: hidden;
  background: var(--panel);
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-md);
  box-shadow: var(--shadow-popover);
}

.terminal-context-menu button {
  width: 100%;
  height: 32px;
  display: grid;
  grid-template-columns: 16px 1fr auto;
  align-items: center;
  gap: 8px;
  padding: 0 8px;
  color: var(--muted-strong);
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  font-size: 11.5px;
  text-align: left;
  cursor: pointer;
}

.terminal-context-menu button:hover:not(:disabled),
.terminal-context-menu button:focus-visible {
  color: var(--text);
  background: var(--surface-hover);
  border-color: var(--border);
  outline: none;
}

.terminal-context-menu button:active:not(:disabled) {
  color: var(--accent);
  background: var(--accent-soft);
}

.terminal-context-menu button:disabled {
  opacity: 0.42;
  cursor: default;
}

.terminal-context-menu kbd {
  color: var(--muted);
  font-family: inherit;
  font-size: 10px;
}

.paste-guard {
  position: absolute;
  inset: 0;
  background: var(--overlay);
  backdrop-filter: blur(8px);
  -webkit-backdrop-filter: blur(8px);
  display: grid;
  place-items: center;
  z-index: 20;
}

.paste-card {
  width: min(560px, 88%);
  background: var(--glass-fill-strong);
  backdrop-filter: blur(26px) saturate(185%);
  -webkit-backdrop-filter: blur(26px) saturate(185%);
  border: 1px solid var(--glass-stroke);
  border-radius: 16px;
  padding: 18px 20px;
  box-shadow: var(--shadow-popover);
}

.danger-card {
  border-color: color-mix(in srgb, var(--danger) 48%, var(--glass-stroke));
}

.danger-head {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  margin-bottom: 10px;
}

.danger-icon {
  width: 36px;
  height: 36px;
  flex: 0 0 36px;
  display: grid;
  place-items: center;
  border-radius: 10px;
  background: var(--danger-soft);
  border: 1px solid var(--danger-border);
  color: var(--danger);
}

.danger-head .paste-title {
  margin-bottom: 3px;
  color: var(--danger);
}

.danger-sub {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--muted);
}

.danger-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 10px;
}

.danger-tag {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  color: var(--danger-text);
  background: var(--danger-soft);
  border: 1px solid var(--danger-border);
}

.danger-body {
  border-color: var(--danger-border);
  margin-bottom: 8px;
}

.danger-reason {
  margin: 0 0 14px;
  font-size: 11.5px;
  color: var(--muted-strong);
  line-height: 1.5;
}

.btn.danger {
  background: var(--danger);
  border-color: var(--danger);
  color: #ffffff;
}

.paste-title {
  font-size: 13px;
  font-weight: 600;
  margin-bottom: 8px;
}

.paste-body {
  max-height: 220px;
  overflow: auto;
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: 8px 10px;
  font-size: 11.5px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-all;
  margin: 0 0 12px;
}

.paste-actions {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
}
</style>
