<script lang="ts" setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch, type Component } from 'vue'
import {
  ArrowDownToLine,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  ArchiveRestore,
  CircleAlert,
  CircleCheck,
  ClipboardPaste,
  ChevronDown,
  ChevronUp,
  Database,
  File,
  FileArchive,
  FileAudio,
  FileChartColumn,
  FileCode2,
  FileCog,
  FileImage,
  FileJson2,
  FileKey2,
  FilePenLine,
  FileSpreadsheet,
  FileTerminal,
  FileText,
  FileType2,
  FileVideo,
  ExternalLink,
  Eye,
  EyeOff,
  Folder,
  FolderOpen,
  FolderPlus,
  FolderUp,
  House,
  Link,
  LayoutGrid,
  List,
  LoaderCircle,
  Maximize2,
  MoreHorizontal,
  Package,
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
  SftpChmod,
  CancelTransfer,
  SftpDelete,
  SftpDownload,
  SftpCopyRemote,
  SftpExtract,
  SftpHome,
  SftpList,
  SftpMkdir,
  SftpReadFile,
  SessionCwd,
  SftpRename,
  SftpUploadMany,
  SftpWriteFile,
  Sessions,
  SyncHistory,
} from '../../wailsjs/go/main/App'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import { errorText } from '../lib/api'
import { emitCanvasRipple, useDropletIndicator } from '../lib/motion'
import { setRemotePathDrag } from '../lib/remotePathDrag'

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
type PermissionBit = 1 | 2 | 4
type EditorNotice = { kind: 'loading' | 'success' | 'error'; text: string }
type UploadConflictChoice = 'overwrite' | 'skip' | 'cancel'
interface UploadConflictDialog {
  names: string[]
  total: number
  target: string
}

interface ArchiveType {
  label: string
  suffix: string
  single: boolean
}

type FileIconTone =
  | 'archive'
  | 'code'
  | 'config'
  | 'data'
  | 'document'
  | 'folder'
  | 'generic'
  | 'image'
  | 'key'
  | 'link'
  | 'media'
  | 'package'
  | 'pdf'
  | 'presentation'
  | 'spreadsheet'

interface FileVisual {
  icon: Component
  tone: FileIconTone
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
}>()

const LIST_LIMIT = 200
const READ_LIMIT = 2 * 1024 * 1024
const SAVE_LIMIT = 1024 * 1024
const SUMMARY_LINGER_MS = 8000
const PERMISSION_OPTIONS: Array<{ label: string; bit: PermissionBit }> = [
  { label: '读取', bit: 4 },
  { label: '写入', bit: 2 },
  { label: '执行', bit: 1 },
]
const PERMISSION_SCOPES = [0, 1, 2]
const ARCHIVE_TYPES: ArchiveType[] = [
  { label: 'TAR.BZ2', suffix: '.tar.bz2', single: false },
  { label: 'TAR.GZ', suffix: '.tar.gz', single: false },
  { label: 'TAR.XZ', suffix: '.tar.xz', single: false },
  { label: 'TAR.ZST', suffix: '.tar.zst', single: false },
  { label: 'TBZ2', suffix: '.tbz2', single: false },
  { label: 'TBZ', suffix: '.tbz', single: false },
  { label: 'TGZ', suffix: '.tgz', single: false },
  { label: 'TXZ', suffix: '.txz', single: false },
  { label: 'TZST', suffix: '.tzst', single: false },
  { label: 'ZIP', suffix: '.zip', single: false },
  { label: 'TAR', suffix: '.tar', single: false },
  { label: '7Z', suffix: '.7z', single: false },
  { label: 'RAR', suffix: '.rar', single: false },
  { label: 'BZ2 单文件', suffix: '.bz2', single: true },
  { label: 'GZ 单文件', suffix: '.gz', single: true },
  { label: 'XZ 单文件', suffix: '.xz', single: true },
  { label: 'ZST 单文件', suffix: '.zst', single: true },
]
const FILE_VISUALS: Record<FileIconTone, FileVisual> = {
  archive: { icon: FileArchive, tone: 'archive' },
  code: { icon: FileCode2, tone: 'code' },
  config: { icon: FileCog, tone: 'config' },
  data: { icon: FileJson2, tone: 'data' },
  document: { icon: FileText, tone: 'document' },
  folder: { icon: Folder, tone: 'folder' },
  generic: { icon: File, tone: 'generic' },
  image: { icon: FileImage, tone: 'image' },
  key: { icon: FileKey2, tone: 'key' },
  link: { icon: Link, tone: 'link' },
  media: { icon: FileVideo, tone: 'media' },
  package: { icon: Package, tone: 'package' },
  pdf: { icon: FileText, tone: 'pdf' },
  presentation: { icon: FileChartColumn, tone: 'presentation' },
  spreadsheet: { icon: FileSpreadsheet, tone: 'spreadsheet' },
}
const AUDIO_FILE_VISUAL: FileVisual = { icon: FileAudio, tone: 'media' }
const DATABASE_FILE_VISUAL: FileVisual = { icon: Database, tone: 'data' }
const FONT_FILE_VISUAL: FileVisual = { icon: FileType2, tone: 'document' }
const SCRIPT_FILE_VISUAL: FileVisual = { icon: FileTerminal, tone: 'code' }
const ARCHIVE_EXTENSIONS = new Set(['cab', 'lz', 'lz4', 'lzh', 'arj'])
const SPREADSHEET_EXTENSIONS = new Set(['xls', 'xlsx', 'xlsm', 'xlsb', 'ods', 'csv', 'tsv', 'numbers'])
const DOCUMENT_EXTENSIONS = new Set(['doc', 'docx', 'odt', 'rtf', 'txt', 'md', 'markdown', 'pages'])
const PRESENTATION_EXTENSIONS = new Set(['ppt', 'pptx', 'pptm', 'odp', 'key'])
const IMAGE_EXTENSIONS = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'bmp', 'ico', 'tif', 'tiff', 'heic', 'avif'])
const VIDEO_EXTENSIONS = new Set(['mp4', 'mkv', 'mov', 'avi', 'webm', 'flv', 'wmv', 'm4v', 'mpeg', 'mpg'])
const AUDIO_EXTENSIONS = new Set(['mp3', 'wav', 'flac', 'aac', 'm4a', 'ogg', 'opus', 'wma'])
const CODE_EXTENSIONS = new Set([
  'c', 'cc', 'cpp', 'cs', 'css', 'dart', 'go', 'h', 'hpp', 'html', 'java', 'js', 'jsx', 'kt', 'kts',
  'less', 'lua', 'php', 'py', 'rb', 'rs', 'sass', 'scala', 'scss', 'sql', 'swift', 'ts', 'tsx', 'vue',
])
const SCRIPT_EXTENSIONS = new Set(['sh', 'bash', 'zsh', 'fish', 'bat', 'cmd', 'ps1'])
const DATA_EXTENSIONS = new Set(['json', 'jsonl', 'xml', 'yaml', 'yml', 'toml', 'properties'])
const DATABASE_EXTENSIONS = new Set(['db', 'db3', 'sqlite', 'sqlite3', 'mdb', 'accdb'])
const PACKAGE_EXTENSIONS = new Set(['jar', 'war', 'ear', 'apk', 'deb', 'rpm', 'dmg', 'iso', 'pkg', 'whl'])
const KEY_EXTENSIONS = new Set(['pem', 'key', 'crt', 'cer', 'p12', 'pfx', 'pub'])
const FONT_EXTENSIONS = new Set(['ttf', 'otf', 'woff', 'woff2', 'eot'])
const CONFIG_NAMES = new Set([
  '.dockerignore', '.editorconfig', '.env', '.gitattributes', '.gitignore', '.npmrc', '.prettierrc',
  'dockerfile', 'jenkinsfile', 'makefile', 'nginx.conf', 'procfile',
])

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
const outerLoading = ref(false)
const pathBusy = ref(false)
const syncWithTerminal = ref(true)

// listing
const rows = ref<Row[]>([])
const showDotfiles = ref(true)
const visibleRows = computed(() => (showDotfiles.value ? rows.value : rows.value.filter((row) => !row.entry.name.startsWith('.'))))
const rippleCanvas = ref<HTMLCanvasElement | null>(null)
const checked = ref<string[]>([])
// 行渲染里每行查一次数组是 O(n²)；查 Set 是 O(1)。
const checkedSet = computed(() => new Set(checked.value))
const allChecked = computed(() => visibleRows.value.length > 0 && visibleRows.value.every((row) => checkedSet.value.has(row.entry.path)))
const selectedPath = ref('')
const lastError = ref('')
const confirmBox = ref<{ text: string; action: () => void } | null>(null)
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
const permissionOpen = ref(false)
const permissionPath = ref('')
const permissionName = ref('')
const permissionValue = ref('644')
const permissionBusy = ref(false)
const permissionError = ref('')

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
const transferFilter = ref<'all' | 'download' | 'upload' | 'copy'>('all')
let resolveUploadConflict: ((choice: UploadConflictChoice) => void) | null = null

// remote-to-remote copy
const remoteCopyOpen = ref(false)
const remoteCopyBusy = ref(false)
const remoteCopySessions = ref<model.SessionInfo[]>([])
const remoteCopyDestinationSession = ref('')
const remoteCopyDestinationDir = ref('')
const remoteCopyOverwrite = ref(false)
const remoteCopyError = ref('')
const remoteCopySource = computed(() => actionRows.value.length === 1 ? actionRows.value[0] : null)

// text editor
const editorOpen = ref(false)
const editorPath = ref('')
const editorText = ref('')
const editorOriginal = ref('')
const editorBytes = ref(0)
const editorLoading = ref(false)
const editorSaving = ref(false)
const editorLoadFailed = ref(false)
const editorNotice = ref<EditorNotice | null>(null)
const editorTextarea = ref<HTMLTextAreaElement | null>(null)
const editorSearchInput = ref<HTMLInputElement | null>(null)
const editorSearchOpen = ref(false)
const editorSearchQuery = ref('')
const editorSearchCaseSensitive = ref(false)
const editorSearchIndex = ref(0)

// history
const history = ref<model.SyncRecord[]>([])
const historyLoading = ref(false)

const unsubscribers: Array<() => void> = []
const timers = new Set<number>()
let cwdSyncTimer: number | null = null
let cwdSyncBusy = false

const tooBigToSave = computed(() => editorBytes.value > SAVE_LIMIT)
const editorDirty = computed(() => editorText.value !== editorOriginal.value)
const editorSearchMatches = computed(() => {
  const query = editorSearchQuery.value
  if (!query) return []
  const source = editorSearchCaseSensitive.value ? editorText.value : editorText.value.toLocaleLowerCase()
  const needle = editorSearchCaseSensitive.value ? query : query.toLocaleLowerCase()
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
const editorSearchCount = computed(() => editorSearchMatches.value.length)
const editorSearchPosition = computed(() => editorSearchCount.value ? editorSearchIndex.value + 1 : 0)
// 字节数只用于展示；每次按键把整篇（最大 2MB）重新编码太贵，防抖后算一次。
const editorDraftBytes = ref(0)
let editorBytesTimer: number | null = null
watch(
  editorText,
  (text) => {
    if (editorBytesTimer !== null) window.clearTimeout(editorBytesTimer)
    editorBytesTimer = window.setTimeout(() => {
      editorBytesTimer = null
      editorDraftBytes.value = new TextEncoder().encode(text).length
    }, 250)
  },
  { immediate: true },
)
const permissionValid = computed(() => /^[0-7]{3,4}$/.test(permissionValue.value.trim()))
const permissionPreview = computed(() => {
  if (!permissionValid.value) return '请输入 3~4 位八进制权限'
  return permissionValue.value
    .trim()
    .slice(-3)
    .split('')
    .map((digit) => {
      const value = Number(digit)
      return `${value & 4 ? 'r' : '-'}${value & 2 ? 'w' : '-'}${value & 1 ? 'x' : '-'}`
    })
    .join('')
})
const detailedTransfers = computed(() => [...transfers.value].reverse().filter((row) => transferFilter.value === 'all' || row.direction === transferFilter.value))
const latestTransfer = computed<TransferRow | null>(() => detailedTransfers.value[0] ?? null)
const downloadCount = computed(() => transfers.value.filter((row) => row.direction === 'download').length)
const uploadCount = computed(() => transfers.value.filter((row) => row.direction === 'upload').length)
const copyCount = computed(() => transfers.value.filter((row) => row.direction === 'copy').length)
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
const hasFinishedTransfers = computed(() => transfers.value.some((row) => row.done || !!row.error))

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

// ---------- formatting ----------

function formatBytes(n: number): string {
  const v = Number(n)
  if (!Number.isFinite(v) || v < 0) return '-'
  if (v < 1024) return `${Math.round(v)} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = v / 1024
  let i = 0
  while (value >= 1024 && i < units.length - 1) {
    value /= 1024
    i++
  }
  const digits = value >= 100 ? 0 : 1
  return `${value.toFixed(digits)} ${units[i]}`
}

function entrySize(entry: model.SFTPEntry): string {
  return entry.dir ? '—' : formatBytes(entry.size)
}

function entryType(entry: model.SFTPEntry): string {
  if (entry.symlink) return entry.dir ? '链接 → 目录' : '链接'
  if (entry.dir) return '目录'
  const dot = entry.name.lastIndexOf('.')
  if (dot <= 0 || dot === entry.name.length - 1) return '文件'
  return `${entry.name.slice(dot + 1).toLowerCase()} 文件`
}

function fileVisual(entry: model.SFTPEntry): FileVisual {
  if (entry.dir) return FILE_VISUALS.folder
  if (entry.symlink) return FILE_VISUALS.link

  const lower = entry.name.trim().toLowerCase()
  const dot = lower.lastIndexOf('.')
  const extension = dot >= 0 && dot < lower.length - 1 ? lower.slice(dot + 1) : ''

  if (archiveType(lower) || ARCHIVE_EXTENSIONS.has(extension)) return FILE_VISUALS.archive
  if (SPREADSHEET_EXTENSIONS.has(extension)) return FILE_VISUALS.spreadsheet
  if (extension === 'pdf') return FILE_VISUALS.pdf
  if (DOCUMENT_EXTENSIONS.has(extension) || ['license', 'readme', 'changelog'].includes(lower)) return FILE_VISUALS.document
  if (PRESENTATION_EXTENSIONS.has(extension)) return FILE_VISUALS.presentation
  if (IMAGE_EXTENSIONS.has(extension)) return FILE_VISUALS.image
  if (VIDEO_EXTENSIONS.has(extension)) return FILE_VISUALS.media
  if (AUDIO_EXTENSIONS.has(extension)) return AUDIO_FILE_VISUAL
  if (SCRIPT_EXTENSIONS.has(extension)) return SCRIPT_FILE_VISUAL
  if (CODE_EXTENSIONS.has(extension)) return FILE_VISUALS.code
  if (CONFIG_NAMES.has(lower) || ['cfg', 'conf', 'config', 'env', 'ini'].includes(extension)) return FILE_VISUALS.config
  if (DATA_EXTENSIONS.has(extension)) return FILE_VISUALS.data
  if (DATABASE_EXTENSIONS.has(extension)) return DATABASE_FILE_VISUAL
  if (PACKAGE_EXTENSIONS.has(extension)) return FILE_VISUALS.package
  if (KEY_EXTENSIONS.has(extension)) return FILE_VISUALS.key
  if (FONT_EXTENSIONS.has(extension)) return FONT_FILE_VISUAL
  if (['log', 'out', 'trace'].includes(extension)) return FILE_VISUALS.document
  return FILE_VISUALS.generic
}

function archiveType(name: string): ArchiveType | null {
  const lower = (name ?? '').trim().toLowerCase()
  return ARCHIVE_TYPES.find((type) => lower.length > type.suffix.length && lower.endsWith(type.suffix)) ?? null
}

function archiveStem(name: string, type: ArchiveType): string {
  const stem = name.slice(0, Math.max(0, name.length - type.suffix.length)).trim()
  return stem || '解压内容'
}

function ownerMode(mode: string): string {
  const text = (mode ?? '').trim()
  if (text.length < 10) return text || '-'
  return text.slice(1, 10)
}

function octalFromMode(mode: string): string {
  const text = (mode ?? '').trim()
  if (text.length < 10) return ''
  const triples = [text.slice(1, 4), text.slice(4, 7), text.slice(7, 10)]
  let out = ''
  for (const triple of triples) {
    if (!/^[rwxsStT-]{3}$/.test(triple)) return ''
    let value = 0
    if (triple[0] === 'r') value += 4
    if (triple[1] === 'w') value += 2
    if (/[xs]/.test(triple[2])) value += 1
    if (/[sS]/.test(triple[2])) value += 4
    if (/[tT]/.test(triple[2])) value += 4
    out += String(value & 7)
  }
  return out
}

function splitPath(p: string): Array<{ label: string; path: string }> {
  const text = (p ?? '').trim()
  if (!text || text === '/') return []
  const parts = text.split('/').filter((s) => s.length > 0)
  const out: Array<{ label: string; path: string }> = []
  let acc = ''
  for (const part of parts) {
    acc += `/${part}`
    out.push({ label: part, path: acc })
  }
  return out
}

// ---------- remote path helpers (POSIX) ----------

function normalize(dir: string): string {
  const text = (dir ?? '').trim()
  if (!text) return ''
  const absolute = text.startsWith('/')
  const out: string[] = []
  for (const part of text.split('/')) {
    if (part === '' || part === '.') continue
    if (part === '..') {
      if (out.length > 0 && out[out.length - 1] !== '..') out.pop()
      else if (!absolute) out.push('..')
      continue
    }
    out.push(part)
  }
  const joined = out.join('/')
  if (absolute) return joined ? `/${joined}` : '/'
  return joined
}

function joinPath(dir: string, name: string): string {
  const d = (dir ?? '').trim()
  const n = (name ?? '').trim()
  if (!d) return n
  if (!n) return d
  return normalize(`${d.replace(/\/+$/, '')}/${n}`)
}

function parentOf(dir: string): string {
  return normalize(joinPath(dir, '..')) || '/'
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
  if (target !== basePath.value && inlineKind.value && !inlineBusy.value) closeInline()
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

function submitPath() {
  void manualGoTo(pathDraft.value)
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
  else void openEditor(row)
}

function contextDownload() {
  closeContextMenu()
  askDownload()
}

async function openRemoteCopyDialog() {
  closeContextMenu()
  const source = remoteCopySource.value
  if (!source || !needSession()) return
  remoteCopyError.value = ''
  remoteCopyDestinationDir.value = ''
  remoteCopyOverwrite.value = false
  try {
    const sessions = await Sessions()
    remoteCopySessions.value = (sessions ?? []).filter((item) => item.id !== props.sessionId)
    remoteCopyDestinationSession.value = remoteCopySessions.value[0]?.id ?? ''
    if (remoteCopyDestinationSession.value) {
      try { remoteCopyDestinationDir.value = await SftpHome(remoteCopyDestinationSession.value) } catch { remoteCopyDestinationDir.value = '.' }
    }
    remoteCopyOpen.value = true
  } catch (e) {
    fail(e, '读取目标服务器')
  }
}

function closeRemoteCopyDialog() {
  if (remoteCopyBusy.value) return
  remoteCopyOpen.value = false
  remoteCopyError.value = ''
}

async function changeRemoteCopyDestination(id: string) {
  remoteCopyDestinationSession.value = id
  if (!id) return
  try { remoteCopyDestinationDir.value = await SftpHome(id) } catch { remoteCopyDestinationDir.value = '.' }
}

async function submitRemoteCopy() {
  const source = remoteCopySource.value
  if (!source || !remoteCopyDestinationSession.value || remoteCopyBusy.value) return
  const targetDir = remoteCopyDestinationDir.value.trim() || '.'
  remoteCopyBusy.value = true
  remoteCopyError.value = ''
  try {
    await SftpCopyRemote(props.sessionId, remoteCopyDestinationSession.value, source.entry.path, targetDir, remoteCopyOverwrite.value)
    remoteCopyOpen.value = false
  } catch (e) {
    remoteCopyError.value = errorText(e)
  } finally {
    remoteCopyBusy.value = false
  }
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
  permissionPath.value = row.entry.path
  permissionName.value = row.entry.name
  permissionValue.value = octalFromMode(row.entry.mode) || '644'
  permissionError.value = ''
  permissionOpen.value = true
}

function closePermissionDialog() {
  if (permissionBusy.value) return
  permissionOpen.value = false
  permissionError.value = ''
}

function permissionChecked(scope: number, bit: PermissionBit): boolean {
  if (!permissionValid.value) return false
  const digit = Number(permissionValue.value.trim().slice(-3)[scope] ?? 0)
  return (digit & bit) !== 0
}

function setPermission(scope: number, bit: PermissionBit, event: Event) {
  const checked = (event.target as HTMLInputElement).checked
  const current = permissionValid.value ? permissionValue.value.trim() : '000'
  const prefix = current.length === 4 ? current[0] : ''
  const digits = current.slice(-3).split('').map(Number)
  const value = digits[scope] ?? 0
  digits[scope] = checked ? value | bit : value & ~bit
  permissionValue.value = `${prefix}${digits.join('')}`
  permissionError.value = ''
}

function usePermissionPreset(value: string) {
  permissionValue.value = value
  permissionError.value = ''
}

async function submitPermission() {
  const value = permissionValue.value.trim()
  if (!permissionValid.value) {
    permissionError.value = '请输入 3~4 位八进制权限，例如 644 或 0755。'
    return
  }
  if (!needSession() || permissionBusy.value) return
  permissionBusy.value = true
  permissionError.value = ''
  try {
    await SftpChmod(props.sessionId, permissionPath.value, value)
    permissionOpen.value = false
    emit('notice', `“${permissionName.value}”权限已修改为 ${value}`)
    await refresh()
  } catch (e) {
    permissionError.value = errorText(e)
    fail(e, '修改权限')
  } finally {
    permissionBusy.value = false
  }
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

function percent(row: TransferRow): number {
  if (row.total <= 0) return row.done ? 100 : 0
  const value = Math.min(100, Math.max(0, (row.current / row.total) * 100))
  return row.done && !row.error ? 100 : value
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

function transferLabel(row: TransferRow): string {
  if (row.error) return row.error.includes('传输已取消') ? '已取消' : '失败'
  if (!row.done) return row.direction === 'copy' ? '复制中' : '进行中'
  return '完成'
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

defineExpose({
  currentPath: () => basePath.value,
  uploadPaths,
  openEditorSearch: () => {
    if (!editorOpen.value) return false
    openEditorSearch()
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
  const text =
    targets.length === 1
      ? `确认删除远端${targets[0]?.entry.dir ? '目录' : '文件'}“${targets[0]?.entry.name}”？此操作不可撤销。`
      : `确认删除选中的 ${targets.length} 项（其中 ${dirs} 个目录）？此操作不可撤销。`
  confirmBox.value = {
    text: `${text}${dirs > 0 ? '\n目录将被递归删除（含全部子目录与文件）。' : ''}`,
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

// ---------- text editor ----------

function openEditor(row: Row) {
  if (!needSession()) return
  if (row.entry.dir) {
    fail('目录无法用文本编辑器打开', '编辑')
    return
  }
  editorPath.value = row.entry.path
  editorText.value = ''
  editorOriginal.value = ''
  editorBytes.value = 0
  editorLoadFailed.value = false
  editorSearchOpen.value = false
  editorSearchQuery.value = ''
  editorSearchIndex.value = 0
  editorOpen.value = true
  void loadEditorContent()
}

function editorVisualLineAt(index: number, textarea: HTMLTextAreaElement): number {
  const style = getComputedStyle(textarea)
  const lineHeight = Number.parseFloat(style.lineHeight) || Number.parseFloat(style.fontSize) * 1.55 || 18
  const padding = (Number.parseFloat(style.paddingLeft) || 0) + (Number.parseFloat(style.paddingRight) || 0)
  const width = Math.max(1, textarea.clientWidth - padding)
  const canvas = document.createElement('canvas')
  const context = canvas.getContext('2d')
  if (!context) return Math.floor(editorText.value.slice(0, index).split('\n').length - 1)
  context.font = style.font || `${style.fontSize} ${style.fontFamily}`

  const before = editorText.value.slice(0, index).split('\n')
  let visualLine = 0
  for (const line of before) {
    visualLine += Math.max(1, Math.ceil(context.measureText(line).width / width))
  }
  return Math.max(0, visualLine - 1)
}

function scrollEditorSearchMatch(match: { start: number; end: number }) {
  const textarea = editorTextarea.value
  if (!textarea) return
  const style = getComputedStyle(textarea)
  const lineHeight = Number.parseFloat(style.lineHeight) || Number.parseFloat(style.fontSize) * 1.55 || 18
  const visualLine = editorVisualLineAt(match.start, textarea)
  const target = visualLine * lineHeight - textarea.clientHeight * 0.38
  const maxScroll = Math.max(0, textarea.scrollHeight - textarea.clientHeight)
  textarea.scrollTop = Math.min(maxScroll, Math.max(0, target))
}

function selectEditorSearchMatch(focus = false) {
  const match = editorSearchMatches.value[editorSearchIndex.value]
  if (!match || !editorTextarea.value) return
  if (focus) editorTextarea.value.focus()
  editorTextarea.value.setSelectionRange(match.start, match.end)
  scrollEditorSearchMatch(match)
}

function openEditorSearch() {
  editorSearchOpen.value = true
  void nextTick(() => {
    editorSearchInput.value?.focus()
    editorSearchInput.value?.select()
    selectEditorSearchMatch()
  })
}

function closeEditorSearch() {
  editorSearchOpen.value = false
  editorSearchQuery.value = ''
  editorSearchIndex.value = 0
  void nextTick(() => editorTextarea.value?.focus())
}

function moveEditorSearch(direction: 1 | -1) {
  const count = editorSearchCount.value
  if (!count) return
  editorSearchIndex.value = (editorSearchIndex.value + direction + count) % count
  void nextTick(() => selectEditorSearchMatch(true))
}

function refreshEditorSearch() {
  const count = editorSearchCount.value
  editorSearchIndex.value = count ? Math.min(editorSearchIndex.value, count - 1) : 0
  void nextTick(selectEditorSearchMatch)
}

function onEditorKeydown(event: KeyboardEvent) {
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'f') {
    event.preventDefault()
    openEditorSearch()
    return
  }
  if (event.key === 'Escape' && editorSearchOpen.value) {
    event.preventDefault()
    closeEditorSearch()
  }
}

function onEditorSearchKeydown(event: KeyboardEvent) {
  if (event.key === 'Enter') {
    event.preventDefault()
    moveEditorSearch(event.shiftKey ? -1 : 1)
  } else if (event.key === 'Escape') {
    event.preventDefault()
    closeEditorSearch()
  }
}

watch([editorSearchQuery, editorSearchCaseSensitive], refreshEditorSearch)

async function loadEditorContent() {
  if (!editorPath.value || editorLoading.value) return
  const name = editorPath.value.split('/').pop() || editorPath.value
  editorLoading.value = true
  editorLoadFailed.value = false
  editorNotice.value = { kind: 'loading', text: `正在读取 ${name}…` }
  try {
    const text = await SftpReadFile(props.sessionId, editorPath.value, READ_LIMIT)
    editorText.value = text ?? ''
    editorOriginal.value = editorText.value
    editorBytes.value = new TextEncoder().encode(editorText.value).length
    editorNotice.value = { kind: 'success', text: `已加载 · ${formatBytes(editorBytes.value)}` }
  } catch (e) {
    editorLoadFailed.value = true
    editorNotice.value = { kind: 'error', text: `读取失败：${errorText(e)}` }
    fail(e, `读取 ${name}`)
  } finally {
    editorLoading.value = false
  }
}

async function saveEditor() {
  if (!needSession()) return
  if (tooBigToSave.value) {
    const text = `文件超过 1 MB（${formatBytes(editorBytes.value)}），已禁止保存以免破坏内容`
    editorNotice.value = { kind: 'error', text }
    fail(text, '保存')
    return
  }
  editorSaving.value = true
  editorNotice.value = { kind: 'loading', text: '正在保存到远程主机…' }
  try {
    await SftpWriteFile(props.sessionId, editorPath.value, editorText.value)
    editorOriginal.value = editorText.value
    editorBytes.value = new TextEncoder().encode(editorText.value).length
    editorNotice.value = { kind: 'success', text: `保存成功 · ${formatBytes(editorBytes.value)}` }
    emit('notice', `“${editorPath.value.split('/').pop() ?? editorPath.value}”已保存`)
  } catch (e) {
    editorNotice.value = { kind: 'error', text: `保存失败：${errorText(e)}` }
    fail(e, '保存')
  } finally {
    editorSaving.value = false
  }
}

function requestCloseEditor() {
  if (editorSaving.value) return
  if (editorDirty.value) {
    confirmBox.value = {
      text: `“${editorPath.value.split('/').pop() ?? ''}”有未保存的修改，确认放弃并关闭？`,
      action: () => {
        editorOpen.value = false
      },
    }
    return
  }
  editorOpen.value = false
  editorNotice.value = null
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
    text: '确认清空全部传输历史？记录不可恢复。',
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
  return rec.direction === 'download' ? '↓ 下载' : '↑ 上传'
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
  if ((event.metaKey || event.ctrlKey) && !event.altKey && event.key.toLowerCase() === 'f' && editorOpen.value) {
    event.preventDefault()
    event.stopPropagation()
    openEditorSearch()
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
    if (confirmBox.value) {
      closeConfirm()
      return
    }
    if (permissionOpen.value) {
      closePermissionDialog()
      return
    }
    if (editorOpen.value) {
      requestCloseEditor()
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
  if (editorBytesTimer !== null) window.clearTimeout(editorBytesTimer)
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
      <button class="mini icon-only" title="关闭文件面板" aria-label="关闭文件面板" @click="emit('close')"><X :size="14" /></button>
    </div>

    <!-- path bar -->
    <div class="bar">
      <button class="nav-button" title="后退" aria-label="后退" :disabled="pathBusy || pathHistoryIndex <= 0" @click="navigateHistory(-1)"><ArrowLeft :size="15" /></button>
      <button class="nav-button" title="前进" aria-label="前进" :disabled="pathBusy || pathHistoryIndex >= pathHistory.length - 1" @click="navigateHistory(1)"><ArrowRight :size="15" /></button>
      <button class="nav-button" title="上级目录" @click="goUp"><ArrowUp :size="15" /></button>
      <button class="nav-button" title="远端主目录" @click="goHome(true)"><House :size="15" /></button>
      <input
        v-model="pathDraft"
        class="path-input"
        spellcheck="false"
        aria-label="远端路径"
        placeholder="远端路径，回车跳转"
        @keydown.enter.prevent="submitPath"
      />
      <button class="nav-button" title="刷新 (F5)" aria-label="刷新目录" :disabled="pathBusy" @click="triggerRefreshWithRipple"><RefreshCw :size="15" :class="{ spin: pathBusy }" /></button>
    </div>

    <div class="path-meta">
      <div class="crumbs" aria-label="目录层级">
        <button class="crumb" title="根目录" @click="manualGoTo('/')">/</button>
        <template v-for="seg in pathSegments" :key="seg.path">
          <span class="crumb-sep">›</span>
          <button class="crumb" :title="seg.path" @click="manualGoTo(seg.path)">{{ seg.label }}</button>
        </template>
      </div>
      <button class="sync-toggle" :class="{ active: syncWithTerminal }" :aria-pressed="syncWithTerminal" title="路径联动：终端 cd 时同步切换文件目录" @click="toggleSyncWithTerminal">
        <Link :size="13" /><span>路径联动</span>
      </button>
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

      <div class="table file-table" :class="{ 'grid-view': fileView === 'grid' }">
        <div class="thead">
          <span class="col-check"><input type="checkbox" :checked="allChecked" :indeterminate="checked.length > 0 && !allChecked" aria-label="全选当前目录" @change="toggleAllChecks" /></span>
          <span>名称</span>
          <span>类型</span>
          <span class="col-num">大小</span>
          <span>权限</span>
          <span>修改时间</span>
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
            <span class="col-name" draggable="true" @dragstart.stop="dragRemotePath(row, $event)" :title="row.entry.linkTarget ? `${row.entry.path} → ${row.entry.linkTarget}` : row.entry.path">
              <span :class="['ico', `ico-${fileVisual(row.entry).tone}`]" aria-hidden="true">
                <component :is="fileVisual(row.entry).icon" :size="18" />
              </span>
              <span class="name-text">{{ row.entry.name }}</span>
            </span>
            <span class="dim" :title="entryType(row.entry)">{{ entryType(row.entry) }}</span>
            <span class="col-num dim">{{ entrySize(row.entry) }}</span>
            <span class="dim mono" :title="row.entry.mode">{{ ownerMode(row.entry.mode) }}</span>
            <span class="dim" :title="row.entry.modTime">{{ row.entry.modTime }}</span>
          </div>
          <p v-if="visibleRows.length === 0" class="empty">
            {{ pathBusy ? '正在读取目录…' : rows.length > 0 ? '当前已隐藏点文件，点上方眼睛图标可显示。' : '此目录为空，或尚未选择远端路径。' }}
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
          <FilePenLine v-else :size="14" />
          {{ contextMenu.row.entry.dir ? '打开目录' : '在线编辑' }}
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

    <div v-if="remoteCopyOpen" class="overlay">
      <form class="card remote-copy-dialog" role="dialog" aria-modal="true" aria-labelledby="remote-copy-title" @submit.prevent="submitRemoteCopy">
        <header class="remote-copy-head">
          <span class="remote-copy-icon"><ArrowRight :size="17" /></span>
          <span><strong id="remote-copy-title">复制到服务器</strong><small>通过本地安全中转，不在源服务器执行 scp</small></span>
          <button class="mini icon-only" type="button" title="关闭" aria-label="关闭" :disabled="remoteCopyBusy" @click="closeRemoteCopyDialog"><X :size="14" /></button>
        </header>
        <div class="remote-copy-body">
          <label class="field-label">源文件</label>
          <div class="remote-copy-source" :title="remoteCopySource?.entry.path">{{ remoteCopySource?.entry.path }}</div>
          <label class="field-label" for="remote-copy-session">目标服务器</label>
          <select id="remote-copy-session" class="text-input" :value="remoteCopyDestinationSession" :disabled="remoteCopyBusy || remoteCopySessions.length === 0" @change="changeRemoteCopyDestination(($event.target as HTMLSelectElement).value)">
            <option value="" disabled>{{ remoteCopySessions.length ? '选择已打开的服务器' : '没有其他已打开的服务器' }}</option>
            <option v-for="item in remoteCopySessions" :key="item.id" :value="item.id">{{ item.title || item.host }} · {{ item.host }}</option>
          </select>
          <label class="field-label" for="remote-copy-dir">目标目录</label>
          <input id="remote-copy-dir" v-model="remoteCopyDestinationDir" class="text-input" placeholder="/var/backup" :disabled="remoteCopyBusy || !remoteCopyDestinationSession" />
          <label class="check-row"><input v-model="remoteCopyOverwrite" type="checkbox" :disabled="remoteCopyBusy || !remoteCopyDestinationSession" /><span>覆盖同名文件</span></label>
          <p v-if="remoteCopySessions.length === 0" class="dialog-error">请先打开另一个 SSH 服务器会话。</p>
          <p v-if="remoteCopyError" class="dialog-error" role="alert">{{ remoteCopyError }}</p>
        </div>
        <footer class="card-actions">
          <button class="btn ghost" type="button" :disabled="remoteCopyBusy" @click="closeRemoteCopyDialog">取消</button>
          <button class="btn primary" type="submit" :disabled="remoteCopyBusy || !remoteCopyDestinationSession || !remoteCopySource">
            <LoaderCircle v-if="remoteCopyBusy" class="spin" :size="13" /><ArrowRight v-else :size="13" /><span>{{ remoteCopyBusy ? '正在复制…' : '开始复制' }}</span>
          </button>
        </footer>
      </form>
    </div>
    </Teleport>

    <!-- Floating transfer window: it stays visible without consuming the
         SFTP layout height, so the file-panel edge toggle remains clickable. -->
    <div class="transfers" :class="{ open: transfers.length > 0 || summary !== null }">
      <div class="transfers-head">
        <button class="transfer-open" :class="{ active: transferFilter === 'all' }" :aria-pressed="transferFilter === 'all'" @click="transferFilter = 'all'">
          <span>传输</span><span class="transfer-count">{{ transfers.length }}</span>
        </button>
        <button class="transfer-open" :class="{ active: transferFilter === 'download' }" :aria-pressed="transferFilter === 'download'" @click="transferFilter = 'download'">下载<span class="transfer-count">{{ downloadCount }}</span></button>
        <button class="transfer-open" :class="{ active: transferFilter === 'upload' }" :aria-pressed="transferFilter === 'upload'" @click="transferFilter = 'upload'">上传<span class="transfer-count">{{ uploadCount }}</span></button>
        <button class="transfer-open" :class="{ active: transferFilter === 'copy' }" :aria-pressed="transferFilter === 'copy'" @click="transferFilter = 'copy'">复制<span class="transfer-count">{{ copyCount }}</span></button>
        <span class="tabs-spacer"></span>
        <span v-if="transferStats.running > 0" class="transfer-running">{{ transferStats.running }} 项进行中</span>
        <button class="mini icon-only" title="打开传输详情" aria-label="打开传输详情" @click="openTransferDetails"><Maximize2 :size="13" /></button>
      </div>
      <div v-if="latestTransfer" class="transfer-compact" :class="{ bad: !!latestTransfer.error }">
        <button class="transfer-preview" title="查看传输详情" @click="openTransferDetails">
          <span class="transfer-file-icon"><File :size="20" /></span>
          <span class="t-name" :title="latestTransfer.name">{{ latestTransfer.name }}</span>
          <span class="transfer-progress">
            <span class="t-bar" role="progressbar" :aria-valuenow="Math.round(percent(latestTransfer))" aria-valuemin="0" aria-valuemax="100" :aria-label="`${latestTransfer.name} 传输进度`"><span class="t-fill" :style="{ width: `${percent(latestTransfer)}%` }"></span></span>
            <span class="t-size">{{ formatBytes(latestTransfer.current) }} / {{ formatBytes(latestTransfer.total) }}</span>
          </span>
          <span class="t-state" :title="latestTransfer.error" :class="{ bad: !!latestTransfer.error, ok: latestTransfer.done && !latestTransfer.error }">
            <CircleAlert v-if="latestTransfer.error" :size="16" />
            <CircleCheck v-else-if="latestTransfer.done" :size="16" />
            <LoaderCircle v-else class="spin" :size="15" />
            <span>{{ latestTransfer.done ? transferLabel(latestTransfer) : `${Math.round(percent(latestTransfer))}%` }}</span>
          </span>
        </button>
        <button v-if="latestTransfer.direction === 'download' && latestTransfer.done && !latestTransfer.error" class="mini icon-only" title="打开下载文件" aria-label="打开下载文件" @click="openDownloadedTransfer(latestTransfer)"><FolderOpen :size="15" /></button>
        <button
          v-if="!latestTransfer.done && !latestTransfer.error"
          class="mini icon-only"
          :class="{ cancelling: latestTransfer.cancelling }"
          :title="latestTransfer.cancelling ? '正在取消…' : '取消传输'"
          aria-label="取消传输"
          :disabled="latestTransfer.cancelling"
          @click="cancelTransfer(latestTransfer)"
        ><LoaderCircle v-if="latestTransfer.cancelling" class="spin" :size="13" /><X v-else :size="13" /></button>
        <button v-else class="mini icon-only" title="移除已结束的传输记录" aria-label="移除传输记录" @click="dropTransfer(latestTransfer.key)"><X :size="13" /></button>
      </div>
      <div v-else class="transfer-empty">{{ transferFilter === 'all' ? '暂无传输任务，可拖入文件上传' : transferFilter === 'download' ? '暂无下载任务' : transferFilter === 'upload' ? '暂无上传任务' : '暂无跨服务器复制任务' }}</div>
    </div>

    <Teleport to="body">
    <div v-if="transferDetailsOpen" class="overlay">
      <section class="card transfer-center" role="dialog" aria-modal="true" aria-labelledby="transfer-center-title">
        <header class="transfer-center-head">
          <span>
            <strong id="transfer-center-title">传输详情</strong>
            <small>运行 {{ transferStats.running }} · 完成 {{ transferStats.completed }} · 失败 {{ transferStats.failed }}</small>
          </span>
          <button class="mini icon-only" title="关闭" aria-label="关闭传输详情" @click="closeTransferDetails"><X :size="14" /></button>
        </header>

        <div class="transfer-overall">
          <div>
            <span>总体进度</span>
            <strong>{{ formatBytes(transferStats.current) }} / {{ formatBytes(transferStats.total) }}</strong>
          </div>
          <span class="t-bar"><span class="t-fill" :style="{ width: `${transferStats.percent}%` }"></span></span>
        </div>

        <div class="transfer-detail-list">
          <article v-for="row in detailedTransfers" :key="row.key" class="transfer-detail-row" :class="{ bad: !!row.error }">
            <div class="transfer-detail-main">
              <span class="transfer-direction" :class="row.direction">{{ row.direction === 'download' ? '下载' : row.direction === 'copy' ? '复制' : '上传' }}</span>
              <strong :title="row.name">{{ row.name }}</strong>
              <span class="transfer-detail-size">{{ formatBytes(row.current) }} / {{ formatBytes(row.total) }}</span>
              <span class="transfer-detail-state" :class="{ bad: !!row.error, ok: row.done && !row.error }">{{ transferLabel(row) }}</span>
              <button
                v-if="!row.done && !row.error"
                class="mini icon-only"
                :class="{ cancelling: row.cancelling }"
                :title="row.cancelling ? '正在取消…' : '取消传输'"
                aria-label="取消传输"
                :disabled="row.cancelling"
                @click="cancelTransfer(row)"
              ><LoaderCircle v-if="row.cancelling" class="spin" :size="12" /><X v-else :size="12" /></button>
              <button v-else class="mini icon-only" title="移除记录" aria-label="移除传输记录" @click="dropTransfer(row.key)"><X :size="12" /></button>
            </div>
            <span class="t-bar"><span class="t-fill" :style="{ width: `${percent(row)}%` }"></span></span>
            <div class="transfer-paths">
              <span><b>来源</b><code :title="row.srcPath">{{ row.srcPath || '—' }}</code></span>
              <span><b>目标</b><code :title="row.dstPath">{{ row.dstPath || '—' }}</code></span>
            </div>
            <p v-if="row.error" class="transfer-detail-error">{{ row.error }}</p>
          </article>
          <p v-if="detailedTransfers.length === 0" class="empty">暂无传输任务。</p>
        </div>

        <footer class="transfer-center-foot">
          <span>完成记录会保留到手动清除</span>
          <button class="btn" :disabled="!hasFinishedTransfers" @click="clearTransfers">清除已完成</button>
          <button class="btn primary" @click="closeTransferDetails">关闭</button>
        </footer>
      </section>
    </div>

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
    <div v-if="confirmBox" class="overlay confirm-overlay">
      <div class="card">
        <div class="card-title">请确认</div>
        <p class="card-text">{{ confirmBox.text }}</p>
        <div class="card-actions">
          <button class="btn danger" @click="runConfirm">确认</button>
          <button class="btn ghost" @click="closeConfirm">取消</button>
        </div>
      </div>
    </div>

    <!-- ================= delete progress ================= -->
    <div v-if="deleteProgress" class="overlay">
      <section class="card operation-progress-dialog" role="dialog" aria-modal="true" aria-labelledby="delete-progress-title">
        <div class="operation-progress-heading">
          <span class="operation-progress-icon danger"><Trash2 :size="16" /></span>
          <span>
            <strong id="delete-progress-title">{{ deleteProgress.refreshing ? '正在刷新文件列表' : '正在删除' }}</strong>
            <small>
              {{ deleteProgress.refreshing
                ? `${deleteProgress.total} / ${deleteProgress.total} 个所选项目已处理`
                : `第 ${Math.min(deleteProgress.current + 1, deleteProgress.total)} / ${deleteProgress.total} 个所选项目` }}
            </small>
          </span>
        </div>
        <div class="activity-progress operation-progress-body" role="status" aria-live="polite">
          <div class="activity-progress-head">
            <span><LoaderCircle class="spin" :size="14" /><strong>{{ deleteProgress.refreshing ? '正在同步最新目录内容' : deleteProgress.name }}</strong></span>
            <small>
              {{ deleteProgress.itemTotal > 0
                ? `${deleteProgress.itemCurrent} / ${deleteProgress.itemTotal} 个条目`
                : deleteProgress.itemCurrent > 0
                  ? `已删除 ${deleteProgress.itemCurrent} 个条目`
                  : '正在统计目录内容' }}
              · {{ elapsedText(activityElapsed) }}
            </small>
          </div>
          <div class="activity-progress-track" aria-label="删除进行中">
            <span
              class="activity-progress-fill"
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

    <!-- ================= permission editor ================= -->
    <div v-if="permissionOpen" class="overlay">
      <form class="card permission-card" @submit.prevent="submitPermission">
        <div class="permission-heading">
          <span class="permission-icon"><Shield :size="16" /></span>
          <span>
            <strong>修改权限</strong>
            <small :title="permissionPath">{{ permissionName }}</small>
          </span>
        </div>

        <div class="permission-presets" aria-label="常用权限">
          <span>常用</span>
          <button v-for="preset in ['644', '755', '600', '700']" :key="preset" type="button" @click="usePermissionPreset(preset)">
            {{ preset }}
          </button>
        </div>

        <div class="permission-grid">
          <span></span>
          <strong>所有者</strong>
          <strong>用户组</strong>
          <strong>其他用户</strong>
          <template v-for="permission in PERMISSION_OPTIONS" :key="permission.bit">
            <span>{{ permission.label }}</span>
            <label v-for="scope in PERMISSION_SCOPES" :key="scope">
              <input
                type="checkbox"
                :checked="permissionChecked(scope, permission.bit)"
                :disabled="permissionBusy"
                @change="setPermission(scope, permission.bit, $event)"
              />
            </label>
          </template>
        </div>

        <div class="permission-value-row">
          <label>
            <span>八进制权限</span>
            <input
              v-model="permissionValue"
              class="permission-input"
              inputmode="numeric"
              maxlength="4"
              spellcheck="false"
              :disabled="permissionBusy"
              @input="permissionError = ''"
            />
          </label>
          <code :class="{ invalid: !permissionValid }">{{ permissionPreview }}</code>
        </div>

        <p v-if="permissionError" class="dialog-error" role="alert">{{ permissionError }}</p>
        <div class="card-actions">
          <button class="btn primary" type="submit" :disabled="permissionBusy || !permissionValid">
            {{ permissionBusy ? '应用中…' : '应用权限' }}
          </button>
          <button class="btn ghost" type="button" :disabled="permissionBusy" @click="closePermissionDialog">取消</button>
        </div>
      </form>
    </div>

    <!-- ================= text editor ================= -->
    <div v-if="editorOpen" class="overlay">
      <div class="card wide">
        <div class="card-title">
          编辑 {{ editorPath }}
          <span v-if="editorDirty" class="dirty">· 未保存</span>
        </div>
        <p v-if="tooBigToSave" class="card-warn">
          文件大小 {{ formatBytes(editorBytes) }}，超过 1 MB，不适合作为文本编辑（可能是二进制文件），保存已被禁用。
        </p>
        <div v-if="editorNotice" class="editor-notice" :class="editorNotice.kind" role="status" aria-live="polite">
          <LoaderCircle v-if="editorNotice.kind === 'loading'" class="spin" :size="14" />
          <CircleCheck v-else-if="editorNotice.kind === 'success'" :size="14" />
          <CircleAlert v-else :size="14" />
          <span>{{ editorNotice.text }}</span>
        </div>
        <div v-if="editorSearchOpen" class="editor-search" role="search">
          <Search :size="14" aria-hidden="true" />
          <input
            ref="editorSearchInput"
            v-model="editorSearchQuery"
            type="search"
            placeholder="搜索当前文件"
            aria-label="搜索当前文件"
            @keydown="onEditorSearchKeydown"
          />
          <span class="editor-search-count" :class="{ empty: editorSearchQuery && !editorSearchCount }">
            {{ editorSearchQuery ? `${editorSearchPosition}/${editorSearchCount}` : '输入关键词' }}
          </span>
          <button
            type="button"
            class="editor-search-option"
            :class="{ active: editorSearchCaseSensitive }"
            :aria-pressed="editorSearchCaseSensitive"
            title="区分大小写"
            @click="editorSearchCaseSensitive = !editorSearchCaseSensitive"
          >Aa</button>
          <button type="button" title="上一个（Shift+Enter）" aria-label="上一个匹配" @click="moveEditorSearch(-1)"><ChevronUp :size="15" /></button>
          <button type="button" title="下一个（Enter）" aria-label="下一个匹配" @click="moveEditorSearch(1)"><ChevronDown :size="15" /></button>
          <button type="button" title="关闭搜索（Esc）" aria-label="关闭搜索" @click="closeEditorSearch"><X :size="15" /></button>
        </div>
        <textarea
          ref="editorTextarea"
          v-model="editorText"
          class="editor"
          spellcheck="false"
          :disabled="editorLoading || editorLoadFailed"
          @keydown="onEditorKeydown"
        ></textarea>
        <div class="card-foot">
          <span class="hint">{{ formatBytes(editorDraftBytes) }}</span>
          <span class="tabs-spacer"></span>
          <button class="btn ghost" type="button" @click="editorSearchOpen ? closeEditorSearch() : openEditorSearch()">
            <Search :size="14" />搜索
          </button>
          <button v-if="editorLoadFailed" class="btn" :disabled="editorLoading" @click="loadEditorContent">重试</button>
          <button class="btn primary" :disabled="editorLoading || editorSaving || editorLoadFailed || tooBigToSave" @click="saveEditor">
            {{ editorSaving ? '保存中…' : '保存' }}
          </button>
          <button class="btn ghost" @click="requestCloseEditor">关闭</button>
        </div>
      </div>
    </div>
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
  gap: 6px;
  flex: 0 0 54px;
  padding: 10px 12px 6px;
}

.nav-button {
  width: 34px;
  height: 34px;
  display: grid;
  place-items: center;
  flex: 0 0 34px;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 7px;
  color: var(--muted-strong);
  cursor: pointer;
  transition: color 0.1s, border-color 0.1s, background 0.1s, box-shadow 0.1s;
}

.nav-button:disabled { opacity: 0.4; cursor: default; }
.path-input { height: 34px; font-family: var(--ui-font); }
.path-meta { display: flex; align-items: center; gap: 6px; padding: 0 12px 6px; flex: 0 0 28px; min-width: 0; border-bottom: 1px solid var(--border); }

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
.inline-input:focus,
.editor:focus {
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
  min-height: 48px;
  flex: 0 0 48px;
  overflow: hidden;
  padding: 6px 10px;
  border-bottom: 1px solid var(--border);
  background: transparent;
}

.tabs-droplet-track {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  height: 36px;
  border-radius: 13px;
}

.tab {
  flex: 0 0 auto;
  min-width: 0;
  max-width: none;
  background: transparent;
  height: 28px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  color: var(--muted);
  border-radius: 10px;
  padding: 0 14px;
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
  grid-template-columns: 20px minmax(90px, 1fr) 61px 58px 76px 112px;
  align-items: center;
  gap: 5px;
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
@container (max-width: 490px) {
  .file-table .thead, .file-table .trow { grid-template-columns: 20px minmax(90px, 1fr) 61px 58px 112px; }
  .file-table .thead > :nth-child(5), .file-table .trow > :nth-child(5) { display: none; }
}
@container (max-width: 390px) {
  .file-table .thead, .file-table .trow { grid-template-columns: 20px minmax(90px, 1fr) 61px 58px; }
  .file-table .thead > :nth-child(6), .file-table .trow > :nth-child(6) { display: none; }
  .sync-toggle span { display: none; }
}
.file-table.grid-view .thead { display: none; }
.file-table.grid-view .tbody { display: grid; grid-template-columns: repeat(auto-fill, minmax(120px, 1fr)); align-content: start; gap: 8px; padding: 8px; }
.file-table.grid-view .trow { position: relative; display: flex; flex-direction: column; justify-content: center; min-height: 118px; padding: 20px 8px 10px; gap: 8px; border: 1px solid var(--border); border-radius: 7px; }
.file-table.grid-view .trow > .col-check { position: absolute; top: 8px; left: 8px; }
.file-table.grid-view .col-name { flex-direction: column; width: 100%; }
.file-table.grid-view .name-text { width: 100%; text-align: center; }
.file-table.grid-view .ico, .file-table.grid-view .ico svg { width: 28px; height: 28px; }
.file-table.grid-view .trow > :nth-child(3), .file-table.grid-view .trow > :nth-child(5), .file-table.grid-view .trow > :nth-child(6) { display: none; }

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

.transfers {
  flex: 0 0 118px;
  min-height: 118px;
  padding: 8px 12px 12px;
  overflow: hidden;
  background: var(--chrome-bg);
  border-top: 1px solid var(--border);
}
.transfers-head {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 28px;
  margin-bottom: 8px;
}
.transfer-open {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 26px;
  padding: 0 8px;
  color: var(--muted);
  background: transparent;
  border: 0;
  border-radius: 6px;
  font-size: 10.5px;
  cursor: pointer;
}
.transfer-open.active { color: var(--accent); background: var(--accent-soft); }
.transfer-count { padding: 0 4px; font-variant-numeric: tabular-nums; border-radius: 4px; background: var(--accent-soft); font-size: 10px; }
.transfer-running { color: var(--accent); font-size: 10px; white-space: nowrap; }
.transfer-compact {
  display: flex;
  align-items: center;
  gap: 4px;
  height: 60px;
  padding: 7px 8px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--panel);
}
.transfer-compact.bad { border-color: var(--danger-border); }
.transfer-preview {
  flex: 1;
  min-width: 0;
  display: grid;
  grid-template-columns: 32px minmax(60px, 1fr) minmax(88px, 0.8fr) auto;
  gap: 8px;
  align-items: center;
  padding: 0;
  text-align: left;
  color: var(--text);
  background: transparent;
  border: 0;
  cursor: pointer;
}
.transfer-file-icon { height: 36px; display: grid; place-items: center; color: var(--accent); background: var(--accent-soft); border-radius: 6px; }
.t-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text); font-size: 11px; }
.transfer-progress { display: flex; flex-direction: column; gap: 5px; min-width: 0; }
.t-size { font-size: 10px; color: var(--muted); white-space: nowrap; font-variant-numeric: tabular-nums; }
.t-bar { display: block; height: 6px; border-radius: 4px; background: var(--panel-3); overflow: hidden; }
.t-fill { display: block; height: 100%; background: var(--accent); border-radius: inherit; transition: width 0.15s linear; }
.t-state { display: flex; align-items: center; gap: 5px; color: var(--muted); font-size: 10.5px; white-space: nowrap; }
.t-state.ok { color: var(--ok); }
.t-state.bad { color: var(--danger); }
.transfer-empty { height: 60px; display: grid; place-items: center; color: var(--muted); background: var(--panel); border: 1px dashed var(--border); border-radius: 8px; font-size: 11px; }
@container (max-width: 450px) {
  .transfer-preview { grid-template-columns: 26px minmax(60px, 1fr) 90px auto; gap: 6px; }
  .t-state > span, .transfer-running { display: none; }
  .transfer-file-icon { height: 32px; }
}
@container (max-width: 350px) {
  .transfer-preview { grid-template-columns: minmax(40px, 1fr) 88px auto; }
  .transfer-file-icon { display: none; }
  .transfers-head { gap: 3px; }
  .transfer-open { padding-inline: 5px; }
}
.transfer-center {
  width: min(820px, 94vw);
  height: min(640px, 84vh);
  min-height: 440px;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  padding: 0;
}

.transfer-center-head {
  flex: 0 0 58px;
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 0 18px;
  border-bottom: 1px solid var(--border);
}

.transfer-center-head > span:first-child {
  min-width: 0;
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 3px;
}

.transfer-center-head strong {
  color: var(--text);
  font-size: 14px;
  font-weight: 600;
}

.transfer-center-head small {
  color: var(--muted);
  font-size: 11px;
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

.transfer-detail-row:last-child {
  border-bottom: 0;
}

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

.transfer-direction.upload {
  color: var(--accent);
  background: var(--accent-soft);
}

.transfer-direction.download {
  color: var(--success-text);
  background: var(--success-bg);
}

.transfer-detail-size {
  color: var(--muted);
  font-family: Menlo, Monaco, monospace;
  font-size: 10.5px;
  text-align: right;
  white-space: nowrap;
}

.transfer-detail-state {
  color: var(--muted);
  font-size: 11px;
  text-align: right;
}

.transfer-detail-state.ok {
  color: var(--ok);
}

.transfer-detail-state.bad {
  color: var(--danger-text);
}

.transfer-paths {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}

.transfer-paths > span {
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 6px;
}

.transfer-paths b {
  flex: 0 0 auto;
  color: var(--muted);
  font-size: 10px;
  font-weight: 500;
}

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

.transfer-center-foot {
  flex: 0 0 54px;
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  padding: 0 18px;
  border-top: 1px solid var(--border);
}

.transfer-center-foot > span {
  flex: 1;
  color: var(--muted);
  font-size: 10.5px;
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
}

.card {
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 16px 18px;
  width: min(460px, 92vw);
  box-shadow: var(--shadow-popover);
}

.card.wide {
  width: min(880px, 94vw);
  height: min(640px, 86vh);
  min-height: 420px;
  display: flex;
  flex-direction: column;
  gap: 8px;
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

.remote-copy-dialog {
  width: min(500px, 92vw);
  padding: 0;
  overflow: hidden;
}

.remote-copy-head {
  display: flex;
  align-items: center;
  gap: 10px;
  min-height: 66px;
  padding: 0 18px;
  border-bottom: 1px solid var(--border);
}

.remote-copy-head > span:nth-child(2) {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.remote-copy-head strong { color: var(--text); font-size: 14px; }
.remote-copy-head small { color: var(--muted); font-size: 11px; }
.remote-copy-icon {
  width: 34px;
  height: 34px;
  display: grid;
  place-items: center;
  color: var(--accent);
  background: var(--accent-soft);
  border-radius: 7px;
}

.remote-copy-body {
  display: flex;
  flex-direction: column;
  gap: 7px;
  padding: 16px 18px 8px;
}

.field-label { color: var(--muted-strong); font-size: 11px; }
.remote-copy-source {
  min-height: 34px;
  padding: 8px 10px;
  overflow: hidden;
  color: var(--muted-strong);
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: 6px;
  font-family: Menlo, Monaco, monospace;
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.text-input {
  width: 100%;
  height: 34px;
  padding: 0 10px;
  color: var(--text);
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 6px;
  outline: none;
}
.text-input:focus { border-color: var(--accent); box-shadow: 0 0 0 2px var(--accent-soft); }
.check-row { display: flex; align-items: center; gap: 7px; margin-top: 5px; color: var(--muted-strong); font-size: 11px; }
.check-row input { accent-color: var(--accent); }
.remote-copy-dialog .card-actions { padding: 12px 18px 16px; }

.transfer-direction.copy {
  color: var(--accent);
  background: var(--accent-soft);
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

.permission-card {
  width: min(480px, 92vw);
  min-height: 350px;
  box-sizing: border-box;
}

.permission-heading {
  display: flex;
  align-items: center;
  gap: 10px;
  min-height: 42px;
  margin-bottom: 12px;
}

.permission-heading > span:last-child {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 3px;
}

.permission-heading strong {
  font-size: 14px;
}

.permission-heading small {
  max-width: 380px;
  overflow: hidden;
  color: var(--muted);
  font-size: 11px;
  font-weight: 400;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.permission-icon {
  display: grid;
  width: 32px;
  height: 32px;
  flex: 0 0 32px;
  place-items: center;
  color: var(--accent);
  background: var(--accent-soft);
  border-radius: 6px;
}

.permission-presets {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 10px;
  color: var(--muted);
  font-size: 11px;
}

.permission-presets button {
  height: 26px;
  padding: 0 9px;
  color: var(--text);
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: 5px;
  cursor: pointer;
  font-family: Menlo, Monaco, monospace;
}

.permission-presets button:hover,
.permission-presets button:focus-visible {
  color: var(--accent);
  border-color: var(--accent);
  outline: none;
}

.permission-grid {
  display: grid;
  grid-template-columns: 92px repeat(3, 1fr);
  align-items: center;
  overflow: hidden;
  margin-bottom: 12px;
  border: 1px solid var(--border);
  border-radius: 6px;
}

.permission-grid > * {
  display: grid;
  min-height: 38px;
  margin: 0;
  place-items: center;
  border-right: 1px solid var(--border);
  border-bottom: 1px solid var(--border);
}

.permission-grid > :nth-child(4n) {
  border-right: 0;
}

.permission-grid > :nth-last-child(-n + 4) {
  border-bottom: 0;
}

.permission-grid strong {
  color: var(--muted);
  background: var(--panel-2);
  font-size: 11px;
  font-weight: 500;
}

.permission-value-row {
  display: flex;
  align-items: flex-end;
  gap: 12px;
  min-height: 54px;
  margin-bottom: 8px;
}

.permission-value-row label {
  display: flex;
  flex-direction: column;
  gap: 5px;
  color: var(--muted);
  font-size: 11px;
}

.permission-input {
  width: 112px;
  height: 32px;
  box-sizing: border-box;
  padding: 0 9px;
  color: var(--text);
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 5px;
  outline: none;
  font-family: Menlo, Monaco, monospace;
}

.permission-input:focus {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft);
}

.permission-value-row code {
  display: flex;
  min-width: 132px;
  height: 32px;
  align-items: center;
  padding: 0 9px;
  color: var(--success-text);
  background: var(--success-bg);
  border: 1px solid var(--success-border);
  border-radius: 5px;
  font-size: 12px;
}

.permission-value-row code.invalid {
  color: var(--danger-text);
  background: var(--danger-bg);
  border-color: var(--danger-border);
  font-family: inherit;
  font-size: 10.5px;
}

.dialog-error {
  min-height: 18px;
  margin: 0 0 8px;
  color: var(--danger-text);
  font-size: 11px;
}

.card-title {
  font-size: 13px;
  font-weight: 600;
  margin-bottom: 6px;
  word-break: break-all;
}

.dirty {
  color: var(--muted);
  font-weight: 400;
}

.card-text {
  color: var(--muted);
  font-size: 12px;
  line-height: 1.7;
  white-space: pre-line;
  margin: 0 0 14px;
}

.card-warn {
  color: var(--danger-text);
  font-size: 11.5px;
  line-height: 1.6;
  margin: 0;
}

.editor-notice {
  display: flex;
  min-height: 32px;
  box-sizing: border-box;
  align-items: center;
  gap: 7px;
  padding: 6px 9px;
  color: var(--muted);
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: 6px;
  font-size: 11.5px;
}

.editor-notice.success {
  color: var(--success-text);
  background: var(--success-bg);
  border-color: var(--success-border);
}

.editor-notice.error {
  color: var(--danger-text);
  background: var(--danger-bg);
  border-color: var(--danger-border);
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

.spin {
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.card-actions,
.card-foot {
  display: flex;
  align-items: center;
  gap: 8px;
}

.card-actions {
  justify-content: flex-end;
}

.editor {
  flex: 1;
  width: 100%;
  min-height: 0;
  box-sizing: border-box;
  resize: none;
  background: var(--code-bg);
  color: var(--text);
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: 8px 10px;
  font-family: Menlo, Monaco, monospace;
  font-size: 12px;
  line-height: 1.55;
  outline: none;
}

/* Keep transfer feedback visible as a compact floating window. It overlays
   only the SFTP content area and never changes the panel's layout height. */
.transfers {
  display: none;
}
.transfers.open {
  position: absolute;
  right: 12px;
  bottom: 12px;
  z-index: 8;
  display: block;
  width: min(430px, calc(100% - 24px));
  min-height: 0;
  padding: 8px;
  overflow: hidden;
  background: var(--panel);
  border: 1px solid var(--border-strong);
  border-radius: 9px;
  box-shadow: var(--shadow-popover);
}
.transfers.open .transfers-head {
  margin-bottom: 6px;
}
.transfers.open .transfer-compact {
  height: 54px;
  padding: 6px;
}
.transfers.open .transfer-file-icon {
  height: 32px;
}
.transfers.open .transfer-empty {
  height: 34px;
}
@container (max-width: 520px) {
  .transfers.open {
    right: 8px;
    bottom: 8px;
    width: calc(100% - 16px);
  }
}
</style>
