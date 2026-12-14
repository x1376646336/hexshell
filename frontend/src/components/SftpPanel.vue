<script lang="ts" setup>
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  ArrowDownToLine,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  ArchiveRestore,
  CircleAlert,
  ClipboardPaste,
  ChevronDown,
  ChevronUp,
  File,
  FileImage,
  FilePenLine,
  FileText,
  ExternalLink,
  Eye,
  EyeOff,
  FolderOpen,
  FolderPlus,
  FolderUp,
  House,
  Link,
  LayoutGrid,
  List,
  LoaderCircle,
  MoreHorizontal,
  Pencil,
  RefreshCw,
  Rocket,
  Search,
  Shield,
  Trash2,
  Upload,
  X,
} from 'lucide-vue-next'
import { model } from '../../wailsjs/go/models'
import {
  ClearSyncHistory,
  ClipboardFiles,
  OpenPath,
  PickLocalDir,
  PickLocalFiles,
  CancelTransfer,
  SftpDelete,
  SftpDownload,
  SftpExtract,
  SftpHome,
  SftpList,
  SftpMkdir,
  SessionCwd,
  SftpRename,
  SftpUploadMany,
  SyncHistory,
} from '../../wailsjs/go/main/App'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import { errorText } from '../lib/api'
import { emitCanvasRipple, useDropletIndicator } from '../lib/motion'
import { setRemotePathDrag } from '../lib/remotePathDrag'
import {
  archiveStem,
  archiveType,
  entrySize,
  entryType,
  fileVisual,
  formatBytes,
  imageMimeType,
  joinPath,
  normalize,
  ownerMode,
  parentOf,
  splitPath,
  type ArchiveType,
} from '../lib/sftpFiles'
import { filterAndSortSftpRows, nextSftpSort, type SftpSortDir, type SftpSortKey } from '../lib/sftpRows'

const SftpLogTailDialog = defineAsyncComponent(() => import('./sftp/SftpLogTailDialog.vue'))
const SftpImagePreviewDialog = defineAsyncComponent(() => import('./sftp/SftpImagePreviewDialog.vue'))
const SftpTextEditorDialog = defineAsyncComponent(() => import('./sftp/SftpTextEditorDialog.vue'))
const SftpPermissionDialog = defineAsyncComponent(() => import('./sftp/SftpPermissionDialog.vue'))
const SftpRemoteCopyDialog = defineAsyncComponent(() => import('./sftp/SftpRemoteCopyDialog.vue'))
const SftpTransferCenterDialog = defineAsyncComponent(() => import('./sftp/SftpTransferCenterDialog.vue'))

/**
 * Event payload of `sftp:progress`. The Go struct is not reachable from a bound
 * method signature, so it is declared here and must keep matching
 * internal/model.TransferProgress.
 */
interface TransferProgressEvent {
  id: string
  sessionID: string
  name: string
  direction: string
  current: number
  total: number
  srcPath: string
  dstPath: string
  done: boolean
  error: string
}

interface CwdEvent {
  sessionID: string
  path: string
}

interface FileOperationProgressEvent {
  sessionID: string
  kind: 'delete' | 'extract'
  rootPath: string
  currentPath: string
  current: number
  total: number
  bytes: number
  done: boolean
  error: string
}

/** One directory row; the key lets the table survive a refresh without reordering DOM. */
interface Row {
  key: string
  entry: model.SFTPEntry
}

/** One live transfer rendered in the progress area. */
interface TransferRow {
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

interface Summary {
  seq: number
  name: string
  direction: string
  ok: boolean
}

interface FileContextMenu {
  row: Row
  x: number
  y: number
}

type InlineKind = 'mkdir' | 'rename' | ''
type UploadConflictChoice = 'overwrite' | 'skip' | 'cancel'
interface UploadConflictDialog {
  names: string[]
  total: number
  target: string
}

interface DeleteProgress {
  current: number
  total: number
  name: string
  rootPath: string
  currentPath: string
  itemCurrent: number
  itemTotal: number
  refreshing: boolean
}

const props = defineProps<{
  sessionId: string
  assetId: string
  cwd?: string
  initPath?: string
  localDir?: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'error', message: string): void
  (e: 'notice', message: string): void
  (e: 'deploy-jar', target: { dir: string; jar: string }): void
  (e: 'transfer-state', state: { running: number; total: number; open: boolean }): void
}>()

const LIST_LIMIT = 200
const SUMMARY_LINGER_MS = 8000

const tab = ref<'files' | 'history'>('files')
const fileView = ref<'list' | 'grid'>('list')
const tabTrackRef = ref<HTMLElement | null>(null)
const viewTrackRef = ref<HTMLElement | null>(null)
const { indicatorStyle: tabDropletStyle, flowing: tabFlowing } = useDropletIndicator(tabTrackRef, () => tab.value)
const { indicatorStyle: viewDropletStyle, flowing: viewFlowing } = useDropletIndicator(viewTrackRef, () => fileView.value)
const pathHistory = ref<string[]>([])
const pathHistoryIndex = ref(-1)

// path bar
const basePath = ref('')
const pathDraft = ref('')
const pathEditing = ref(false)
const pathInputRef = ref<HTMLInputElement | null>(null)
const outerLoading = ref(false)
const pathBusy = ref(false)
const syncWithTerminal = ref(true)
const showTypeColumn = ref(false)

// listing
const rows = ref<Row[]>([])
const showDotfiles = ref(true)
const fileFilter = ref('')
const fileFilterOpen = ref(false)
const fileFilterRef = ref<HTMLInputElement | null>(null)
const sortKey = ref<SftpSortKey>('name')
const sortDir = ref<SftpSortDir>('asc')
const visibleRows = computed(() =>
  filterAndSortSftpRows(rows.value, {
    showDotfiles: showDotfiles.value,
    query: fileFilter.value,
    sortKey: sortKey.value,
    sortDir: sortDir.value,
  }),
)

function toggleSort(key: SftpSortKey) {
  const next = nextSftpSort(sortKey.value, sortDir.value, key)
  sortKey.value = next.key
  sortDir.value = next.dir
}

function toggleFileFilter() {
  if (fileFilterOpen.value && !fileFilter.value) {
    fileFilterOpen.value = false
    return
  }
  fileFilterOpen.value = true
  void nextTick(() => {
    fileFilterRef.value?.focus()
    fileFilterRef.value?.select()
  })
}

function clearFileFilter() {
  fileFilter.value = ''
  fileFilterOpen.value = false
}
const rippleCanvas = ref<HTMLCanvasElement | null>(null)
const checked = ref<string[]>([])
// 行渲染里每行查一次数组是 O(n²)；查 Set 是 O(1)。
const checkedSet = computed(() => new Set(checked.value))
const allChecked = computed(() => visibleRows.value.length > 0 && visibleRows.value.every((row) => checkedSet.value.has(row.entry.path)))
const selectedPath = ref('')
const lastError = ref('')
interface ConfirmBoxState {
  title: string
  subtitle?: string
  target?: string
  text: string
  warning?: string
  confirmLabel?: string
  kind?: 'delete' | 'warn'
  action: () => void
}

const confirmBox = ref<ConfirmBoxState | null>(null)
const contextMenu = ref<FileContextMenu | null>(null)
const contextMenuEl = ref<HTMLDivElement | null>(null)
const pressedPath = ref('')
let refreshSeq = 0

// name dialog (mkdir / rename)
const inlineKind = ref<InlineKind>('')
const inlineValue = ref('')
const inlineInputRef = ref<HTMLInputElement | null>(null)
const inlineTargetPath = ref('')
const inlineOriginalName = ref('')
const inlineParentPath = ref('')
const inlineBusy = ref(false)
const inlineError = ref('')
const inlineTitle = computed(() => {
  switch (inlineKind.value) {
    case 'mkdir':
      return '新建目录'
    case 'rename':
      return '重命名'
    default:
      return ''
  }
})
const inlineDestination = computed(() => joinPath(inlineParentPath.value || basePath.value, inlineValue.value.trim()))
const inlineSubmitDisabled = computed(() => {
  const value = inlineValue.value.trim()
  return inlineBusy.value || !value || (inlineKind.value === 'rename' && value === inlineOriginalName.value)
})

// permission editor
const permissionTarget = ref<Row | null>(null)

// remote archive extraction
const extractOpen = ref(false)
const extractArchivePath = ref('')
const extractArchiveName = ref('')
const extractType = ref<ArchiveType | null>(null)
const extractTarget = ref('')
const extractOverwrite = ref(false)
const extractBusy = ref(false)
const extractError = ref('')
const extractPhase = ref('正在远程解压')
const extractCurrentPath = ref('')
const extractItems = ref(0)
const extractTotal = ref(0)
const extractBytes = ref(0)

// visible feedback for remote mutations that do not expose byte-level progress
const activityElapsed = ref(0)
const deleteProgress = ref<DeleteProgress | null>(null)
let activityStartedAt = 0
let activityTimer: number | null = null

// transfers
const uploadBusy = ref(false)
const uploadConflict = ref<UploadConflictDialog | null>(null)
const transfers = ref<TransferRow[]>([])
const summary = ref<Summary | null>(null)
const transferDetailsOpen = ref(false)
const transferDialogMounted = ref(false)
watch(transferDetailsOpen, (open) => {
  if (open) transferDialogMounted.value = true
})
let resolveUploadConflict: ((choice: UploadConflictChoice) => void) | null = null

// remote-to-remote copy, tail log viewer, image previewer, text editor
const remoteCopyTarget = ref<Row | null>(null)
const tailTarget = ref<Row | null>(null)
const imagePreviewTarget = ref<Row | null>(null)
const editorTargetPath = ref('')
const editorDialogRef = ref<{ openSearch: () => void; requestClose: () => void } | null>(null)

// history
const history = ref<model.SyncRecord[]>([])
const historyLoading = ref(false)

const unsubscribers: Array<() => void> = []
const timers = new Set<number>()
let cwdSyncTimer: number | null = null
let cwdSyncBusy = false

const transferStats = computed(() => {
  let running = 0
  let completed = 0
  let failed = 0
  let current = 0
  let total = 0
  for (const row of transfers.value) {
    if (row.error) failed++
    else if (row.done) completed++
    else running++
    current += Math.max(0, row.current)
    total += Math.max(0, row.total)
  }
  return {
    running,
    completed,
    failed,
    current,
    total,
    percent: total > 0 ? Math.min(100, Math.max(0, (current / total) * 100)) : 0,
  }
})
const selectedRow = computed<Row | null>(() => rows.value.find((r) => r.entry.path === selectedPath.value) ?? null)
const selectedRows = computed<Row[]>(() => {
  const set = checkedSet.value
  return rows.value.filter((r) => set.has(r.entry.path))
})
const actionRows = computed<Row[]>(() => {
  const picked = selectedRows.value
  if (picked.length > 0) return picked
  const one = selectedRow.value
  return one ? [one] : []
})

const canEdit = computed(() => actionRows.value.length === 1)
const canDownload = computed(() => actionRows.value.length > 0)
const selectedArchiveType = computed(() => {
  const row = actionRows.value.length === 1 ? actionRows.value[0] : null
  return row && !row.entry.dir ? archiveType(row.entry.name) : null
})
const canExtract = computed(() => selectedArchiveType.value !== null)
const canDeployJar = computed(() => {
  const row = actionRows.value.length === 1 ? actionRows.value[0] : null
  return !!row && !row.entry.dir && /\.jar$/i.test(row.entry.name)
})
const extractTargetExists = computed(() => {
  const target = normalize(extractTarget.value)
  return !!target && rows.value.some((row) => normalize(row.entry.path) === target)
})
const pathSegments = computed(() => splitPath(basePath.value))

function timer(ms: number, fn: () => void) {
  const id = window.setTimeout(() => {
    timers.delete(id)
    fn()
  }, ms)
  timers.add(id)
}

function startActivityClock() {
  stopActivityClock()
  activityStartedAt = Date.now()
  activityElapsed.value = 0
  activityTimer = window.setInterval(() => {
    activityElapsed.value = Math.max(0, Math.floor((Date.now() - activityStartedAt) / 1000))
  }, 1000)
}

function stopActivityClock() {
  if (activityTimer !== null) window.clearInterval(activityTimer)
  activityTimer = null
  activityStartedAt = 0
}

function elapsedText(seconds: number): string {
  if (seconds < 60) return `${seconds} 秒`
  const minutes = Math.floor(seconds / 60)
  const rest = seconds % 60
  return `${minutes} 分 ${String(rest).padStart(2, '0')} 秒`
}

/** Surface every failure: toast via the parent, plus a local strip that cannot scroll away. */
function fail(err: unknown, context: string) {
  const text = context ? `${context}：${errorText(err)}` : errorText(err)
  lastError.value = text
  emit('error', text)
}

function needSession(): boolean {
  if (props.sessionId) return true
  fail('SSH 会话不可用', 'SFTP')
  return false
}

// ---------- listing ----------

async function refresh() {
  closeContextMenu()
  if (!props.sessionId) {
    rows.value = []
    return
  }
  const seq = ++refreshSeq
  const requestedPath = basePath.value
  pathBusy.value = true
  try {
    const list = await SftpList(props.sessionId, requestedPath)
    // A newer navigation owns the table. Do not let a slower response from an
    // older directory put stale rows back into the panel.
    if (seq !== refreshSeq || requestedPath !== basePath.value) return
    rows.value = (list ?? []).map((entry) => ({ key: entry.path || entry.name, entry }))
    checked.value = checked.value.filter((p) => rows.value.some((r) => r.entry.path === p))
    if (selectedPath.value && !rows.value.some((r) => r.entry.path === selectedPath.value)) {
      selectedPath.value = ''
    }
    lastError.value = ''
  } catch (e) {
    if (seq !== refreshSeq || requestedPath !== basePath.value) return
    rows.value = []
    fail(e, `读取目录 ${requestedPath || '(默认)'}`)
  } finally {
    if (seq === refreshSeq) pathBusy.value = false
  }
}

/** Navigate the panel to a remote directory. The `cwd` watcher dedupes by value. */
async function goTo(dir: string, remember = true) {
  const target = normalize(dir)
  if (!props.sessionId) return
  if (target !== basePath.value) {
    if (inlineKind.value && !inlineBusy.value) closeInline()
    fileFilter.value = ''
  }
  basePath.value = target
  pathDraft.value = target
  if (remember && pathHistory.value[pathHistoryIndex.value] !== target) {
    pathHistory.value = [...pathHistory.value.slice(0, pathHistoryIndex.value + 1), target].slice(-100)
    pathHistoryIndex.value = pathHistory.value.length - 1
  }
  await refresh()
}

async function navigateHistory(offset: number) {
  const index = pathHistoryIndex.value + offset
  if (pathBusy.value || index < 0 || index >= pathHistory.value.length) return
  disableSyncForManualNavigation()
  pathHistoryIndex.value = index
  await goTo(pathHistory.value[index], false)
}

function disableSyncForManualNavigation() {
  if (!syncWithTerminal.value) return
  syncWithTerminal.value = false
  emit('notice', '已关闭路径联动，可自由浏览远端目录')
}

async function manualGoTo(dir: string) {
  disableSyncForManualNavigation()
  await goTo(dir)
}

function startPathEdit() {
  pathDraft.value = basePath.value || pathDraft.value
  pathEditing.value = true
  void nextTick(() => {
    pathInputRef.value?.focus()
    pathInputRef.value?.select()
  })
}

function cancelPathEdit() {
  pathDraft.value = basePath.value
  pathEditing.value = false
}

function submitPath() {
  const next = pathDraft.value
  pathEditing.value = false
  void manualGoTo(next)
}

function goUp() {
  void manualGoTo(parentOf(basePath.value))
}

async function goHome(manual = false) {
  if (!needSession()) return
  if (manual) disableSyncForManualNavigation()
  pathBusy.value = true
  let home = ''
  try {
    home = await SftpHome(props.sessionId)
  } catch (e) {
    fail(e, '获取远端主目录')
    return
  } finally {
    pathBusy.value = false
  }
  await goTo(home || '/')
}

// ---------- selection ----------

function toggleCheck(path: string) {
  const i = checked.value.indexOf(path)
  if (i >= 0) checked.value.splice(i, 1)
  else checked.value.push(path)
}

function toggleSyncWithTerminal(event: MouseEvent) {
  syncWithTerminal.value = !syncWithTerminal.value
  emitCanvasRipple(rippleCanvas.value, event.clientX, event.clientY)
}

function triggerRefreshWithRipple(event: MouseEvent) {
  emitCanvasRipple(rippleCanvas.value, event.clientX, event.clientY)
  void refresh()
}

function toggleAllChecks() {
  checked.value = allChecked.value ? [] : visibleRows.value.map((row) => row.entry.path)
}

function selectRow(row: Row) {
  selectedPath.value = row.entry.path
}

function dragRemotePath(row: Row, event: DragEvent) {
  closeContextMenu()
  if (!event.dataTransfer) return
  const targets = checkedSet.value.has(row.entry.path) ? selectedRows.value : [row]
  try {
    setRemotePathDrag(event.dataTransfer, targets.map((item) => item.entry.path))
  } catch (e) {
    event.preventDefault()
    fail(e, '拖入文件路径')
  }
}

function onRowPointerDown(row: Row, event: PointerEvent) {
  if (event.button !== 0) return
  selectRow(row)
  pressedPath.value = row.entry.path
  timer(140, () => {
    if (pressedPath.value === row.entry.path) pressedPath.value = ''
  })
}

function openRow(row: Row) {
  if (row.entry.dir) void manualGoTo(row.entry.path)
  else void downloadRows([row])
}

function onRowClick(row: Row, event: MouseEvent) {
  closeContextMenu()
  if (event.metaKey || event.ctrlKey || event.shiftKey) {
    toggleCheck(row.entry.path)
    selectRow(row)
    return
  }
  selectRow(row)
}

async function openContextMenu(row: Row, event: MouseEvent) {
  event.preventDefault()
  event.stopPropagation()
  if (!checked.value.includes(row.entry.path)) checked.value = []
  selectRow(row)
  await showContextMenu(row, event.clientX, event.clientY)
}

async function showContextMenu(row: Row, x: number, y: number) {
  const menuWidth = 196
  const menuHeight = canDeployJar.value ? 318 : 280
  contextMenu.value = {
    row,
    x: Math.max(8, Math.min(x, window.innerWidth - menuWidth - 8)),
    y: Math.max(8, Math.min(y, window.innerHeight - menuHeight - 8)),
  }
  await nextTick()
  contextMenuEl.value?.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus()
}

async function openActionMenu(event: MouseEvent) {
  const row = actionRows.value[0]
  if (!row) return
  const button = event.currentTarget as HTMLElement
  const rect = button.getBoundingClientRect()
  await showContextMenu(row, rect.right - 196, rect.bottom + 5)
}

function closeContextMenu() {
  contextMenu.value = null
}

function contextOpen() {
  const row = contextMenu.value?.row
  closeContextMenu()
  if (!row) return
  if (row.entry.dir) void manualGoTo(row.entry.path)
  else if (imageMimeType(row.entry.name)) openImagePreview(row)
  else void openEditor(row)
}

function contextTail() {
  const row = contextMenu.value?.row
  closeContextMenu()
  if (!row || row.entry.dir) return
  openTailViewer(row)
}

function contextDownload() {
  closeContextMenu()
  askDownload()
}

function openRemoteCopyDialog() {
  closeContextMenu()
  const source = actionRows.value.length === 1 ? actionRows.value[0] : null
  if (!source || !needSession()) return
  remoteCopyTarget.value = source
}

function contextExtract() {
  const row = contextMenu.value?.row
  closeContextMenu()
  if (!row) return
  openExtractDialog(row)
}

function contextDeployJar() {
  const row = contextMenu.value?.row
  closeContextMenu()
  if (!row || row.entry.dir || !/\.jar$/i.test(row.entry.name)) return
  emit('deploy-jar', { dir: basePath.value, jar: row.entry.name })
}

function contextInline(kind: 'rename' | 'chmod') {
  closeContextMenu()
  openInline(kind)
}

function contextDelete() {
  closeContextMenu()
  askDelete()
}

// ---------- create / rename dialog ----------

async function openInline(kind: InlineKind | 'chmod') {
  if (kind === 'chmod') {
    openPermissionDialog()
    return
  }
  const row = kind === 'rename' ? actionRows.value[0] : null
  if (kind === 'rename' && !row) return
  inlineKind.value = kind
  inlineTargetPath.value = row?.entry.path ?? ''
  inlineOriginalName.value = row?.entry.name ?? ''
  inlineParentPath.value = basePath.value
  inlineValue.value = row?.entry.name ?? ''
  inlineError.value = ''
  await nextTick()
  const input = inlineInputRef.value
  if (!input) return
  input.focus()
  if (!row) return
  let selectionEnd = row.entry.name.length
  if (!row.entry.dir) {
    const extensionIndex = row.entry.name.lastIndexOf('.')
    if (extensionIndex > 0) selectionEnd = extensionIndex
  }
  input.setSelectionRange(0, selectionEnd)
}

function closeInline() {
  if (inlineBusy.value) return
  inlineKind.value = ''
  inlineValue.value = ''
  inlineTargetPath.value = ''
  inlineOriginalName.value = ''
  inlineParentPath.value = ''
  inlineError.value = ''
}

async function submitInline() {
  const kind = inlineKind.value
  const value = inlineValue.value.trim()
  if (!kind || inlineBusy.value || !needSession()) return
  if (!value) {
    inlineError.value = '请输入名称'
    inlineInputRef.value?.focus()
    return
  }
  if (value === '.' || value === '..' || value.includes('/')) {
    inlineError.value = '名称不能是“.”、“..”或包含“/”'
    inlineInputRef.value?.focus()
    return
  }
  if (kind === 'rename' && value === inlineOriginalName.value) {
    inlineError.value = '名称未发生变化'
    inlineInputRef.value?.focus()
    return
  }
  const target = inlineTargetPath.value
  const destination = joinPath(inlineParentPath.value || basePath.value, value)
  inlineBusy.value = true
  inlineError.value = ''
  try {
    if (kind === 'mkdir') {
      await SftpMkdir(props.sessionId, destination)
    } else {
      await SftpRename(props.sessionId, target, destination)
    }
  } catch (e) {
    inlineError.value = errorText(e)
    fail(e, kind === 'mkdir' ? '新建目录' : '重命名')
    return
  } finally {
    inlineBusy.value = false
  }
  closeInline()
  selectedPath.value = destination
  checked.value = []
  await refresh()
  emit('notice', kind === 'mkdir' ? `目录“${value}”已创建` : `已重命名为“${value}”`)
}

// ---------- archive extraction ----------

function openExtractDialog(row: Row) {
  const type = archiveType(row.entry.name)
  if (row.entry.dir || !type || !needSession()) return
  extractArchivePath.value = row.entry.path
  extractArchiveName.value = row.entry.name
  extractType.value = type
  extractTarget.value = joinPath(parentOf(row.entry.path), archiveStem(row.entry.name, type))
  extractOverwrite.value = false
  extractError.value = ''
  extractPhase.value = '正在远程解压'
  extractCurrentPath.value = row.entry.path
  extractItems.value = 0
  extractTotal.value = type.single ? 1 : 0
  extractBytes.value = 0
  extractOpen.value = true
}

function closeExtractDialog() {
  if (extractBusy.value) return
  extractOpen.value = false
  extractArchivePath.value = ''
  extractArchiveName.value = ''
  extractType.value = null
  extractTarget.value = ''
  extractOverwrite.value = false
  extractError.value = ''
  extractPhase.value = '正在远程解压'
  extractCurrentPath.value = ''
  extractItems.value = 0
  extractTotal.value = 0
  extractBytes.value = 0
  stopActivityClock()
}

async function submitExtract() {
  const target = extractTarget.value.trim()
  if (!extractArchivePath.value || !extractType.value || extractBusy.value || !needSession()) return
  if (!target) {
    extractError.value = extractType.value.single ? '请输入输出文件路径' : '请输入解压目录'
    return
  }
  if (normalize(target) === normalize(extractArchivePath.value)) {
    extractError.value = '解压目标不能与压缩包路径相同'
    return
  }
  extractBusy.value = true
  extractError.value = ''
  extractPhase.value = '正在远程解压'
  startActivityClock()
  try {
    await SftpExtract(props.sessionId, extractArchivePath.value, target, extractOverwrite.value)
    extractPhase.value = '正在刷新文件列表'
    selectedPath.value = target
    checked.value = []
    await refresh()
  } catch (e) {
    extractError.value = errorText(e)
  } finally {
    extractBusy.value = false
    stopActivityClock()
  }
  if (extractError.value) return
  const name = extractArchiveName.value
  closeExtractDialog()
  emit('notice', `“${name}”解压完成`)
}

// ---------- permission editor ----------

function openPermissionDialog() {
  const row = actionRows.value[0]
  if (!row || actionRows.value.length !== 1) return
  closeInline()
  permissionTarget.value = row
}

async function onPermissionApplied(value: string) {
  const name = permissionTarget.value?.entry.name ?? ''
  permissionTarget.value = null
  emit('notice', `“${name}”权限已修改为 ${value}`)
  await refresh()
}

// ---------- transfers ----------

function progressKey(e: TransferProgressEvent): string {
  const id = e.id || `${e.name}|${e.direction}|${e.srcPath}`
  return `${props.sessionId}|${id}`
}

function onProgress(raw: unknown) {
  const e = raw as TransferProgressEvent | null | undefined
  if (!e || e.sessionID !== props.sessionId) return
  const key = progressKey(e)
  let row = transfers.value.find((t) => t.key === key)
  if (!row) {
    row = {
      key,
      id: e.id,
      name: e.name,
      direction: e.direction,
      current: 0,
      total: e.total,
      done: false,
      error: '',
      srcPath: e.srcPath,
      dstPath: e.dstPath,
      cancelling: false,
    }
    transfers.value.push(row)
    // Pop open the transfer modal automatically when a new transfer starts.
    if (!e.done) {
      transferDetailsOpen.value = true
    }
  }
  row.current = e.current
  if (e.total > 0) row.total = e.total
  row.srcPath = e.srcPath || row.srcPath
  row.dstPath = e.dstPath || row.dstPath
  if (e.error) {
    row.cancelling = false
    row.error = e.error
    row.done = true
  } else {
    row.error = ''
    row.done = e.done
    if (e.done) {
      if (row.total === 0) {
        row.total = e.current
        row.current = e.current
      }
    }
  }
  if (e.error && !e.error.includes('传输已取消') && !isUploadConflictError(e.error)) {
    fail(e.error, `传输 ${e.name}`)
  }
  if (e.done) {
    summary.value = {
      seq: summary.value ? summary.value.seq + 1 : 1,
      name: e.name,
      direction: e.direction,
      ok: !e.error,
    }
    timer(SUMMARY_LINGER_MS, () => {
      summary.value = null
    })
    if (tab.value === 'history') void loadHistory()
  }
}

function onFileOperationProgress(raw: unknown) {
  const event = raw as FileOperationProgressEvent | null | undefined
  if (!event || event.sessionID !== props.sessionId) return
  if (event.kind === 'extract' && extractOpen.value && event.rootPath === extractArchivePath.value) {
    extractCurrentPath.value = event.currentPath || extractCurrentPath.value
    extractItems.value = Math.max(0, event.current || 0)
    extractTotal.value = Math.max(0, event.total || 0)
    extractBytes.value = Math.max(0, event.bytes || 0)
    return
  }
  const progress = deleteProgress.value
  if (event.kind !== 'delete' || !progress || event.rootPath !== progress.rootPath) return
  progress.currentPath = event.currentPath || progress.currentPath
  progress.itemCurrent = Math.max(0, event.current || 0)
  progress.itemTotal = Math.max(0, event.total || 0)
}

function operationPercent(current: number, total: number): number {
  if (total <= 0) return 0
  return Math.min(100, Math.max(0, (current / total) * 100))
}

function dropTransfer(key: string) {
  transfers.value = transfers.value.filter((t) => t.key !== key)
}

async function cancelTransfer(row: TransferRow) {
  if (row.done || row.error || row.cancelling || !row.id) return
  row.cancelling = true
  try {
    await CancelTransfer(props.sessionId, row.id)
  } catch (e) {
    row.cancelling = false
    fail(e, '取消传输')
  }
}

function clearTransfers() {
  transfers.value = transfers.value.filter((row) => !row.done && !row.error)
  if (transfers.value.length === 0) summary.value = null
}

function openTransferDetails() {
  transferDetailsOpen.value = true
}

function closeTransferDetails() {
  transferDetailsOpen.value = false
}

async function openDownloadedTransfer(row: TransferRow) {
  if (row.direction !== 'download' || !row.done || row.error || !row.dstPath) return
  try {
    await OpenPath(row.dstPath)
  } catch (e) {
    fail(e, '打开下载文件')
  }
}

function localBaseName(localPath: string): string {
  const normalized = localPath.replace(/[\\/]+$/, '')
  return normalized.split(/[\\/]/).pop() ?? normalized
}

function isUploadConflictError(message: string): boolean {
  return message.includes('远端已存在')
}

function requestUploadConflict(names: string[], total: number): Promise<UploadConflictChoice> {
  const uniqueNames = [...new Set(names)]
  uploadConflict.value = {
    names: uniqueNames,
    total,
    target: basePath.value || '当前远程目录',
  }
  return new Promise((resolve) => {
    resolveUploadConflict = resolve
  })
}

function chooseUploadConflict(choice: UploadConflictChoice) {
  const resolve = resolveUploadConflict
  resolveUploadConflict = null
  uploadConflict.value = null
  resolve?.(choice)
}

function uploadSummary(uploaded: number) {
  if (uploaded <= 0) return
  summary.value = {
    seq: summary.value ? summary.value.seq + 1 : 1,
    name: `${uploaded} 项`,
    direction: 'upload',
    ok: true,
  }
  timer(SUMMARY_LINGER_MS, () => {
    summary.value = null
  })
}

async function uploadSelectedPaths(paths: string[]): Promise<number> {
  if (!needSession() || uploadBusy.value) return 0
  let picked = [...new Set((paths ?? []).filter(Boolean))]
  if (picked.length === 0) return 0

  uploadBusy.value = true
  let allowOverwrite = false
  let uploaded = 0
  try {
    const entries = await SftpList(props.sessionId, basePath.value)
    const existingNames = new Set((entries ?? []).map((entry) => entry.name))
    const conflicts = picked.filter((localPath) => existingNames.has(localBaseName(localPath)))
    if (conflicts.length > 0) {
      const choice = await requestUploadConflict(conflicts.map(localBaseName), picked.length)
      if (choice === 'cancel') return 0
      if (choice === 'skip') {
        const conflictNames = new Set(conflicts.map(localBaseName))
        picked = picked.filter((localPath) => !conflictNames.has(localBaseName(localPath)))
        if (picked.length === 0) return 0
      } else {
        allowOverwrite = true
      }
    }

    try {
      const records = await SftpUploadMany(props.sessionId, picked, basePath.value, allowOverwrite)
      uploaded = (records ?? []).filter((record) => !record.error).length
    } catch (e) {
      const message = errorText(e)
      // A file can appear after the preflight listing. Ask instead of falling
      // back to the generic duplicate error in that race.
      if (!allowOverwrite && isUploadConflictError(message)) {
        const choice = await requestUploadConflict(picked.map(localBaseName), picked.length)
        if (choice === 'overwrite') {
          const records = await SftpUploadMany(props.sessionId, picked, basePath.value, true)
          uploaded = (records ?? []).filter((record) => !record.error).length
        }
      } else {
        throw e
      }
    }
    uploadSummary(uploaded)
  } catch (e) {
    fail(e, '上传')
  } finally {
    uploadBusy.value = false
    await refresh()
    if (tab.value === 'history') void loadHistory()
  }
  return uploaded
}

async function uploadPicked(isDir: boolean) {
  if (!needSession() || uploadBusy.value) return
  let picked: string[] = []
  try {
    if (isDir) {
      const dir = await PickLocalDir('选择要上传的文件夹')
      picked = dir ? [dir] : []
    } else {
      picked = (await PickLocalFiles()) ?? []
    }
  } catch (e) {
    fail(e, '选择本地文件')
    return
  }
  if (picked.length === 0) return
  await uploadSelectedPaths(picked)
}

/**
 * Upload explicit absolute paths into the directory this panel is showing.
 *
 * The window-level file drop is handled natively by Wails (WKWebView never
 * exposes local paths to JavaScript), so it cannot arrive here as a DOM event;
 * the host component routes the dropped paths to this method instead.
 */
async function uploadPaths(paths: string[]): Promise<number> {
  if (!needSession() || uploadBusy.value) return 0
  const picked = (paths ?? []).filter((p) => !!p)
  if (picked.length === 0) return 0
  return uploadSelectedPaths(picked)
}

watch(
  [() => transferStats.value.running, () => transfers.value.length, transferDetailsOpen],
  ([running, total, open]) => {
    emit('transfer-state', { running, total, open })
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  emit('transfer-state', { running: 0, total: 0, open: false })
})

defineExpose({
  currentPath: () => basePath.value,
  uploadPaths,
  openTransferDetails,
  toggleTransferDetails: () => {
    transferDetailsOpen.value = !transferDetailsOpen.value
  },
  openEditorSearch: () => {
    if (!editorTargetPath.value) return false
    editorDialogRef.value?.openSearch?.()
    return true
  },
})

async function downloadRows(list: Row[]) {
  if (!needSession()) return
  if (list.length === 0) {
    fail('请先选择要下载的文件', '下载')
    return
  }
  let localDir = (props.localDir ?? '').trim()
  try {
    if (!localDir) {
      localDir = await PickLocalDir(list.length === 1 ? `下载 ${list[0]?.entry.name ?? ''} 到` : '选择下载目录')
    }
  } catch (e) {
    fail(e, '选择本地目录')
    return
  }
  if (!localDir) return
  const errors: string[] = []
  let ok = 0
  for (const row of list) {
    try {
      await SftpDownload(props.sessionId, row.entry.path, localDir)
      ok++
    } catch (e) {
      errors.push(`${row.entry.name}：${errorText(e)}`)
    }
  }
  if (errors.length > 0) fail(errors.join('；'), '下载')
  if (ok > 0) {
    summary.value = {
      seq: summary.value ? summary.value.seq + 1 : 1,
      name: `${ok} 项`,
      direction: 'download',
      ok: errors.length === 0,
    }
    timer(SUMMARY_LINGER_MS, () => {
      summary.value = null
    })
  }
  if (tab.value === 'history') void loadHistory()
}

function askDownload() {
  void downloadRows(actionRows.value)
}

/** Guards destructive/high-cost actions against double confirmation. */
let mutating = false

// ---------- delete / confirm ----------

function askDelete() {
  const targets = actionRows.value
  if (targets.length === 0 || !needSession()) return
  const dirs = targets.filter((r) => r.entry.dir).length
  const single = targets.length === 1 ? targets[0] : null
  confirmBox.value = {
    title: single
      ? (single.entry.dir ? '删除远端目录' : '删除远端文件')
      : `删除选中的 ${targets.length} 个项目`,
    subtitle: single ? single.entry.path : (dirs > 0 ? `包含 ${dirs} 个目录与 ${targets.length - dirs} 个文件` : basePath.value || '/'),
    target: single
      ? single.entry.name
      : targets.slice(0, 3).map((r) => r.entry.name).join('、') + (targets.length > 3 ? ` 等 ${targets.length} 项` : ''),
    text: single
      ? `确定永久删除远端${single.entry.dir ? '目录' : '文件'}吗？此操作无法撤销。`
      : `确定永久删除这 ${targets.length} 个远端项目吗？此操作无法撤销。`,
    warning: dirs > 0 ? '目录将被递归删除，包含其内部全部子目录与文件。' : undefined,
    confirmLabel: '确认删除',
    kind: 'delete',
    action: () => {
      void doDelete(targets)
    },
  }
}

async function doDelete(targets: Row[]) {
  if (!needSession() || mutating) return
  mutating = true
  const errors: string[] = []
  deleteProgress.value = {
    current: 0,
    total: targets.length,
    name: targets[0]?.entry.name ?? '',
    rootPath: targets[0]?.entry.path ?? '',
    currentPath: targets[0]?.entry.path ?? '',
    itemCurrent: 0,
    itemTotal: 0,
    refreshing: false,
  }
  startActivityClock()
  try {
    for (const [index, row] of targets.entries()) {
      if (deleteProgress.value) {
        deleteProgress.value.name = row.entry.name
        deleteProgress.value.rootPath = row.entry.path
        deleteProgress.value.currentPath = row.entry.path
        deleteProgress.value.itemCurrent = 0
        deleteProgress.value.itemTotal = 0
      }
      try {
        await SftpDelete(props.sessionId, row.entry.path, row.entry.dir)
      } catch (e) {
        errors.push(`${row.entry.name}：${errorText(e)}`)
      } finally {
        if (deleteProgress.value) deleteProgress.value.current = index + 1
      }
    }
    if (deleteProgress.value) {
      deleteProgress.value.refreshing = true
      deleteProgress.value.name = '正在刷新文件列表'
    }
    await refresh()
  } finally {
    mutating = false
    stopActivityClock()
    deleteProgress.value = null
  }
  if (errors.length > 0) fail(errors.join('；'), '删除')
  else emit('notice', targets.length === 1 ? `“${targets[0]?.entry.name ?? ''}”已删除` : `已删除 ${targets.length} 项`)
}

function closeConfirm() {
  confirmBox.value = null
}

function runConfirm() {
  const box = confirmBox.value
  confirmBox.value = null
  box?.action()
}

// ---------- tail / image preview / text editor triggers ----------

function openTailViewer(row: Row) {
  if (!needSession() || row.entry.dir) return
  tailTarget.value = row
}

function openTailInEditor() {
  const row = tailTarget.value
  if (!row) return
  tailTarget.value = null
  openEditor(row)
}

function openImagePreview(row: Row) {
  if (!needSession() || !imageMimeType(row.entry.name)) return
  imagePreviewTarget.value = row
}

function downloadPreviewImage() {
  const row = imagePreviewTarget.value
  if (!row) return
  imagePreviewTarget.value = null
  void downloadRows([row])
}

function openEditor(row: Row) {
  if (!needSession()) return
  if (row.entry.dir) {
    fail('目录无法用文本编辑器打开', '编辑')
    return
  }
  if (imageMimeType(row.entry.name)) {
    openImagePreview(row)
    return
  }
  editorTargetPath.value = row.entry.path
}

function confirmDiscardEditor(payload: { path: string; name: string }) {
  confirmBox.value = {
    title: '放弃未保存的修改',
    subtitle: payload.path || undefined,
    target: payload.name || undefined,
    text: '当前文件存在尚未保存的更改，关闭后这些修改将丢失。',
    confirmLabel: '放弃并关闭',
    kind: 'warn',
    action: () => {
      editorTargetPath.value = ''
    },
  }
}

// ---------- history ----------

async function loadHistory() {
  if (historyLoading.value) return
  if (!props.assetId) {
    history.value = []
    return
  }
  historyLoading.value = true
  try {
    history.value = await SyncHistory(props.assetId, LIST_LIMIT)
  } catch (e) {
    fail(e, '读取传输历史')
  } finally {
    historyLoading.value = false
  }
}

async function clearHistory() {
  confirmBox.value = {
    title: '清空传输历史',
    text: '确认清空全部传输历史记录？此操作不可恢复。',
    confirmLabel: '清空历史',
    kind: 'delete',
    action: () => {
      void (async () => {
        try {
          await ClearSyncHistory()
          history.value = []
        } catch (e) {
          fail(e, '清空历史')
        }
      })()
    },
  }
}

function historyDirection(rec: model.SyncRecord): string {
  if (rec.direction === 'download') return '↓ 下载'
  if (rec.direction === 'copy') return '⇄ 复制'
  return '↑ 上传'
}

function historyLocalPath(rec: model.SyncRecord): string {
  return rec.direction === 'download' ? rec.dstPath : rec.srcPath
}

function canOpenRecord(rec: model.SyncRecord): boolean {
  return rec.direction === 'download' && !rec.error && !!rec.dstPath
}

function openRecord(rec: model.SyncRecord) {
  if (!canOpenRecord(rec)) return
  void OpenPath(rec.dstPath).catch((e: unknown) => {
    fail(e, '打开本地文件')
  })
}

function switchTab(next: 'files' | 'history') {
  tab.value = next
  if (next === 'history') void loadHistory()
}

// ---------- sync with terminal ----------

let cwdReady = false

watch(
  () => props.cwd,
  (cwd) => {
    if (!syncWithTerminal.value || !cwdReady) return
    const next = normalize(cwd ?? '')
    if (!next || next === basePath.value) return
    void goTo(next)
  },
)

watch(syncWithTerminal, (enabled) => {
  if (!enabled || !cwdReady) return
  const next = normalize(props.cwd ?? '')
  if (next && next !== basePath.value) void goTo(next)
})

async function syncTerminalPath() {
  if (cwdSyncBusy || !syncWithTerminal.value || !cwdReady || !props.sessionId) return
  cwdSyncBusy = true
  try {
    const next = normalize(await SessionCwd(props.sessionId))
    if (!syncWithTerminal.value) return
    if (next && next !== basePath.value) await goTo(next)
  } catch {
    // The event listener remains the primary path; polling is only a fallback.
  } finally {
    cwdSyncBusy = false
  }
}

/** Consume cwd updates directly so a fast `cd` is not delayed by parent rerendering. */
function onSessionCwd(event: CwdEvent) {
  if (event?.sessionID !== props.sessionId || !syncWithTerminal.value || !cwdReady) return
  const next = normalize(event.path ?? '')
  if (!next || next === basePath.value) return
  void goTo(next)
}

// ---------- paste upload ----------

function isEditableTarget(target: EventTarget | null): boolean {
  const el = target as HTMLElement | null
  if (!el || !el.tagName) return false
  return el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT' || el.isContentEditable === true
}

/** file:// URL → 本地路径；不是文件 URL 就返回空。 */
function fileURLToPath(raw: string): string {
  try {
    const url = new URL(raw.trim())
    if (url.protocol !== 'file:') return ''
    return decodeURIComponent(url.pathname)
  } catch {
    return ''
  }
}

/** 浏览器把 file URL 放进 text/uri-list 时，从粘贴事件里直接取本地路径。 */
function pathsFromPasteEvent(event: ClipboardEvent): string[] {
  const data = event.clipboardData
  if (!data) return []
  return (data.getData('text/uri-list') || '')
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter((line) => line && !line.startsWith('#'))
    .map(fileURLToPath)
    .filter((p) => !!p)
}

/**
 * 粘贴上传：把剪贴板里的本地文件传到面板当前目录。
 *
 * Finder 复制的文件在 DOM 粘贴事件里通常只剩文件名文本，真实清单由 Go 侧读
 * NSPasteboard（ClipboardFiles）得到；事件里能直接看到 file URL 时优先用它。
 * 合成事件（自检）不读系统剪贴板，否则会随机上传用户剪贴板里的东西。
 */
async function pasteUpload(event?: ClipboardEvent): Promise<void> {
  if (!props.sessionId || uploadBusy.value || pathBusy.value) return
  if (tab.value !== 'files') return
  let paths = event ? pathsFromPasteEvent(event) : []
  if (paths.length === 0) {
    if (event && !event.isTrusted) return
    try {
      paths = (await ClipboardFiles()) ?? []
    } catch (e) {
      fail(e, '读取剪贴板')
      return
    }
  }
  if (paths.length === 0) {
    if (!event) fail('剪贴板里没有可上传的文件', '粘贴上传')
    return
  }
  await uploadSelectedPaths(paths)
}

function onPaste(event: ClipboardEvent) {
  if (isEditableTarget(event.target) || tab.value !== 'files') return
  const paths = pathsFromPasteEvent(event)
  if (paths.length > 0) {
    event.preventDefault()
    void uploadSelectedPaths(paths)
    return
  }
  // 菜单栏「粘贴」只给事件不给快捷键；文件可能只在系统剪贴板里，交给兜底路径。
  if (event.isTrusted) void pasteUpload(event)
}

// ---------- keyboard ----------

function onKeydown(event: KeyboardEvent) {
  if ((event.metaKey || event.ctrlKey) && !event.altKey && event.key.toLowerCase() === 'f' && editorTargetPath.value) {
    event.preventDefault()
    event.stopPropagation()
    editorDialogRef.value?.openSearch?.()
    return
  }
  if ((event.metaKey || event.ctrlKey) && !event.altKey && event.key.toLowerCase() === 'v') {
    // 输入框里粘贴的是文本；别处粘贴文件。
    if (!isEditableTarget(event.target)) {
      event.preventDefault()
      void pasteUpload()
    }
    return
  }
  if (event.key === 'Escape') {
    event.preventDefault()
    // Innermost surface first: dialogs, then the panel itself.
    if (uploadConflict.value) {
      chooseUploadConflict('cancel')
      return
    }
    if (transferDetailsOpen.value) {
      closeTransferDetails()
      return
    }
    if (contextMenu.value) {
      closeContextMenu()
      return
    }
    if (deleteProgress.value) return
    if (extractOpen.value) {
      closeExtractDialog()
      return
    }
    if (remoteCopyTarget.value) {
      remoteCopyTarget.value = null
      return
    }
    if (confirmBox.value) {
      closeConfirm()
      return
    }
    if (permissionTarget.value) {
      permissionTarget.value = null
      return
    }
    if (tailTarget.value) {
      tailTarget.value = null
      return
    }
    if (imagePreviewTarget.value) {
      imagePreviewTarget.value = null
      return
    }
    if (editorTargetPath.value) {
      editorDialogRef.value?.requestClose?.()
      return
    }
    if (inlineKind.value) {
      closeInline()
      return
    }
    emit('close')
    return
  }
  if (event.key === 'F5') {
    event.preventDefault()
    void refresh()
  }
}

// ---------- lifecycle ----------

onMounted(async () => {
  window.addEventListener('keydown', onKeydown)
  window.addEventListener('paste', onPaste)
  unsubscribers.push(EventsOn('sftp:progress', (event: TransferProgressEvent) => onProgress(event)))
  unsubscribers.push(EventsOn('sftp:operation-progress', (event: FileOperationProgressEvent) => onFileOperationProgress(event)))
  unsubscribers.push(EventsOn('session:cwd', (event: CwdEvent) => onSessionCwd(event)))

  const configured = normalize(props.initPath ?? '')
  const initial = normalize(props.cwd ?? '')
  if (configured) {
    cwdReady = true
    await goTo(configured)
  } else if (initial) {
    cwdReady = true
    await goTo(initial)
  } else {
    await goHome()
    cwdReady = true
  }
  void syncTerminalPath()
  cwdSyncTimer = window.setInterval(() => void syncTerminalPath(), 5000)
})

onBeforeUnmount(() => {
  if (uploadConflict.value) chooseUploadConflict('cancel')
  window.removeEventListener('keydown', onKeydown)
  window.removeEventListener('paste', onPaste)
  stopActivityClock()
  if (cwdSyncTimer !== null) window.clearInterval(cwdSyncTimer)
  cwdSyncTimer = null
  for (const off of unsubscribers) off()
  unsubscribers.length = 0
  for (const id of timers) window.clearTimeout(id)
  timers.clear()
})
</script>

<template>
  <section class="sftp glass-specular">
    <canvas ref="rippleCanvas" class="sftp-ripple-canvas" aria-hidden="true"></canvas>
    <!-- view tabs -->
    <div class="tabs" role="tablist" aria-label="文件面板">
      <div ref="tabTrackRef" class="droplet-track tabs-droplet-track" :class="{ 'is-flowing': tabFlowing }">
        <span class="droplet-indicator" :style="tabDropletStyle" aria-hidden="true">
          <span class="droplet-lens"></span>
        </span>
        <button class="tab" role="tab" :aria-selected="tab === 'files'" :class="{ active: tab === 'files' }" @click="switchTab('files')">文件列表</button>
        <button class="tab" role="tab" :aria-selected="tab === 'history'" :class="{ active: tab === 'history' }" @click="switchTab('history')">传输历史</button>
      </div>
      <span class="tabs-spacer"></span>
      <button
        v-if="tab === 'files'"
        class="sync-toggle"
        :class="{ active: syncWithTerminal }"
        :aria-pressed="syncWithTerminal"
        title="路径联动：终端 cd 时同步切换文件目录"
        @click="toggleSyncWithTerminal"
      >
        <Link :size="12" /><span>联动</span>
      </button>
      <button class="mini icon-only" title="关闭文件面板" aria-label="关闭文件面板" @click="emit('close')"><X :size="14" /></button>
    </div>

    <!-- hybrid path & breadcrumb bar -->
    <div class="bar">
      <button class="nav-button" title="后退" aria-label="后退" :disabled="pathBusy || pathHistoryIndex <= 0" @click="navigateHistory(-1)"><ArrowLeft :size="14" /></button>
      <button class="nav-button" title="前进" aria-label="前进" :disabled="pathBusy || pathHistoryIndex >= pathHistory.length - 1" @click="navigateHistory(1)"><ArrowRight :size="14" /></button>
      <button class="nav-button" title="上级目录" aria-label="上级目录" @click="goUp"><ArrowUp :size="14" /></button>
      <button class="nav-button" title="远端主目录" aria-label="远端主目录" @click="goHome(true)"><House :size="14" /></button>
      <div class="path-hybrid" :class="{ editing: pathEditing }" @click.self="startPathEdit">
        <input
          v-if="pathEditing"
          ref="pathInputRef"
          v-model="pathDraft"
          class="path-input"
          spellcheck="false"
          aria-label="远端路径"
          placeholder="输入远端路径，回车跳转"
          @keydown.enter.prevent="submitPath"
          @keydown.esc.prevent="cancelPathEdit"
          @blur="cancelPathEdit"
        />
        <template v-else>
          <div class="crumbs" aria-label="目录层级" @click.self="startPathEdit" @dblclick="startPathEdit">
            <button class="crumb" title="根目录" @click="manualGoTo('/')">/</button>
            <template v-for="seg in pathSegments" :key="seg.path">
              <span class="crumb-sep">›</span>
              <button class="crumb" :title="seg.path" @click="manualGoTo(seg.path)">{{ seg.label }}</button>
            </template>
          </div>
          <button
            type="button"
            class="path-edit-btn"
            title="输入或编辑路径"
            aria-label="编辑远端路径"
            @click.stop="startPathEdit"
          >
            <Pencil :size="11" />
          </button>
        </template>
      </div>
      <button class="nav-button" title="刷新 (F5)" aria-label="刷新目录" :disabled="pathBusy" @click="triggerRefreshWithRipple"><RefreshCw :size="14" :class="{ spin: pathBusy }" /></button>
    </div>

    <p v-if="lastError" class="error-strip">
      <span class="error-text">{{ lastError }}</span>
      <button class="mini" @click="lastError = ''">忽略</button>
    </p>

    <!-- ================= file list ================= -->
    <template v-if="tab === 'files'">
      <div class="toolbar file-toolbar">
        <button class="btn sm" title="上传文件" aria-label="上传文件" :disabled="pathBusy || uploadBusy" @click="uploadPicked(false)">
          <Upload :size="13" /><span class="responsive-label">上传文件</span>
        </button>
        <button class="btn sm" title="上传文件夹" aria-label="上传文件夹" :disabled="pathBusy || uploadBusy" @click="uploadPicked(true)">
          <FolderUp :size="13" /><span class="responsive-label">上传文件夹</span>
        </button>
        <button class="btn sm" title="粘贴上传 (⌘V)" aria-label="粘贴上传" :disabled="pathBusy || uploadBusy" @click="pasteUpload()">
          <ClipboardPaste :size="13" /><span class="responsive-label">粘贴上传</span>
        </button>
        <button class="btn sm" title="新建目录" aria-label="新建目录" @click="openInline('mkdir')">
          <FolderPlus :size="13" /><span class="responsive-label">新建目录</span>
        </button>
        <button class="btn sm" title="下载选中项目" aria-label="下载选中项目" :disabled="!canDownload" @click="askDownload">
          <ArrowDownToLine :size="13" /><span class="responsive-label">下载</span>
        </button>
        <span class="toolbar-spacer"></span>
        <span
          class="selection-count"
          :class="{ empty: actionRows.length === 0 }"
          :title="actionRows.length === 1 ? actionRows[0]?.entry.path : `当前选择 ${actionRows.length} 项`"
        >
          {{ actionRows.length === 0 ? '未选择' : actionRows.length === 1 ? actionRows[0]?.entry.name : `${actionRows.length} 项` }}
        </span>
        <button
          class="btn sm toolbar-more"
          title="更多文件操作"
          aria-label="更多文件操作"
          :disabled="actionRows.length === 0"
          @click="openActionMenu"
        >
          <MoreHorizontal :size="16" /><span class="responsive-label">更多</span>
        </button>
        <button
          class="btn sm"
          :class="{ on: fileFilterOpen || Boolean(fileFilter) }"
          title="过滤当前目录文件名"
          aria-label="过滤当前目录文件名"
          :aria-pressed="fileFilterOpen || Boolean(fileFilter)"
          @click="toggleFileFilter"
        >
          <Search :size="14" />
        </button>
        <button
          class="btn sm"
          :class="{ on: !showDotfiles }"
          :title="showDotfiles ? '隐藏点文件 (.*)' : '显示隐藏点文件 (.*)'"
          :aria-label="showDotfiles ? '隐藏点文件' : '显示隐藏点文件'"
          :aria-pressed="!showDotfiles"
          @click="showDotfiles = !showDotfiles"
        >
          <EyeOff v-if="!showDotfiles" :size="14" />
          <Eye v-else :size="14" />
        </button>
        <div ref="viewTrackRef" class="file-view-toggle droplet-track" :class="{ 'is-flowing': viewFlowing }" aria-label="文件显示方式">
          <span class="droplet-indicator" :style="viewDropletStyle" aria-hidden="true">
            <span class="droplet-lens"></span>
          </span>
          <button :class="{ active: fileView === 'list' }" :aria-pressed="fileView === 'list'" title="列表视图" aria-label="列表视图" @click="fileView = 'list'"><List :size="16" /></button>
          <button :class="{ active: fileView === 'grid' }" :aria-pressed="fileView === 'grid'" title="网格视图" aria-label="网格视图" @click="fileView = 'grid'"><LayoutGrid :size="16" /></button>
        </div>
      </div>

      <div v-if="fileFilterOpen || fileFilter" class="file-filter-bar">
        <Search :size="13" />
        <input
          ref="fileFilterRef"
          v-model="fileFilter"
          type="text"
          placeholder="过滤当前目录文件或文件夹…"
          aria-label="过滤当前目录文件"
          spellcheck="false"
          @keydown.esc.prevent="clearFileFilter"
        />
        <span class="file-filter-count">{{ visibleRows.length }} / {{ rows.length }}</span>
        <button type="button" class="file-filter-clear" title="关闭过滤（Esc）" aria-label="关闭过滤" @click="clearFileFilter">
          <X :size="12" />
        </button>
      </div>

      <div class="table file-table" :class="{ 'grid-view': fileView === 'grid', 'with-type-col': showTypeColumn }">
        <div
          class="thead"
          :title="showTypeColumn ? '右键隐藏类型列' : '右键显示类型列'"
          @contextmenu.prevent="showTypeColumn = !showTypeColumn"
        >
          <span class="col-check"><input type="checkbox" :checked="allChecked" :indeterminate="checked.length > 0 && !allChecked" aria-label="全选当前目录" @change="toggleAllChecks" /></span>
          <button
            type="button"
            class="sort-head"
            :class="{ active: sortKey === 'name' }"
            :aria-sort="sortKey === 'name' ? (sortDir === 'asc' ? 'ascending' : 'descending') : 'none'"
            @click="toggleSort('name')"
          >
            <span>名称</span>
            <ChevronUp v-if="sortKey === 'name' && sortDir === 'asc'" :size="11" />
            <ChevronDown v-else-if="sortKey === 'name' && sortDir === 'desc'" :size="11" />
          </button>
          <span v-if="showTypeColumn" class="col-type">类型</span>
          <button
            type="button"
            class="sort-head col-num col-size"
            :class="{ active: sortKey === 'size' }"
            :aria-sort="sortKey === 'size' ? (sortDir === 'asc' ? 'ascending' : 'descending') : 'none'"
            @click="toggleSort('size')"
          >
            <span>大小</span>
            <ChevronUp v-if="sortKey === 'size' && sortDir === 'asc'" :size="11" />
            <ChevronDown v-else-if="sortKey === 'size' && sortDir === 'desc'" :size="11" />
          </button>
          <span class="col-mode">权限</span>
          <button
            type="button"
            class="sort-head col-mtime"
            :class="{ active: sortKey === 'modTime' }"
            :aria-sort="sortKey === 'modTime' ? (sortDir === 'asc' ? 'ascending' : 'descending') : 'none'"
            @click="toggleSort('modTime')"
          >
            <span>修改时间</span>
            <ChevronUp v-if="sortKey === 'modTime' && sortDir === 'asc'" :size="11" />
            <ChevronDown v-else-if="sortKey === 'modTime' && sortDir === 'desc'" :size="11" />
          </button>
        </div>
        <div class="tbody">
          <div
            v-for="row in visibleRows"
            :key="row.key"
            class="trow"
            draggable="true"
            @dragstart="dragRemotePath(row, $event)"
            :class="{
              selected: row.entry.path === selectedPath || checkedSet.has(row.entry.path),
              pressed: row.entry.path === pressedPath,
              dotfile: row.entry.name.startsWith('.'),
            }"
            @pointerdown="onRowPointerDown(row, $event)"
            @click="onRowClick(row, $event)"
            @dblclick="openRow(row)"
            @contextmenu="openContextMenu(row, $event)"
          >
            <span class="col-check" @pointerdown.stop @click.stop>
              <input
                type="checkbox"
                :checked="checkedSet.has(row.entry.path)"
                :aria-label="`选择 ${row.entry.name}`"
                @change="toggleCheck(row.entry.path)"
              />
            </span>
            <span class="col-name" draggable="true" @dragstart.stop="dragRemotePath(row, $event)" :title="row.entry.linkTarget ? `${row.entry.path} → ${row.entry.linkTarget} (${entryType(row.entry)})` : `${row.entry.path} (${entryType(row.entry)})`">
              <span :class="['ico', `ico-${fileVisual(row.entry).tone}`]" aria-hidden="true">
                <component :is="fileVisual(row.entry).icon" :size="18" />
              </span>
              <span class="name-text">{{ row.entry.name }}</span>
            </span>
            <span v-if="showTypeColumn" class="dim col-type" :title="entryType(row.entry)">{{ entryType(row.entry) }}</span>
            <span class="col-num dim col-size">{{ entrySize(row.entry) }}</span>
            <span class="dim mono col-mode" :title="row.entry.mode">{{ ownerMode(row.entry.mode) }}</span>
            <span class="dim col-mtime" :title="row.entry.modTime">{{ row.entry.modTime }}</span>
          </div>
          <p v-if="visibleRows.length === 0" class="empty">
            {{
              pathBusy
                ? '正在读取目录…'
                : fileFilter.trim()
                  ? `没有匹配「${fileFilter.trim()}」的文件或目录。`
                  : rows.length > 0
                    ? '当前已隐藏点文件，点上方眼睛图标可显示。'
                    : '此目录为空，或尚未选择远端路径。'
            }}
          </p>
        </div>
      </div>
    </template>

    <!-- ================= transfer history ================= -->
    <template v-else>
      <div class="toolbar">
        <button class="btn sm" :disabled="historyLoading" @click="loadHistory">刷新</button>
        <button class="btn sm" :disabled="history.length === 0" @click="clearHistory">清空</button>
        <span class="toolbar-spacer"></span>
        <span class="hint">{{ history.length }} 条记录</span>
      </div>
      <div class="table">
        <div class="thead history-head">
          <span>方向</span>
          <span>名称</span>
          <span class="col-num">大小</span>
          <span class="history-path">路径</span>
          <span class="history-time">时间</span>
          <span class="history-error">错误</span>
          <span class="history-actions">操作</span>
        </div>
        <div class="tbody">
          <div
            v-for="rec in history"
            :key="rec.id"
            class="trow history-row"
            :class="{ openable: canOpenRecord(rec) }"
            @dblclick="openRecord(rec)"
          >
            <span :class="rec.direction === 'download' ? 'dir-down' : 'dir-up'">{{ historyDirection(rec) }}</span>
            <span
              class="name-text"
              :title="`${rec.name}\n${historyLocalPath(rec)}\n${rec.at}${rec.error ? `\n${rec.error}` : ''}`"
            >{{ rec.name }}</span>
            <span class="col-num dim">{{ formatBytes(rec.size) }}</span>
            <span class="history-path dim mono ellipsis" :title="`${rec.srcPath} → ${rec.dstPath}`">{{ historyLocalPath(rec) }}</span>
            <span class="history-time dim">{{ rec.at }}</span>
            <span class="history-error dim err-text ellipsis" :title="rec.error">{{ rec.error || '—' }}</span>
            <span class="history-actions">
              <button
                v-if="rec.direction === 'download'"
                class="mini history-open"
                title="打开本地文件或目录"
                :disabled="!canOpenRecord(rec)"
                @click.stop="openRecord(rec)"
              >
                <ExternalLink :size="13" />
                <span>打开</span>
              </button>
              <span v-else class="history-no-action">—</span>
            </span>
          </div>
          <p v-if="history.length === 0" class="empty">
            {{ historyLoading ? '正在读取传输历史…' : '暂无传输记录。' }}
          </p>
        </div>
      </div>
    </template>

    <!-- ================= file context menu & top dialogs ================= -->
    <Teleport to="body">
      <Transition name="glass-menu">
      <div
        v-if="contextMenu"
        class="context-layer"
        @mousedown.self="closeContextMenu"
        @wheel="closeContextMenu"
        @contextmenu.prevent
      >
        <div
          ref="contextMenuEl"
          class="file-context-menu"
          role="menu"
          :style="{ left: `${contextMenu.x}px`, top: `${contextMenu.y}px` }"
        >
        <div class="context-title" :title="contextMenu.row.entry.path">
          {{ actionRows.length > 1 ? `已选择 ${actionRows.length} 项` : contextMenu.row.entry.name }}
        </div>
        <button v-if="canDeployJar" role="menuitem" @click="contextDeployJar">
          <Rocket :size="14" />快速部署
        </button>
        <button role="menuitem" :disabled="actionRows.length !== 1" @click="contextOpen">
          <FolderOpen v-if="contextMenu.row.entry.dir" :size="14" />
          <FileImage v-else-if="imageMimeType(contextMenu.row.entry.name)" :size="14" />
          <FilePenLine v-else :size="14" />
          {{ contextMenu.row.entry.dir ? '打开目录' : imageMimeType(contextMenu.row.entry.name) ? '预览图片' : '在线编辑' }}
        </button>
        <button
          v-if="!contextMenu.row.entry.dir && !imageMimeType(contextMenu.row.entry.name)"
          role="menuitem"
          :disabled="actionRows.length !== 1"
          @click="contextTail"
        >
          <FileText :size="14" />实时追踪日志 (Tail)
        </button>
        <button role="menuitem" :disabled="!canDownload" @click="contextDownload">
          <ArrowDownToLine :size="14" />下载
        </button>
        <button role="menuitem" :disabled="actionRows.length !== 1" @click="openRemoteCopyDialog">
          <ArrowRight :size="14" />复制到服务器…
        </button>
        <button
          role="menuitem"
          :disabled="!canExtract"
          :title="canExtract ? `识别为 ${selectedArchiveType?.label}` : '仅支持常见 ZIP、TAR、7Z、RAR 及单文件压缩格式'"
          @click="contextExtract"
        >
          <ArchiveRestore :size="14" />解压{{ selectedArchiveType ? `（${selectedArchiveType.label}）` : '' }}
        </button>
        <div class="context-separator"></div>
        <button role="menuitem" :disabled="!canEdit" @click="contextInline('rename')">
          <Pencil :size="14" />重命名
        </button>
        <button role="menuitem" :disabled="!canEdit" @click="contextInline('chmod')">
          <Shield :size="14" />修改权限
        </button>
        <div class="context-separator"></div>
        <button class="danger" role="menuitem" :disabled="!canDownload" @click="contextDelete">
          <Trash2 :size="14" />删除
        </button>
      </div>
      </div>
      </Transition>

    <!-- ================= create / rename ================= -->
    <div v-if="inlineKind" class="overlay">
      <form
        class="card name-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="name-dialog-title"
        @submit.prevent="submitInline"
      >
        <div class="name-dialog-heading">
          <span class="name-dialog-icon">
            <FolderPlus v-if="inlineKind === 'mkdir'" :size="17" />
            <Pencil v-else :size="16" />
          </span>
          <span>
            <strong id="name-dialog-title">{{ inlineTitle }}</strong>
            <small :title="inlineParentPath || basePath">目标位置：{{ inlineParentPath || basePath }}</small>
          </span>
          <button
            class="mini icon-only name-dialog-close"
            type="button"
            title="关闭"
            aria-label="关闭"
            :disabled="inlineBusy"
            @click="closeInline"
          ><X :size="14" /></button>
        </div>

        <label class="name-dialog-field">
          <span>{{ inlineKind === 'mkdir' ? '目录名称' : '新名称' }}</span>
          <input
            ref="inlineInputRef"
            v-model="inlineValue"
            class="inline-input"
            spellcheck="false"
            autocapitalize="off"
            autocomplete="off"
            autocorrect="off"
            :aria-label="inlineKind === 'mkdir' ? '目录名称' : '新名称'"
            :disabled="inlineBusy"
            @input="inlineError = ''"
          />
        </label>

        <div class="name-dialog-result" :class="{ error: inlineError }" aria-live="polite">
          <CircleAlert v-if="inlineError" :size="13" />
          <span :title="inlineError || inlineDestination">
            {{ inlineError || `${inlineKind === 'mkdir' ? '创建位置' : '重命名后'}：${inlineDestination}` }}
          </span>
        </div>

        <div class="card-actions name-dialog-actions">
          <button class="btn ghost" type="button" :disabled="inlineBusy" @click="closeInline">取消</button>
          <button class="btn primary" type="submit" :disabled="inlineSubmitDisabled">
            <LoaderCircle v-if="inlineBusy" class="spin" :size="13" />
            <span>{{ inlineBusy ? '处理中…' : inlineKind === 'mkdir' ? '创建目录' : '确认重命名' }}</span>
          </button>
        </div>
      </form>
    </div>

    <!-- ================= archive extraction ================= -->
    <div v-if="extractOpen && extractType" class="overlay">
      <form
        class="card extract-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="extract-dialog-title"
        @submit.prevent="submitExtract"
      >
        <div class="extract-dialog-heading">
          <span class="extract-dialog-icon"><ArchiveRestore :size="17" /></span>
          <span>
            <strong id="extract-dialog-title">解压压缩包</strong>
            <small :title="extractArchivePath">{{ extractArchiveName }}</small>
          </span>
          <span class="archive-format">{{ extractType.label }}</span>
          <button
            class="mini icon-only"
            type="button"
            title="关闭"
            aria-label="关闭"
            :disabled="extractBusy"
            @click="closeExtractDialog"
          ><X :size="14" /></button>
        </div>

        <div class="extract-dialog-body">
          <label class="extract-target-field">
            <span>{{ extractType.single ? '输出文件' : '解压目录' }}</span>
            <input
              v-model="extractTarget"
              spellcheck="false"
              autocapitalize="off"
              autocomplete="off"
              autocorrect="off"
              :disabled="extractBusy"
              :placeholder="extractType.single ? '远端输出文件路径' : '远端解压目录'"
              @input="extractError = ''"
            />
          </label>

          <label class="extract-overwrite" :class="{ warning: extractTargetExists }">
            <input v-model="extractOverwrite" type="checkbox" :disabled="extractBusy" />
            <span>
              <strong>{{ extractType.single ? '覆盖已有文件' : '合并目录并覆盖同名文件' }}</strong>
              <small>
                {{ extractTargetExists
                  ? '当前目标已存在；不勾选时会停止解压。'
                  : '默认保护已有内容；仅在确认目标可覆盖时开启。' }}
              </small>
            </span>
          </label>

          <div v-if="extractBusy" class="activity-progress" role="status" aria-live="polite">
            <div class="activity-progress-head">
              <span><LoaderCircle class="spin" :size="14" /><strong>{{ extractPhase }}</strong></span>
              <small>
                {{ extractTotal > 0 ? `${extractItems} / ${extractTotal} 项` : `已生成 ${extractItems} 项` }}
                <template v-if="extractBytes > 0"> · {{ formatBytes(extractBytes) }}</template>
                · {{ elapsedText(activityElapsed) }}
              </small>
            </div>
            <div class="activity-progress-track" aria-label="解压进行中">
              <span
                class="activity-progress-fill"
                :class="{ indeterminate: extractTotal <= 0 || extractItems <= 0 }"
                :style="extractTotal > 0 && extractItems > 0 ? { width: `${operationPercent(extractItems, extractTotal)}%` } : undefined"
              ></span>
            </div>
            <div class="activity-progress-detail" :title="extractCurrentPath">{{ extractCurrentPath || extractArchiveName }}</div>
          </div>

          <div v-else class="extract-note">
            解压在远程主机执行。{{ extractType.single
              ? `${extractType.label} 是单文件压缩格式，将生成一个文件。`
              : '服务器需要安装与该格式对应的 tar、unzip、7z 或 unrar 工具。' }}
          </div>

          <p class="dialog-error extract-error" role="alert" aria-live="polite">{{ extractError }}</p>
        </div>

        <div class="card-actions extract-dialog-actions">
          <button class="btn ghost" type="button" :disabled="extractBusy" @click="closeExtractDialog">取消</button>
          <button class="btn primary" type="submit" :disabled="extractBusy || !extractTarget.trim()">
            <LoaderCircle v-if="extractBusy" class="spin" :size="13" />
            <ArchiveRestore v-else :size="13" />
            <span>{{ extractBusy ? '正在解压…' : '开始解压' }}</span>
          </button>
        </div>
      </form>
    </div>

    <SftpRemoteCopyDialog
      v-if="remoteCopyTarget"
      :session-id="props.sessionId"
      :source-path="remoteCopyTarget.entry.path"
      @close="remoteCopyTarget = null"
      @copied="remoteCopyTarget = null"
      @error="(msg: string) => fail(msg, '')"
    />
    </Teleport>

    <!-- Transfer tasks pop open in a Liquid Glass modal and collapse into the
         top-right toolbar button so the file list stays unobstructed. -->
    <Teleport to="body">
    <SftpTransferCenterDialog
      v-if="transferDialogMounted"
      :open="transferDetailsOpen"
      :transfers="transfers"
      :stats="transferStats"
      :upload-busy="uploadBusy"
      :can-upload="Boolean(props.sessionId)"
      @close="closeTransferDetails"
      @open-downloaded="openDownloadedTransfer"
      @cancel="cancelTransfer"
      @drop="dropTransfer"
      @upload-file="uploadPicked(false)"
    />

    <!-- ================= upload conflict ================= -->
    <div v-if="uploadConflict" class="overlay">
      <div class="card conflict-card" role="alertdialog" aria-modal="true" aria-labelledby="upload-conflict-title">
        <div class="conflict-heading">
          <span class="conflict-icon"><CircleAlert :size="17" /></span>
          <span>
            <strong id="upload-conflict-title">发现同名文件</strong>
            <small :title="uploadConflict.target">目标位置：{{ uploadConflict.target }}</small>
          </span>
        </div>
        <p class="card-text">
          本次上传共 {{ uploadConflict.total }} 项，其中 {{ uploadConflict.names.length }} 项在目标位置已存在。请选择处理方式：
        </p>
        <div class="conflict-list">
          <span v-for="name in uploadConflict.names.slice(0, 5)" :key="name" :title="name">{{ name }}</span>
          <span v-if="uploadConflict.names.length > 5">另有 {{ uploadConflict.names.length - 5 }} 项…</span>
        </div>
        <div class="card-actions conflict-actions">
          <button class="btn ghost" @click="chooseUploadConflict('cancel')">取消上传</button>
          <button class="btn" @click="chooseUploadConflict('skip')">跳过同名项</button>
          <button class="btn primary" @click="chooseUploadConflict('overwrite')">覆盖并继续</button>
        </div>
      </div>
    </div>

    <!-- ================= confirm ================= -->
      <div v-if="confirmBox" class="overlay confirm-overlay" @click.self="closeConfirm">
        <section
          class="card confirm-dialog"
          :class="{ 'is-warn': confirmBox.kind === 'warn' }"
          role="alertdialog"
          aria-modal="true"
          aria-labelledby="confirm-dialog-title"
        >
          <header class="confirm-dialog-head">
            <span class="confirm-dialog-icon" :class="confirmBox.kind === 'warn' ? 'warn' : 'danger'">
              <CircleAlert v-if="confirmBox.kind === 'warn'" :size="18" />
              <Trash2 v-else :size="18" />
            </span>
            <span class="confirm-dialog-titles">
              <strong id="confirm-dialog-title">{{ confirmBox.title }}</strong>
              <small v-if="confirmBox.subtitle" :title="confirmBox.subtitle">{{ confirmBox.subtitle }}</small>
            </span>
            <button class="mini icon-only confirm-dialog-close" title="关闭" aria-label="关闭确认窗口" @click="closeConfirm"><X :size="14" /></button>
          </header>

          <div class="confirm-dialog-body">
            <div v-if="confirmBox.target" class="confirm-target-pill" :title="confirmBox.target">
              <File :size="14" />
              <span>{{ confirmBox.target }}</span>
            </div>
            <p class="confirm-dialog-text">{{ confirmBox.text }}</p>
            <div v-if="confirmBox.warning" class="confirm-dialog-warn">
              <CircleAlert :size="14" />
              <span>{{ confirmBox.warning }}</span>
            </div>
          </div>

          <footer class="confirm-dialog-actions">
            <button class="btn confirm-btn-cancel" @click="closeConfirm">取消</button>
            <button class="btn confirm-btn-danger" @click="runConfirm">{{ confirmBox.confirmLabel || '确认' }}</button>
          </footer>
        </section>
      </div>

    <!-- ================= delete progress ================= -->
      <div v-if="deleteProgress" class="overlay confirm-overlay">
        <section class="card operation-progress-dialog delete-progress-glass" role="dialog" aria-modal="true" aria-labelledby="delete-progress-title">
          <div class="operation-progress-heading">
            <span class="operation-progress-icon danger"><Trash2 :size="17" /></span>
            <span>
              <strong id="delete-progress-title">{{ deleteProgress.refreshing ? '正在刷新文件列表' : '正在删除远端项目' }}</strong>
              <small>
                {{ deleteProgress.refreshing
                  ? `${deleteProgress.total} / ${deleteProgress.total} 个所选项目已处理`
                  : `第 ${Math.min(deleteProgress.current + 1, deleteProgress.total)} / ${deleteProgress.total} 个所选项目` }}
              </small>
            </span>
          </div>
          <div class="activity-progress operation-progress-body" role="status" aria-live="polite">
            <div class="activity-progress-head">
              <span><i class="delete-pulse-dot" aria-hidden="true"></i><strong>{{ deleteProgress.refreshing ? '正在同步最新目录内容' : deleteProgress.name }}</strong></span>
              <small>
                {{ deleteProgress.itemTotal > 0
                  ? `${deleteProgress.itemCurrent} / ${deleteProgress.itemTotal} 个条目`
                  : deleteProgress.itemCurrent > 0
                    ? `已删除 ${deleteProgress.itemCurrent} 个条目`
                    : '正在统计目录内容' }}
                · {{ elapsedText(activityElapsed) }}
              </small>
            </div>
            <div class="activity-progress-track delete-progress-track" aria-label="删除进行中">
              <span
                class="activity-progress-fill delete-progress-fill"
                :class="{ indeterminate: deleteProgress.itemTotal <= 0 || deleteProgress.refreshing }"
                :style="deleteProgress.itemTotal > 0 && !deleteProgress.refreshing
                  ? { width: `${operationPercent(deleteProgress.itemCurrent, deleteProgress.itemTotal)}%` }
                  : undefined"
              ></span>
            </div>
            <div class="activity-progress-detail" :title="deleteProgress.currentPath">{{ deleteProgress.currentPath }}</div>
          </div>
        </section>
      </div>

    <SftpPermissionDialog
      v-if="permissionTarget"
      :session-id="props.sessionId"
      :path="permissionTarget.entry.path"
      :name="permissionTarget.entry.name"
      :mode="permissionTarget.entry.mode"
      @close="permissionTarget = null"
      @applied="onPermissionApplied"
      @error="(msg: string) => fail(msg, '')"
    />

    <SftpLogTailDialog
      v-if="tailTarget"
      :session-id="props.sessionId"
      :path="tailTarget.entry.path"
      :name="tailTarget.entry.name"
      :initial-size="tailTarget.entry.size"
      @close="tailTarget = null"
      @open-editor="openTailInEditor"
    />

    <SftpImagePreviewDialog
      v-if="imagePreviewTarget"
      :session-id="props.sessionId"
      :path="imagePreviewTarget.entry.path"
      :name="imagePreviewTarget.entry.name"
      :bytes="imagePreviewTarget.entry.size || 0"
      @close="imagePreviewTarget = null"
      @download="downloadPreviewImage"
    />

    <SftpTextEditorDialog
      v-if="editorTargetPath"
      ref="editorDialogRef"
      :session-id="props.sessionId"
      :path="editorTargetPath"
      @close="editorTargetPath = ''"
      @confirm-discard="confirmDiscardEditor"
      @notice="(msg: string) => emit('notice', msg)"
      @error="(msg: string) => fail(msg, '')"
    />
    </Teleport>
  </section>
</template>

<style scoped>
.sftp {
  --wails-drop-target: drop;
  container-type: inline-size;
  position: relative;
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  background: transparent;
  border-left: 0;
  font-size: 12px;
  overflow: hidden;
}

.sftp-ripple-canvas {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  pointer-events: none;
  z-index: 20;
}

.sftp.wails-drop-target-active {
  box-shadow: inset 0 0 0 2px var(--accent);
}

.bar {
  display: flex;
  align-items: center;
  gap: 4px;
  flex: 0 0 42px;
  padding: 6px 10px;
  border-bottom: 1px solid var(--border);
}

.nav-button {
  width: 28px;
  height: 28px;
  display: grid;
  place-items: center;
  flex: 0 0 28px;
  background: var(--surface-tab);
  border: 1px solid var(--border);
  border-radius: 7px;
  color: var(--muted-strong);
  cursor: pointer;
  transition: color 0.1s, border-color 0.1s, background 0.1s, box-shadow 0.1s;
}

.nav-button:disabled { opacity: 0.4; cursor: default; }

.path-hybrid {
  flex: 1;
  min-width: 0;
  height: 28px;
  display: flex;
  align-items: center;
  gap: 2px;
  padding: 0 4px 0 6px;
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 7px;
  cursor: text;
  transition: border-color 0.12s, box-shadow 0.12s;
}

.path-hybrid:hover {
  border-color: var(--border-strong);
}

.path-hybrid.editing {
  padding: 0;
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft);
}

.path-hybrid .path-input {
  width: 100%;
  height: 100%;
  border: 0;
  background: transparent;
  padding: 0 8px;
  font-size: 11.5px;
  font-family: Menlo, Monaco, monospace;
}

.path-edit-btn {
  flex: 0 0 22px;
  width: 22px;
  height: 22px;
  display: grid;
  place-items: center;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: var(--muted);
  cursor: pointer;
  opacity: 0.65;
  transition: opacity 0.12s, color 0.12s, background 0.12s;
}

.path-hybrid:hover .path-edit-btn {
  opacity: 1;
}

.path-edit-btn:hover {
  color: var(--text);
  background: var(--surface-hover);
}

.nav-button:hover {
  color: var(--text);
  border-color: var(--border-strong);
  background: var(--panel-3);
}

.nav-button:active:not(:disabled) {
  color: var(--accent);
  border-color: rgba(76, 154, 255, 0.5);
  background: var(--accent-soft);
  box-shadow: inset 0 0 0 1px rgba(76, 154, 255, 0.2);
}

.path-input,
.inline-input {
  flex: 1;
  min-width: 0;
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 5px;
  color: var(--text);
  font-size: 12px;
  font-family: Menlo, Monaco, monospace;
  padding: 7px 9px;
  outline: none;
}

.path-input:focus,
.inline-input:focus {
  border-color: var(--accent);
}

.crumbs {
  display: flex;
  align-items: center;
  flex: 1;
  min-width: 0;
  overflow-x: auto;
  scrollbar-width: none;
  gap: 2px;
  padding: 0;
  color: var(--muted);
}

.crumb {
  flex: 0 0 auto;
  max-width: 140px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  background: transparent;
  border: none;
  color: var(--muted);
  font-size: 11px;
  cursor: pointer;
  padding: 1px 3px;
  border-radius: 4px;
}

.crumb:hover {
  color: var(--text);
  background: var(--surface-hover);
}

.crumb-sep {
  font-size: 10px;
  opacity: 0.6;
}

.tabs {
  display: flex;
  align-items: center;
  gap: 6px;
  min-height: 42px;
  flex: 0 0 42px;
  overflow: hidden;
  padding: 4px 10px;
  border-bottom: 1px solid var(--border);
  background: transparent;
}

.tabs-droplet-track {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  height: 34px;
  border-radius: 12px;
}

.tab {
  flex: 0 0 auto;
  min-width: 0;
  max-width: none;
  background: transparent;
  height: 26px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  color: var(--muted);
  border-radius: 9px;
  padding: 0 12px;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: color 200ms var(--ease-out), transform 180ms var(--ease-out);
}

.tab:hover {
  color: var(--text);
}

.tab.active {
  color: var(--text);
  font-weight: 600;
  background: transparent;
  border-color: transparent;
  box-shadow: none;
}

.tab:active {
  transform: scale(0.97);
}

.sync-toggle {
  display: inline-flex;
  flex: 0 0 auto;
  align-items: center;
  gap: 5px;
  height: 25px;
  padding: 0 9px;
  border: 1px solid transparent;
  border-radius: 999px;
  background: var(--surface-tab);
  color: var(--muted);
  font-size: 10.5px;
  font-weight: 500;
  cursor: pointer;
  transition: background 160ms ease, color 160ms ease, border-color 160ms ease;
}
.sync-toggle.active {
  color: var(--accent);
  background: var(--accent-soft);
  border-color: color-mix(in srgb, var(--accent) 34%, transparent);
}

.tabs-spacer,
.toolbar-spacer {
  flex: 1;
}

.hint {
  color: var(--muted);
  font-size: 11px;
}

.error-strip {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 6px 10px 0;
  padding: 6px 8px;
  border: 1px solid var(--danger-border);
  background: var(--danger-bg);
  color: var(--danger-text);
  border-radius: 7px;
  font-size: 11.5px;
  line-height: 1.5;
  word-break: break-word;
}

.error-text {
  flex: 1;
  min-width: 0;
}

.toolbar {
  display: flex;
  align-items: center;
  gap: 5px;
  padding: 7px 12px;
  flex-wrap: nowrap;
  overflow: hidden;
  border-bottom: 1px solid var(--border);
}

.file-toolbar {
  flex: 0 0 50px;
  min-height: 50px;
  gap: 6px;
  border-bottom: 0;
  box-sizing: border-box;
}

.file-toolbar > * {
  flex: 0 0 auto;
}

.file-toolbar .toolbar-spacer {
  flex: 1 1 auto;
  min-width: 0;
}

.btn.sm {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 5px 7px;
  font-size: 10.5px;
  border-radius: 5px;
  white-space: nowrap;
}

.btn.danger {
  background: var(--danger);
  border-color: var(--danger);
  color: #fff;
}

.toggle {
  display: flex;
  align-items: center;
  gap: 5px;
  color: var(--muted);
  font-size: 11.5px;
  cursor: pointer;
  white-space: nowrap;
}

.selection-count {
  width: 88px;
  min-width: 0;
  overflow: hidden;
  color: var(--muted);
  font-size: 11px;
  text-align: right;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.selection-count:not(.empty) {
  color: var(--text);
}

.toolbar-more {
  min-width: 32px;
  justify-content: center;
}

.file-toolbar .responsive-label { display: none; }
.file-toolbar .btn.sm { width: 30px; height: 30px; padding: 0; justify-content: center; border-radius: 8px; background: var(--surface-tab); }
.file-toolbar .btn.sm:hover:not(:disabled), .file-toolbar .btn.sm.on { background: var(--accent-soft); color: var(--accent); border-color: color-mix(in srgb, var(--accent) 34%, transparent); }
.file-view-toggle { display: inline-flex; align-items: center; gap: 2px; height: 32px; border-radius: 10px; }
.file-view-toggle .droplet-lens { border-radius: 7px; }
.file-view-toggle button { width: 26px; height: 24px; display: grid; place-items: center; padding: 0; border: 0; border-radius: 7px; color: var(--muted-strong); background: transparent; cursor: pointer; transition: color 180ms var(--ease-out); }
.file-view-toggle button:hover { color: var(--text); }
.file-view-toggle button.active { color: var(--accent); background: transparent; }
.file-toolbar .selection-count { width: 48px; font-size: 10px; }

@container (max-width: 500px) {
  .file-toolbar .selection-count { display: none; }
}

@container (max-width: 380px) {
  .file-toolbar .responsive-label {
    display: none;
  }

  .file-toolbar .btn.sm {
    width: 28px;
    height: 28px;
    justify-content: center;
    padding: 0;
  }

  .file-toolbar .toolbar-more {
    min-width: 28px;
  }
}

@container (max-width: 360px) {
  .selection-count {
    display: none;
  }
}

.table {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  margin: 0 10px 10px;
  border: 1px solid var(--border);
  border-radius: 12px;
  background: var(--surface-tab);
  overflow: hidden;
}

.thead,
.trow {
  display: grid;
  grid-template-columns: 20px minmax(110px, 1fr) 58px 74px 112px;
  align-items: center;
  gap: 6px;
}
.file-table.with-type-col .thead,
.file-table.with-type-col .trow {
  grid-template-columns: 20px minmax(96px, 1fr) 60px 56px 74px 112px;
}

.history-head,
.history-row {
  display: grid;
  grid-template-columns: 62px minmax(90px, 1.6fr) 72px minmax(120px, 2.4fr) 140px minmax(80px, 1fr) 72px;
  align-items: center;
  gap: 6px;
}

.history-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
}

.history-open {
  min-width: 54px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  color: var(--accent);
}

.history-open:disabled {
  color: var(--muted);
  opacity: 0.45;
}

.history-no-action {
  width: 54px;
  color: var(--muted);
  text-align: center;
}

.history-row.openable {
  cursor: pointer;
}

@container (max-width: 620px) {
  .history-head,
  .history-row {
    grid-template-columns: 58px minmax(86px, 1fr) 64px 58px;
  }

  .history-path,
  .history-time,
  .history-error {
    display: none;
  }
}

.thead {
  min-height: 34px;
  padding: 6px;
  color: var(--muted);
  font-size: 11px;
  border-bottom: 1px solid var(--border);
  position: sticky;
  top: 0;
  background: var(--panel-2);
  z-index: 1;
}

.tbody {
  flex: 1;
  overflow: auto;
  min-height: 0;
}

.col-check input { width: 15px; height: 15px; margin: 0; accent-color: var(--accent); cursor: pointer; }
.file-table .thead > span, .file-table .trow > span { min-width: 0; }
.file-table .col-name { gap: 8px; }
.file-table .name-text { font-size: 11.5px; }
.file-table .dim { font-size: 10.5px; }
@container (max-width: 440px) {
  .file-table .thead, .file-table .trow { grid-template-columns: 20px minmax(110px, 1fr) 56px 74px; }
  .file-table.with-type-col .thead, .file-table.with-type-col .trow { grid-template-columns: 20px minmax(96px, 1fr) 56px 56px 74px; }
  .file-table .col-mtime { display: none; }
}
@container (max-width: 340px) {
  .file-table .thead, .file-table .trow { grid-template-columns: 20px minmax(100px, 1fr) 56px; }
  .file-table.with-type-col .thead, .file-table.with-type-col .trow { grid-template-columns: 20px minmax(90px, 1fr) 56px 56px; }
  .file-table .col-mode { display: none; }
  .sync-toggle span { display: none; }
}
.file-table.grid-view .thead { display: none; }
.file-table.grid-view .tbody { display: grid; grid-template-columns: repeat(auto-fill, minmax(120px, 1fr)); align-content: start; gap: 8px; padding: 8px; }
.file-table.grid-view .trow { position: relative; display: flex; flex-direction: column; justify-content: center; min-height: 118px; padding: 20px 8px 10px; gap: 8px; border: 1px solid var(--border); border-radius: 7px; }
.file-table.grid-view .trow > .col-check { position: absolute; top: 8px; left: 8px; }
.file-table.grid-view .col-name { flex-direction: column; width: 100%; }
.file-table.grid-view .name-text { width: 100%; text-align: center; }
.file-table.grid-view .ico, .file-table.grid-view .ico svg { width: 28px; height: 28px; }
.file-table.grid-view .col-type, .file-table.grid-view .col-mode, .file-table.grid-view .col-mtime { display: none; }

.trow {
  min-height: 36px;
  padding: 5px 8px;
  border-radius: 0;
  border: 0;
  border-bottom: 1px solid var(--border);
  cursor: default;
  white-space: nowrap;
  transition: background-color 110ms ease, box-shadow 110ms ease, opacity 140ms ease;
}

.trow.dotfile {
  opacity: 0.76;
}

.trow:hover {
  background: var(--surface-hover);
  opacity: 1;
}

.trow.selected {
  background: var(--accent-soft);
  box-shadow: inset 3px 0 0 var(--accent);
}

.trow.selected .name-text {
  color: var(--text);
  font-weight: 500;
}

.trow.pressed {
  background: var(--accent-soft);
  box-shadow: inset 3px 0 0 var(--accent), inset 0 0 0 1px var(--accent);
}

.context-layer {
  position: fixed;
  inset: 0;
  z-index: 70;
}

.file-context-menu {
  position: fixed;
  width: 196px;
  padding: 5px;
  font-size: 12px;
  background: var(--glass-fill-strong);
  backdrop-filter: blur(24px) saturate(185%);
  -webkit-backdrop-filter: blur(24px) saturate(185%);
  border: 1px solid var(--glass-stroke);
  border-radius: 12px;
  box-shadow: var(--shadow-popover);
  outline: none;
}

.context-title {
  height: 29px;
  padding: 6px 8px;
  color: var(--muted);
  font-size: 10.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.file-context-menu button {
  width: 100%;
  height: 31px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 8px;
  color: var(--text);
  background: transparent;
  border: 0;
  border-radius: var(--radius-sm);
  cursor: pointer;
  text-align: left;
}

.file-context-menu button:hover:not(:disabled),
.file-context-menu button:focus-visible {
  color: var(--accent);
  background: var(--accent-soft);
  outline: none;
}

.file-context-menu button.danger {
  color: var(--danger);
}

.file-context-menu button.danger:hover:not(:disabled),
.file-context-menu button.danger:focus-visible {
  color: var(--danger-text);
  background: var(--danger-soft);
}

.file-context-menu button:disabled {
  opacity: 0.42;
  cursor: default;
}

.context-separator {
  height: 1px;
  margin: 4px 5px;
  background: var(--border);
}

.col-check {
  display: flex;
  align-items: center;
  justify-content: center;
}

.col-num {
  text-align: right;
}

.col-name,
.name-text {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}

.name-text {
  display: block;
}

.ico {
  width: 18px;
  height: 18px;
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.ico-folder,
.ico-key {
  color: var(--warning);
}
.ico-folder { color: #3b82f6; }
.ico-folder :deep(svg) { fill: rgba(59, 130, 246, 0.22); }
.ico-package, .ico-archive { color: #f18a23; }

.ico-link {
  color: color-mix(in srgb, var(--accent) 58%, #9b6cff);
}

.ico-archive,
.ico-package {
  color: color-mix(in srgb, var(--warning) 78%, var(--danger));
}

.ico-spreadsheet {
  color: var(--ok);
}

.ico-document {
  color: var(--accent);
}

.ico-pdf {
  color: var(--danger);
}

.ico-presentation {
  color: color-mix(in srgb, var(--warning) 62%, var(--danger));
}

.ico-image {
  color: color-mix(in srgb, var(--accent) 45%, #d05ace);
}

.ico-media {
  color: color-mix(in srgb, var(--danger) 62%, #a66cff);
}

.ico-code {
  color: color-mix(in srgb, var(--accent) 58%, #19bca5);
}

.ico-data {
  color: color-mix(in srgb, var(--accent) 58%, #8b5cf6);
}

.ico-config {
  color: var(--muted-strong);
}

.ico-generic {
  color: var(--muted);
}

.dim {
  color: var(--muted);
  font-size: 11.5px;
  overflow: hidden;
  text-overflow: ellipsis;
}

.mono {
  font-family: Menlo, Monaco, monospace;
  font-size: 11px;
}

.ellipsis {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.err-text {
  color: var(--danger-text);
}

.dir-up {
  color: var(--accent);
}

.dir-down {
  color: var(--ok);
}

.overlay {
  position: fixed;
  inset: 0;
  font-size: 12px;
  background: var(--modal-overlay);
  backdrop-filter: blur(8px);
  -webkit-backdrop-filter: blur(8px);
  display: grid;
  place-items: center;
  z-index: 80;
}

/* The dirty-editor confirmation must sit above the editor surface itself.
   Both overlays live in this component, so equal z-index values let the
   later editor overlay cover the confirmation and block its buttons. */
.confirm-overlay {
  z-index: 120;
  background: rgba(15, 23, 42, 0.24);
  backdrop-filter: blur(10px) saturate(130%);
  -webkit-backdrop-filter: blur(10px) saturate(130%);
}
:global(:root[data-theme='dark'] .confirm-overlay) {
  background: rgba(4, 7, 12, 0.56);
}

.confirm-dialog,
.delete-progress-glass {
  width: min(430px, 92vw);
  padding: 0;
  overflow: hidden;
  border-radius: 16px;
  background: rgba(248, 251, 254, 0.84);
  backdrop-filter: blur(26px) saturate(185%);
  -webkit-backdrop-filter: blur(26px) saturate(185%);
  border: 1px solid rgba(255, 255, 255, 0.78);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.9),
    0 22px 54px rgba(15, 23, 42, 0.18),
    0 4px 14px rgba(15, 23, 42, 0.08);
  animation: confirmDialogIn 220ms cubic-bezier(0.22, 1.15, 0.36, 1);
}
:global(:root[data-theme='dark'] .confirm-dialog),
:global(:root[data-theme='dark'] .delete-progress-glass) {
  background: rgba(22, 27, 36, 0.84);
  border-color: rgba(255, 255, 255, 0.12);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.12),
    0 26px 64px rgba(0, 0, 0, 0.56),
    0 4px 16px rgba(0, 0, 0, 0.32);
}

.confirm-dialog-head {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 16px 18px 14px;
  border-bottom: 1px solid rgba(15, 23, 42, 0.07);
}
:global(:root[data-theme='dark'] .confirm-dialog-head) {
  border-bottom-color: rgba(255, 255, 255, 0.08);
}

.confirm-dialog-icon {
  width: 38px;
  height: 38px;
  flex: 0 0 38px;
  display: grid;
  place-items: center;
  border-radius: 11px;
}
.confirm-dialog-icon.danger {
  color: #d93838;
  background: linear-gradient(155deg, rgba(239, 68, 68, 0.18), rgba(220, 38, 38, 0.07));
  border: 1px solid rgba(239, 68, 68, 0.24);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.65);
}
.confirm-dialog-icon.warn {
  color: #c27803;
  background: linear-gradient(155deg, rgba(245, 158, 11, 0.18), rgba(217, 119, 6, 0.07));
  border: 1px solid rgba(245, 158, 11, 0.28);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.65);
}
:global(:root[data-theme='dark'] .confirm-dialog-icon.danger) {
  color: #ff7b7b;
  background: linear-gradient(155deg, rgba(248, 113, 113, 0.22), rgba(220, 38, 38, 0.1));
  border-color: rgba(248, 113, 113, 0.28);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.12);
}
:global(:root[data-theme='dark'] .confirm-dialog-icon.warn) {
  color: #fbbf24;
  background: linear-gradient(155deg, rgba(251, 191, 36, 0.2), rgba(217, 119, 6, 0.1));
  border-color: rgba(251, 191, 36, 0.28);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.12);
}

.confirm-dialog-titles {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.confirm-dialog-titles strong {
  color: var(--text);
  font-size: 14px;
  font-weight: 600;
  line-height: 1.3;
}
.confirm-dialog-titles small {
  color: var(--muted);
  font-size: 11px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: var(--mono);
}
.confirm-dialog-close {
  flex: 0 0 26px;
}

.confirm-dialog-body {
  display: flex;
  flex-direction: column;
  gap: 11px;
  padding: 15px 18px 16px;
}

.confirm-target-pill {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  max-width: 100%;
  padding: 8px 11px;
  border-radius: 10px;
  background: rgba(15, 23, 42, 0.045);
  border: 1px solid rgba(15, 23, 42, 0.08);
  color: var(--text);
  font-size: 12px;
  font-weight: 500;
}
.confirm-target-pill span {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
:global(:root[data-theme='dark'] .confirm-target-pill) {
  background: rgba(255, 255, 255, 0.05);
  border-color: rgba(255, 255, 255, 0.1);
}

.confirm-dialog-text {
  margin: 0;
  color: var(--muted);
  font-size: 12.5px;
  line-height: 1.65;
}

.confirm-dialog-warn {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  padding: 8px 10px;
  border-radius: 9px;
  color: #c23030;
  background: rgba(239, 68, 68, 0.08);
  border: 1px solid rgba(239, 68, 68, 0.2);
  font-size: 11.5px;
  line-height: 1.5;
}
.confirm-dialog-warn svg {
  flex: 0 0 auto;
  margin-top: 2px;
}
:global(:root[data-theme='dark'] .confirm-dialog-warn) {
  color: #fda4af;
  background: rgba(239, 68, 68, 0.14);
  border-color: rgba(248, 113, 113, 0.26);
}

.confirm-dialog-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  padding: 12px 18px 16px;
  background: rgba(15, 23, 42, 0.025);
  border-top: 1px solid rgba(15, 23, 42, 0.06);
}
:global(:root[data-theme='dark'] .confirm-dialog-actions) {
  background: rgba(255, 255, 255, 0.025);
  border-top-color: rgba(255, 255, 255, 0.07);
}

.confirm-btn-cancel {
  min-width: 72px;
  height: 32px;
  border-radius: 9px;
  background: rgba(255, 255, 255, 0.72);
  border: 1px solid rgba(15, 23, 42, 0.12);
  color: var(--text);
  font-weight: 500;
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.8);
}
.confirm-btn-cancel:hover {
  background: rgba(255, 255, 255, 0.94);
}
:global(:root[data-theme='dark'] .confirm-btn-cancel) {
  background: rgba(255, 255, 255, 0.07);
  border-color: rgba(255, 255, 255, 0.14);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.1);
}
:global(:root[data-theme='dark'] .confirm-btn-cancel:hover) {
  background: rgba(255, 255, 255, 0.12);
}

.btn.confirm-btn-danger {
  min-width: 88px;
  height: 32px;
  border-radius: 9px;
  color: #ffffff;
  font-weight: 600;
  border: 1px solid rgba(220, 38, 38, 0.65);
  background: linear-gradient(180deg, #ef5350 0%, #d93636 100%);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.28),
    0 4px 12px rgba(217, 54, 54, 0.28);
  transition: filter 160ms ease, transform 140ms ease, box-shadow 160ms ease;
}
.btn.confirm-btn-danger:hover:not(:disabled) {
  color: #ffffff;
  background: linear-gradient(180deg, #f25f5c 0%, #df3d3d 100%);
  border-color: rgba(220, 38, 38, 0.78);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.34),
    0 6px 16px rgba(217, 54, 54, 0.36);
}
.btn.confirm-btn-danger:active:not(:disabled) {
  transform: scale(0.98);
}

.delete-pulse-dot {
  position: relative;
  display: inline-block;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #e5484d;
  box-shadow: 0 0 8px rgba(229, 72, 77, 0.55);
}
.delete-pulse-dot::after {
  content: '';
  position: absolute;
  inset: -3px;
  border-radius: 50%;
  border: 1.5px solid rgba(229, 72, 77, 0.55);
  animation: transferPulseRing 1.7s cubic-bezier(0.22, 0.61, 0.36, 1) infinite;
}
.delete-progress-track {
  border-radius: 999px;
  background: rgba(239, 68, 68, 0.12);
}
.delete-progress-fill {
  border-radius: inherit;
  background: linear-gradient(90deg, #d93636 0%, #ef5350 65%, #ff7b7b 100%);
  box-shadow: 0 0 10px rgba(239, 68, 68, 0.38);
}

@keyframes confirmDialogIn {
  from {
    opacity: 0;
    transform: scale(0.95) translateY(6px);
  }
  to {
    opacity: 1;
    transform: scale(1) translateY(0);
  }
}

:global(:root[data-motion='reduced'] .confirm-dialog),
:global(:root[data-motion='reduced'] .delete-progress-glass),
:global(:root[data-motion='reduced'] .delete-pulse-dot::after) {
  animation: none !important;
}
@media (prefers-reduced-motion: reduce) {
  .confirm-dialog,
  .delete-progress-glass,
  .delete-pulse-dot::after {
    animation: none !important;
  }
}

.card {
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 16px 18px;
  width: min(460px, 92vw);
  box-shadow: var(--shadow-popover);
}

.name-dialog {
  width: min(440px, 92vw);
  min-height: 238px;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  padding: 0;
  overflow: hidden;
}

.name-dialog-heading {
  display: flex;
  min-height: 62px;
  align-items: center;
  gap: 10px;
  padding: 0 18px;
  border-bottom: 1px solid var(--border);
}

.name-dialog-heading > span:nth-child(2) {
  min-width: 0;
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 3px;
}

.name-dialog-heading strong {
  color: var(--text);
  font-size: 14px;
  font-weight: 600;
}

.name-dialog-heading small {
  overflow: hidden;
  color: var(--muted);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.name-dialog-icon {
  width: 34px;
  height: 34px;
  flex: 0 0 34px;
  display: grid;
  place-items: center;
  color: var(--accent);
  background: var(--accent-soft);
  border-radius: 6px;
}

.name-dialog-close {
  flex: 0 0 26px;
}

.name-dialog-field {
  display: flex;
  flex-direction: column;
  gap: 7px;
  padding: 18px 18px 0;
  color: var(--muted-strong);
  font-size: 11px;
}

.name-dialog-field .inline-input {
  width: 100%;
  height: 34px;
  box-sizing: border-box;
  flex: none;
  padding: 0 10px;
}

.name-dialog-field .inline-input:focus {
  box-shadow: 0 0 0 2px var(--accent-soft);
}

.name-dialog-result {
  display: flex;
  min-height: 34px;
  box-sizing: border-box;
  align-items: center;
  gap: 6px;
  margin: 9px 18px 0;
  padding: 0 9px;
  overflow: hidden;
  color: var(--muted);
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: 5px;
  font-size: 10.5px;
}

.name-dialog-result span {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.name-dialog-result.error {
  color: var(--danger-text);
  background: var(--danger-bg);
  border-color: var(--danger-border);
}

.name-dialog-actions {
  min-height: 58px;
  margin-top: auto;
  padding: 0 18px;
  border-top: 1px solid var(--border);
}

.extract-dialog {
  width: min(500px, 92vw);
  min-height: 370px;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  padding: 0;
  overflow: hidden;
}

.extract-dialog-heading {
  display: flex;
  min-height: 64px;
  align-items: center;
  gap: 10px;
  padding: 0 18px;
  border-bottom: 1px solid var(--border);
}

.extract-dialog-heading > span:nth-child(2) {
  min-width: 0;
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 3px;
}

.extract-dialog-heading strong {
  color: var(--text);
  font-size: 14px;
  font-weight: 600;
}

.extract-dialog-heading small {
  overflow: hidden;
  color: var(--muted);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.extract-dialog-icon {
  width: 34px;
  height: 34px;
  flex: 0 0 34px;
  display: grid;
  place-items: center;
  color: var(--accent);
  background: var(--accent-soft);
  border-radius: 6px;
}

.archive-format {
  flex: 0 0 auto;
  padding: 4px 7px;
  color: var(--accent);
  background: var(--accent-soft);
  border: 1px solid rgba(76, 154, 255, 0.35);
  border-radius: 4px;
  font-family: Menlo, Monaco, monospace;
  font-size: 10px;
}

.extract-dialog-body {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 12px;
  padding: 18px 18px 8px;
}

.extract-target-field {
  display: flex;
  flex-direction: column;
  gap: 7px;
  color: var(--muted-strong);
  font-size: 11px;
}

.extract-target-field input {
  width: 100%;
  height: 34px;
  box-sizing: border-box;
  padding: 0 10px;
  color: var(--text);
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 5px;
  outline: none;
  font-family: Menlo, Monaco, monospace;
  font-size: 11.5px;
}

.extract-target-field input:focus {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft);
}

.extract-overwrite {
  display: flex;
  min-height: 58px;
  box-sizing: border-box;
  align-items: center;
  gap: 10px;
  padding: 9px 11px;
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: 6px;
  cursor: pointer;
}

.extract-overwrite.warning {
  background: var(--warning-bg);
  border-color: var(--warning-border);
}

.extract-overwrite > span {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.extract-overwrite strong {
  color: var(--text);
  font-size: 11.5px;
  font-weight: 500;
}

.extract-overwrite small {
  color: var(--muted);
  font-size: 10.5px;
  line-height: 1.4;
}

.extract-note {
  min-height: 78px;
  box-sizing: border-box;
  display: flex;
  align-items: center;
  padding: 8px 10px;
  color: var(--muted);
  background: var(--panel-2);
  border-left: 2px solid var(--accent);
  font-size: 10.5px;
  line-height: 1.5;
}

.activity-progress {
  min-height: 78px;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 9px;
  padding: 9px 10px;
  overflow: hidden;
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: 6px;
}

.activity-progress-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.activity-progress-head > span {
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 7px;
  color: var(--accent);
}

.activity-progress-head strong {
  overflow: hidden;
  color: var(--text);
  font-size: 11.5px;
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.activity-progress-head small {
  flex: 0 0 auto;
  color: var(--muted);
  font-family: Menlo, Monaco, monospace;
  font-size: 10px;
}

.activity-progress-track {
  position: relative;
  height: 7px;
  overflow: hidden;
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 4px;
}

.activity-progress-fill {
  position: absolute;
  inset-block: 0;
  width: 0;
  background: var(--accent);
  border-radius: inherit;
  transition: width 0.18s linear;
}

.activity-progress-fill.indeterminate {
  width: 34%;
  animation: activity-slide 1.15s ease-in-out infinite;
}

.activity-progress-detail {
  overflow: hidden;
  color: var(--muted);
  font-family: Menlo, Monaco, monospace;
  font-size: 10px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

@keyframes activity-slide {
  from {
    transform: translateX(-120%);
  }
  to {
    transform: translateX(300%);
  }
}

.extract-error {
  min-height: 18px;
  margin: 0;
}

.extract-dialog-actions {
  min-height: 58px;
  padding: 0 18px;
  border-top: 1px solid var(--border);
}

.operation-progress-dialog {
  width: min(440px, 92vw);
  min-height: 208px;
  box-sizing: border-box;
  padding: 0;
  overflow: hidden;
}

.operation-progress-heading {
  display: flex;
  min-height: 68px;
  align-items: center;
  gap: 10px;
  padding: 0 18px;
  border-bottom: 1px solid var(--border);
}

.operation-progress-heading > span:last-child {
  min-width: 0;
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 3px;
}

.operation-progress-heading strong {
  color: var(--text);
  font-size: 14px;
  font-weight: 600;
}

.operation-progress-heading small {
  color: var(--muted);
  font-size: 11px;
}

.operation-progress-icon {
  width: 34px;
  height: 34px;
  flex: 0 0 34px;
  display: grid;
  place-items: center;
  border-radius: 6px;
}

.operation-progress-icon.danger {
  color: var(--danger-text);
  background: var(--danger-bg);
  border: 1px solid var(--danger-border);
}

.operation-progress-body {
  min-height: 104px;
  margin: 18px;
}

.conflict-card {
  width: min(480px, 92vw);
  min-height: 250px;
  box-sizing: border-box;
}

.conflict-heading {
  display: flex;
  min-height: 48px;
  align-items: center;
  gap: 10px;
  margin-bottom: 12px;
}

.conflict-heading > span:last-child {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.conflict-heading strong {
  color: var(--text);
  font-size: 14px;
  font-weight: 600;
}

.conflict-heading small {
  overflow: hidden;
  color: var(--muted);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.conflict-icon {
  flex: 0 0 36px;
  height: 36px;
  display: grid;
  place-items: center;
  color: var(--warning-text);
  background: var(--warning-bg);
  border: 1px solid var(--warning-border);
  border-radius: 6px;
}

.conflict-list {
  display: flex;
  min-height: 60px;
  max-height: 142px;
  flex-direction: column;
  gap: 2px;
  overflow: auto;
  margin: 10px 0 16px;
  padding: 7px 9px;
  color: var(--text);
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: 6px;
  font-family: Menlo, Monaco, monospace;
  font-size: 11px;
}

.conflict-list span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.conflict-actions {
  min-height: 32px;
}

.dialog-error {
  min-height: 18px;
  margin: 0 0 8px;
  color: var(--danger-text);
  font-size: 11px;
}

.card-text {
  color: var(--muted);
  font-size: 12px;
  line-height: 1.7;
  white-space: pre-line;
  margin: 0 0 14px;
}

.spin {
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.card-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}

.file-filter-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0 10px 6px;
  padding: 0 8px;
  height: 30px;
  flex: 0 0 30px;
  border-radius: 8px;
  background: var(--input);
  border: 1px solid var(--border);
  color: var(--muted);
}
.file-filter-bar:focus-within {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft);
}
.file-filter-bar input {
  flex: 1;
  min-width: 0;
  border: 0;
  background: transparent;
  color: var(--text);
  font-size: 11.5px;
  outline: none;
}
.file-filter-count {
  flex: 0 0 auto;
  font-size: 10.5px;
  color: var(--muted);
  font-variant-numeric: tabular-nums;
}
.file-filter-clear {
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
.file-filter-clear:hover {
  color: var(--text);
  background: var(--surface-hover);
}
.sort-head {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  min-width: 0;
  padding: 2px 4px;
  margin: -2px -4px;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
  transition: color 120ms ease, background 120ms ease;
}
.sort-head.col-num {
  justify-content: flex-end;
}
.sort-head:hover {
  color: var(--text);
  background: var(--surface-hover);
}
.sort-head.active {
  color: var(--accent);
  font-weight: 600;
}
</style>
