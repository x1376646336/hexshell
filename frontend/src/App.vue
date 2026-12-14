<script lang="ts" setup>
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  ChevronDown,
  ChevronRight,
  CircleDot,
  Copy,
  Download,
  FileUp,
  Folder,
  FolderPlus,
  History,
  EllipsisVertical,
  PanelLeftClose,
  PanelLeftOpen,
  PanelRight,
  Pencil,
  Plus,
  RadioTower,
  Search,
  Settings as SettingsIcon,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  Star,
  Trash2,
  Upload,
  X,
  Zap,
  Moon,
  Sun,
  Terminal,
  LayoutDashboard,
} from 'lucide-vue-next'
import { model } from '../wailsjs/go/models'
import {
  Assets,
  AnswerAuthPrompt,
  BroadcastWrite,
  ClientLog,
  CloseSession,
  DeleteAsset,
  DismissExternalLaunch,
  DuplicateAsset,
  ExportAssets,
  Info,
  OpenExternalSession,
  OpenPath,
  OpenSession,
  PendingExternalLaunches,
  PickLocalFiles,
  QuickCmds,
  RecordHistory,
  RememberQuickParam,
  SelfTest,
  Sessions,
  Settings,
  SftpAsRoot,
  SftpUploadMany,
  SaveSettings,
  SetNativeShortcutsEnabled,
  StartTunnel,
  StartRecording,
  StopRecording,
  SudoActive,
} from '../wailsjs/go/main/App'
import {
  ClipboardSetText,
  EventsOn,
  OnFileDrop,
  OnFileDropOff,
  WindowSetDarkTheme,
  WindowSetBackgroundColour,
  WindowSetLightTheme,
  WindowSetSystemDefaultTheme,
} from '../wailsjs/runtime/runtime'
import WorkspaceHome from './components/WorkspaceHome.vue'
import LensIntro from './components/LensIntro.vue'
import ThinkingOrb from './components/ThinkingOrb.vue'
import type { TabContextDescriptor } from './components/SessionContextMenus.vue'
import hexShellLogo from './assets/images/hexshell-logo.png'
import { resolveViewportCenterOrigin, runThemeTransition, setupPointerEffects, triggerThemeCrossfade, warmupPondRipple } from './lib/motion'
import { builtInHighlightRules, resolveUiFontFamily, type ResolvedTheme } from './lib/highlightPresets'
import {
  applyParams,
  b64Encode,
  envLabel,
  ENV_COLORS,
  errorText,
  hasWailsRuntime,
  type CwdEvent,
  type AuthPromptEvent,
  type HighlightRuleLike,
  type HostKeyEvent,
  type RecordingEvent,
  type SessionClosedEvent,
  type TunnelStatusEvent,
} from './lib/api'

const AssetEditor = defineAsyncComponent(() => import('./components/AssetEditor.vue'))
const AuthPromptDialog = defineAsyncComponent(() => import('./components/AuthPromptDialog.vue'))
const BatchEditDialog = defineAsyncComponent(() => import('./components/BatchEditDialog.vue'))
const DeployJarDialog = defineAsyncComponent(() => import('./components/DeployJarDialog.vue'))
const ExternalLaunchDialog = defineAsyncComponent(() => import('./components/ExternalLaunchDialog.vue'))
const HistoryPopup = defineAsyncComponent(() => import('./components/HistoryPopup.vue'))
const ImportDialog = defineAsyncComponent(() => import('./components/ImportDialog.vue'))
const ParamDialog = defineAsyncComponent(() => import('./components/ParamDialog.vue'))
const QuickCmdDialog = defineAsyncComponent(() => import('./components/QuickCmdDialog.vue'))
const QuickCmdPopover = defineAsyncComponent(() => import('./components/QuickCmdPopover.vue'))
const RemoteStatsRail = defineAsyncComponent(() => import('./components/RemoteStatsRail.vue'))
const SessionContextMenus = defineAsyncComponent(() => import('./components/SessionContextMenus.vue'))
const SettingsDialog = defineAsyncComponent(() => import('./components/SettingsDialog.vue'))
const SftpPanel = defineAsyncComponent(() => import('./components/SftpPanel.vue'))
const TerminalPane = defineAsyncComponent(() => import('./components/TerminalPane.vue'))
const TunnelManager = defineAsyncComponent(() => import('./components/TunnelManager.vue'))
const WorkspaceActionModals = defineAsyncComponent(() => import('./components/WorkspaceActionModals.vue'))

type Toast = { id: number; kind: 'info' | 'error'; text: string }
type DeployTarget = { sessionId: string; host: string; dir: string; jar: string }
type Layout = 'single' | 'h' | 'v'
type Tab = {
  id: string
  assetId: string
  title: string
  host: string
  panes: string[]
  layout: Layout
  cwd: string
  recording: boolean
  recPath: string
  recStartedAt?: number
  sftpOpen: boolean
  connecting?: boolean
  connectError?: string
  external?: boolean
}

type OpeningPane = {
  assetId: string
}
type TabContextMenu = {
  tab: Tab
  paneId?: string
  x: number
  y: number
}
type ThemeMode = 'system' | 'light' | 'dark'

const systemThemeQuery = window.matchMedia('(prefers-color-scheme: dark)')

const assets = ref<model.Asset[]>([])
const runtimeUnavailable = ref(!hasWailsRuntime())
const assetsLoading = ref(false)
const openingAssetId = ref('')
const openingPanes = ref<Record<string, OpeningPane>>({})
const tabs = ref<Tab[]>([])
const activeTabId = ref('')
const focusedPane = ref('')
const selectedAsset = ref('')
const search = ref('')
const connectionSearchInput = ref<HTMLInputElement | null>(null)
const info = ref<model.AppInfo | null>(null)
const settings = ref<model.Settings>(model.Settings.createFrom({}))
const systemDark = ref(systemThemeQuery.matches)
const settingsLoaded = ref(!hasWailsRuntime())
const themeSaving = ref(false)
const toasts = ref<Toast[]>([])
const closedPanes = ref<Record<string, string>>({})

const editorOpen = ref(false)
const editing = ref<model.Asset | null>(null)
const batchMode = ref(false)
const batchOpen = ref(false)
const batchIds = ref<string[]>([])
const batchDeleteOpen = ref(false)
const batchDeleting = ref(false)
const batchDeleteError = ref('')
const importOpen = ref(false)
const settingsOpen = ref(false)
const authPrompts = ref<AuthPromptEvent[]>([])
const authPromptBusy = ref(false)
const authPromptError = ref('')
const externalLaunches = ref<model.ExternalLaunchRequest[]>([])
const externalLaunchBusy = ref(false)
const externalLaunchError = ref('')
const quickOpen = ref(false)
const quickStartNew = ref(false)
const historyOpen = ref(false)
const tunnelOpen = ref(false)
const paramCmd = ref<model.QuickCmd | null>(null)

const quickMenuOpen = ref(false)
const quickList = ref<model.QuickCmd[]>([])
const quickLoading = ref(false)
const quickError = ref('')
const quickButtonRef = ref<HTMLButtonElement | null>(null)
const tabContextMenu = ref<TabContextMenu | null>(null)
const sessionMenuOpen = ref(false)
const sessionMoreButtonRef = ref<HTMLButtonElement | null>(null)
const broadcastOpen = ref(false)
const broadcastTargets = ref<string[]>([])
const deployTarget = ref<DeployTarget | null>(null)
const batchCmdOpen = ref(false)
const batchTargetsNeedGuard = computed(() => {
  if (broadcastTargets.value.length > 1) return true
  return tabs.value.some(
    (tab) => tabEnvironment(tab) === 'prod' && tab.panes.some((pane) => broadcastTargets.value.includes(pane)),
  )
})
const confirming = ref('')
const closeConfirmTab = ref<Tab | null>(null)
const categoryOpen = ref(false)
const categoryError = ref('')
const categorySaving = ref(false)
const rootBusy = ref(false)
const sudoSessions = ref<Record<string, boolean>>({})
const statsCollapsed = ref(false)
const sidebarCollapsed = ref(false)
const sidebarUserToggled = ref(false)
const nowTick = ref(Date.now())
let recordClockTimer: number | null = null
const appShellRef = ref<HTMLElement | null>(null)
let stopPointerEffects: (() => void) | null = null
// The reason the last connection attempt failed. A toast disappears after a few
// seconds, which leaves the user staring at an unchanged screen with no clue.
const lastError = ref('')
// SFTP panel handle, used to route dropped files to the directory it shows.
const sftpRef = ref<any>(null)
const transferState = ref({ running: 0, total: 0, open: false })

function toggleTransferDialog() {
  const tab = activeTab.value
  if (!tab || pureTerm.value) return
  if (!tab.sftpOpen) {
    tab.sftpOpen = true
    void nextTick(() => {
      sftpRef.value?.openTransferDetails?.()
    })
    return
  }
  sftpRef.value?.toggleTransferDetails?.()
}
// Panel width is a user preference; it is persisted in settings.
const panelWidth = ref(420)
const panelResizing = ref(false)
// Bumped to remount the SFTP panel (and thus refetch) after a privilege change.
const rootKey = ref(0)

const themeMode = computed<ThemeMode>(() => {
  const mode = settings.value.theme
  return mode === 'light' || mode === 'dark' ? mode : 'system'
})
const resolvedTheme = computed<ResolvedTheme>(() =>
  themeMode.value === 'system' ? (systemDark.value ? 'dark' : 'light') : themeMode.value,
)

let nativeThemeSyncTimer: number | null = null

function syncNativeWindowTheme(mode: ThemeMode, resolved: ResolvedTheme) {
  if (!hasWailsRuntime()) return
  if (resolved === 'light') WindowSetBackgroundColour(220, 227, 236, 255)
  else WindowSetBackgroundColour(9, 11, 14, 255)
  if (mode === 'system') WindowSetSystemDefaultTheme()
  else if (mode === 'light') WindowSetLightTheme()
  else WindowSetDarkTheme()
}

watch(
  [themeMode, resolvedTheme],
  ([mode, resolved], oldVal) => {
    const inWaterTransition = document.documentElement.classList.contains('theme-view-transition')
    if (oldVal && oldVal[1] !== resolved && !inWaterTransition) {
      triggerThemeCrossfade(380)
    }
    document.documentElement.dataset.theme = resolved
    document.documentElement.dataset.themeMode = mode
    document.documentElement.style.colorScheme = resolved
    if (!hasWailsRuntime()) return
    if (nativeThemeSyncTimer !== null) {
      window.clearTimeout(nativeThemeSyncTimer)
      nativeThemeSyncTimer = null
    }
    if (inWaterTransition) {
      // Wait until the expanding water ripple approaches the top window chrome before switching native chrome.
      nativeThemeSyncTimer = window.setTimeout(() => {
        nativeThemeSyncTimer = null
        syncNativeWindowTheme(mode, resolved)
      }, 420)
    } else {
      syncNativeWindowTheme(mode, resolved)
    }
  },
  { immediate: true },
)

watch(
  () => [settings.value.uiFontFamily, settings.value.enableAnimations] as const,
  ([fontFamily, enableAnimations]) => {
    document.documentElement.style.setProperty('--ui-font', resolveUiFontFamily(fontFamily))
    document.documentElement.dataset.motion = enableAnimations === false ? 'reduced' : 'full'
  },
  { immediate: true },
)

const paneRefs = new Map<string, any>()
const eventOffs: Array<() => void> = []
let toastSeq = 0

const filteredAssets = computed(() => {
  const needle = search.value.trim().toLowerCase()
  if (!needle) return assets.value
  return assets.value.filter((a) =>
    `${a.name} ${a.user} ${a.host} ${a.note} ${a.category} ${envLabel(a.environment)}`.toLowerCase().includes(needle),
  )
})
const quickAssets = computed(() => {
  const source = filteredAssets.value
  return [...source]
    .sort((a, b) => (b.lastUsedAt || b.updatedAt || '').localeCompare(a.lastUsedAt || a.updatedAt || ''))
    .slice(0, 4)
})
const batchSelectedAssets = computed(() => {
  const selected = new Set(batchIds.value)
  return assets.value.filter((asset) => selected.has(asset.id))
})
const visibleBatchIds = computed(() => filteredAssets.value.map((asset) => asset.id))
const allVisibleBatchSelected = computed(
  () => visibleBatchIds.value.length > 0 && visibleBatchIds.value.every((id) => batchIds.value.includes(id)),
)

const quickCollapsed = ref(false)
const connectionsCollapsed = ref(false)
const collapsedGroups = ref<Record<string, boolean>>({})
const environmentOrder = ['prod', 'test', 'dev', 'auto', 'none']
const environmentTitles: Record<string, string> = {
  prod: '生产环境',
  test: '测试环境',
  dev: '开发环境',
  auto: '自动识别',
  none: '未分类',
}
const assetGroups = computed(() => {
  const custom = (settings.value.categories ?? []).map((title) => ({
    key: `category:${title}`,
    title,
    custom: true,
    assets: filteredAssets.value.filter((asset) => asset.category === title),
  }))
  const automatic = environmentOrder
    .map((environment) => ({
      key: `environment:${environment}`,
      title: environmentTitles[environment],
      custom: false,
      assets: filteredAssets.value.filter(
        (asset) => !asset.category && (asset.environment || 'none') === environment,
      ),
    }))
    .filter((group) => group.assets.length > 0)
  return [...custom, ...automatic]
})
watch(
  assetGroups,
  (groups) => {
    const next = { ...collapsedGroups.value }
    let changed = false
    for (const group of groups) {
      if (!(group.key in next)) {
        next[group.key] = true
        changed = true
      }
    }
    if (changed) collapsedGroups.value = next
  },
  { immediate: true },
)
function toggleAllAssetGroups() {
  connectionsCollapsed.value = !connectionsCollapsed.value
}

function toggleAssetGroup(key: string) {
  collapsedGroups.value = {
    ...collapsedGroups.value,
    [key]: !collapsedGroups.value[key],
  }
}

async function createCategory(rawName: string) {
  if (categorySaving.value) return
  const name = rawName.trim()
  categoryError.value = ''
  if (!name) {
    categoryError.value = '请输入分类名称'
    return
  }
  if ((settings.value.categories ?? []).some((item) => item.toLowerCase() === name.toLowerCase())) {
    categoryError.value = '分类名称已存在'
    return
  }
  settings.value.categories = [...(settings.value.categories ?? []), name]
  categorySaving.value = true
  try {
    await SaveSettings(settings.value)
    categoryOpen.value = false
    connectionsCollapsed.value = false
    collapsedGroups.value = { ...collapsedGroups.value, [`category:${name}`]: true }
  } catch (e) {
    settings.value.categories = settings.value.categories.filter((item) => item !== name)
    categoryError.value = errorText(e)
  } finally {
    categorySaving.value = false
  }
}

const activeTab = computed(() => tabs.value.find((t) => t.id === activeTabId.value) ?? null)
const activeAsset = computed(() => {
  const tab = activeTab.value
  return tab ? assets.value.find((a) => a.id === tab.assetId) ?? null : null
})
function tabAsset(tab: Tab): model.Asset | null {
  return assets.value.find((a) => a.id === tab.assetId) ?? null
}
function tabEnvironment(tab: Tab): string {
  return tabAsset(tab)?.environment || ''
}
function envBadgeShort(env?: string): string {
  if (env === 'prod') return 'PROD'
  if (env === 'test') return 'TEST'
  if (env === 'dev') return 'DEV'
  return ''
}
const activeEnvironment = computed(() => activeAsset.value?.environment || '')
const isRootSftpActive = computed(() => Boolean(focusedPane.value && sudoSessions.value[focusedPane.value]))
const hasActiveRecording = computed(() => tabs.value.some((tab) => tab.recording))

function recordingElapsed(tab: Tab): string {
  if (!tab.recording || !tab.recStartedAt) return ''
  const secs = Math.max(0, Math.floor((nowTick.value - tab.recStartedAt) / 1000))
  const mm = String(Math.floor(secs / 60)).padStart(2, '0')
  const ss = String(secs % 60).padStart(2, '0')
  return `${mm}:${ss}`
}

watch(
  hasActiveRecording,
  (active) => {
    if (recordClockTimer !== null) {
      window.clearInterval(recordClockTimer)
      recordClockTimer = null
    }
    if (active) {
      nowTick.value = Date.now()
      recordClockTimer = window.setInterval(() => {
        nowTick.value = Date.now()
      }, 1000)
    }
  },
  { immediate: true },
)

watch(
  focusedPane,
  async (pane) => {
    if (!pane || pureTerm.value || !hasWailsRuntime()) return
    try {
      const active = await SudoActive(pane)
      sudoSessions.value = { ...sudoSessions.value, [pane]: Boolean(active) }
    } catch {
      // Optional status cue.
    }
  },
  { immediate: true },
)

function toggleSidebar() {
  sidebarUserToggled.value = true
  sidebarCollapsed.value = !sidebarCollapsed.value
}

function syncResponsiveSidebar() {
  if (sidebarUserToggled.value) return
  if (tabs.value.length > 0 && window.innerWidth <= 1180) {
    sidebarCollapsed.value = true
  } else if (window.innerWidth > 1180) {
    sidebarCollapsed.value = false
  }
}

watch(
  () => tabs.value.length > 0,
  (hasSessions) => {
    if (!hasSessions) {
      if (!sidebarUserToggled.value) sidebarCollapsed.value = false
      return
    }
    syncResponsiveSidebar()
  },
)
const activeAuthPrompt = computed(() => authPrompts.value[0] ?? null)
const activeExternalLaunch = computed(() => externalLaunches.value[0] ?? null)

function enqueueExternalLaunch(request: model.ExternalLaunchRequest) {
  if (!request?.id || externalLaunches.value.some((item) => item.id === request.id)) return
  externalLaunches.value = [...externalLaunches.value, request]
}

async function cancelExternalLaunch() {
  const request = activeExternalLaunch.value
  if (!request || externalLaunchBusy.value) return
  externalLaunches.value = externalLaunches.value.filter((item) => item.id !== request.id)
  externalLaunchError.value = ''
  try {
    await DismissExternalLaunch(request.id)
  } catch {
    // 请求可能已经超时；前端仍应立即关闭不再可用的确认框。
  }
}

async function openExternalDiagnostic() {
  const path = activeExternalLaunch.value?.diagnosticPath
  if (!path) return
  try {
    await OpenPath(path)
  } catch (e) {
    externalLaunchError.value = errorText(e)
  }
}

async function connectExternalLaunch() {
  const request = activeExternalLaunch.value
  if (!request || request.status !== 'ready' || externalLaunchBusy.value) return
  externalLaunchBusy.value = true
  externalLaunchError.value = ''
  // 连接过程可能触发 OTP 弹窗，先移走当前确认框，让认证弹窗可以获得焦点。
  externalLaunches.value = externalLaunches.value.filter((item) => item.id !== request.id)

  const pendingId = `external-connecting-${request.id}`
  const pendingTab = reactive<Tab>({
    id: pendingId,
    assetId: `external:${request.id}`,
    title: request.title || `${request.user}@${request.host}`,
    host: request.host,
    panes: [],
    layout: 'single',
    cwd: '',
    recording: false,
    recPath: '',
    sftpOpen: false,
    connecting: true,
    connectError: '',
    external: true,
  })
  tabs.value.push(pendingTab)
  activeTabId.value = pendingId
  focusedPane.value = ''
  try {
    await nextTick()
    await new Promise<void>((resolve) => window.requestAnimationFrame(() => resolve()))
    const session = await OpenExternalSession(new model.ExternalOpenOptions({
      requestID: request.id,
      cols: 100,
      rows: 30,
    }))
    if (!tabs.value.includes(pendingTab)) {
      void closeUserSession(session.id).catch(() => {})
      return
    }
    pendingTab.id = session.id
    pendingTab.assetId = session.assetID
    pendingTab.title = session.title
    pendingTab.host = session.host
    pendingTab.panes = [session.id]
    pendingTab.connecting = false
    activeTabId.value = session.id
    focusedPane.value = session.id
    toast('info', `已通过堡垒机打开临时会话「${session.title}」`)
  } catch (e) {
    tabs.value = tabs.value.filter((tab) => tab !== pendingTab)
    externalLaunches.value = [request, ...externalLaunches.value]
    externalLaunchError.value = errorText(e)
  } finally {
    externalLaunchBusy.value = false
  }
}

function removeAuthPrompt(id: string) {
  authPrompts.value = authPrompts.value.filter((prompt) => prompt.id !== id)
  authPromptBusy.value = false
  authPromptError.value = ''
}

async function submitAuthPrompt(answers: string[]) {
  const prompt = activeAuthPrompt.value
  if (!prompt || authPromptBusy.value) return
  authPromptBusy.value = true
  authPromptError.value = ''
  try {
    await AnswerAuthPrompt(prompt.id, answers)
    removeAuthPrompt(prompt.id)
  } catch (e) {
    authPromptBusy.value = false
    authPromptError.value = errorText(e)
  }
}

async function cancelAuthPrompt() {
  const prompt = activeAuthPrompt.value
  if (!prompt || authPromptBusy.value) return
  authPromptBusy.value = true
  try {
    await AnswerAuthPrompt(prompt.id, [])
  } catch {
    // The backend may have timed out between the dialog paint and this click.
  } finally {
    removeAuthPrompt(prompt.id)
  }
}

/**
 * 纯终端模式：连接堡垒机、交换机、路由器这类设备时只保留原始终端视图，
 * 隐藏 SFTP / 隧道等面板，避免它们对着不支持子系统的设备反复报错。
 */
const pureTerm = computed(() => activeAsset.value?.enabledPureTerm ?? false)

const showRemoteStatsRail = computed(() => {
  const tab = activeTab.value
  const pane = focusedPane.value
  return Boolean(
    settings.value.showRemoteStats &&
      tab &&
      pane &&
      !tab.connecting &&
      !tab.connectError &&
      !pureTerm.value &&
      !openingPanes.value[pane] &&
      !closedPanes.value[pane],
  )
})

const allPanes = computed(() =>
  tabs.value.flatMap((tab) =>
    tab.panes
      .filter((id) => !openingPanes.value[id])
      .map((id) => ({ sessionId: id, tabId: tab.id, title: `${tab.title}`, host: tab.host })),
  ),
)

function tabHasOpeningPane(tab: Tab): boolean {
  return tab.panes.some((id) => Boolean(openingPanes.value[id]))
}

const activeRules = computed<HighlightRuleLike[]>(() => {
  const custom = settings.value.highlightRules ?? []
  return custom.length > 0 ? custom : builtInHighlightRules(resolvedTheme.value)
})

function toast(kind: Toast['kind'], text: string) {
  const id = ++toastSeq
  toasts.value.push({ id, kind, text })
  window.setTimeout(
    () => {
      toasts.value = toasts.value.filter((t) => t.id !== id)
    },
    kind === 'error' ? 12000 : 7000,
  )
}

function setPaneRef(id: string, el: any) {
  if (el) paneRefs.set(id, el)
  else paneRefs.delete(id)
}

function focusPane(id: string) {
  if (!openingPanes.value[id]) focusedPane.value = id
}

function paneApi(sessionId?: string) {
  const id = sessionId ?? focusedPane.value
  return id ? paneRefs.get(id) : undefined
}

async function refresh() {
  assetsLoading.value = true
  try {
    assets.value = await Assets()
  } catch (e) {
    toast('error', errorText(e))
  } finally {
    assetsLoading.value = false
  }
  const existing = new Set(assets.value.map((asset) => asset.id))
  batchIds.value = batchIds.value.filter((id) => existing.has(id))
  try {
    quickList.value = await QuickCmds()
  } catch {
    quickList.value = []
  }
}

async function loadQuickCommands(showError = false) {
  quickLoading.value = true
  quickError.value = ''
  try {
    const list = await QuickCmds()
    quickList.value = Array.isArray(list) ? list : []
  } catch (e) {
    quickList.value = []
    if (showError) quickError.value = errorText(e)
  } finally {
    quickLoading.value = false
  }
}

async function toggleQuickMenu() {
  if (quickMenuOpen.value) {
    quickMenuOpen.value = false
    return
  }
  quickLoading.value = true
  quickError.value = ''
  quickMenuOpen.value = true
  await loadQuickCommands(true)
}

function openQuickManager(startNew = false) {
  quickMenuOpen.value = false
  quickStartNew.value = startNew
  quickOpen.value = true
}

function openTabContextMenu(event: MouseEvent, tab: Tab) {
  event.preventDefault()
  event.stopPropagation()
  activateTab(tab)
  tabContextMenu.value = { tab, x: event.clientX, y: event.clientY }
}

function openPaneContextMenu(event: MouseEvent, tab: Tab, paneId: string) {
  event.preventDefault()
  event.stopPropagation()
  activateTab(tab)
  if (!openingPanes.value[paneId]) focusedPane.value = paneId
  tabContextMenu.value = { tab, paneId, x: event.clientX, y: event.clientY }
}

function openTabContextMenuFromKeyboard(event: KeyboardEvent, tab: Tab) {
  if (event.key !== 'ContextMenu' && !(event.shiftKey && event.key === 'F10')) return
  event.preventDefault()
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect()
  activateTab(tab)
  tabContextMenu.value = { tab, x: rect.left + 14, y: rect.bottom - 2 }
}

function toggleSessionMenu() {
  sessionMenuOpen.value = !sessionMenuOpen.value
}

function runSessionMenuAction(action: 'batch' | 'root' | 'tunnel' | 'copy' | 'paste' | 'clear') {
  sessionMenuOpen.value = false
  if (action === 'batch') batchCmdOpen.value = true
  else if (action === 'root') void toggleRootSftp()
  else if (action === 'tunnel') tunnelOpen.value = true
  else if (action === 'copy') void doCopy()
  else if (action === 'paste') void doPaste()
  else doClear()
}

const tabContextDescriptor = computed<TabContextDescriptor | null>(() => {
  const menu = tabContextMenu.value
  if (!menu) return null
  return {
    title: menu.tab.title,
    host: menu.tab.host,
    paneId: menu.paneId,
    paneCount: menu.tab.panes.length,
    connecting: Boolean(menu.tab.connecting),
    live: tabHasLivePane(menu.tab),
    external: Boolean(menu.tab.external),
    canReconnect: contextCanReconnect(menu),
    canDisconnect: contextHasLivePane(menu),
    canSplit: tabCanSplit(menu.tab),
    x: menu.x,
    y: menu.y,
  }
})

let latestThemeToken = 0

async function loadSettings() {
  try {
    const next = await Settings()
    const nextMode: ThemeMode = next.theme === 'light' || next.theme === 'dark' ? next.theme : 'system'
    const nextResolved: ResolvedTheme = nextMode === 'system' ? (systemDark.value ? 'dark' : 'light') : nextMode
    const applyLoaded = () => {
      settings.value = next
      settingsLoaded.value = true
      if (settings.value.sftpPanelWidth && settings.value.sftpPanelWidth >= 280) {
        panelWidth.value = settings.value.sftpPanelWidth
      }
    }
    if (settingsLoaded.value && nextResolved !== resolvedTheme.value) {
      runThemeTransition(
        {
          origin: resolveViewportCenterOrigin(),
          targetTheme: nextResolved,
        },
        applyLoaded,
      )
    } else {
      applyLoaded()
    }
  } catch (e) {
    toast('error', errorText(e))
  }
}

let themePersistTimer: number | null = null

async function toggleTheme(_event?: MouseEvent) {
  if (!settingsLoaded.value || themeSaving.value) return
  const previous = settings.value.theme
  const nextTheme: ThemeMode = resolvedTheme.value === 'dark' ? 'light' : 'dark'
  const token = ++latestThemeToken

  runThemeTransition(
    {
      origin: resolveViewportCenterOrigin(),
      targetTheme: nextTheme,
    },
    () => {
      if (token === latestThemeToken) {
        settings.value.theme = nextTheme
      }
    },
  )

  if (!hasWailsRuntime()) return
  if (themePersistTimer !== null) {
    window.clearTimeout(themePersistTimer)
    themePersistTimer = null
  }
  // Defer settings persistence slightly so disk IO / IPC never contends with the opening frames.
  themePersistTimer = window.setTimeout(async () => {
    themePersistTimer = null
    if (token !== latestThemeToken) return
    themeSaving.value = true
    try {
      await SaveSettings(model.Settings.createFrom({ ...settings.value, theme: nextTheme }))
    } catch (error) {
      if (token === latestThemeToken) {
        ++latestThemeToken
        settings.value.theme = previous
      }
      toast('error', errorText(error))
    } finally {
      themeSaving.value = false
    }
  }, 360)
}

/** Drag the splitter to resize the SFTP panel; the width is remembered. */
function startPanelResize(event: MouseEvent) {
  event.preventDefault()
  panelResizing.value = true
  const startX = event.clientX
  const startWidth = panelWidth.value
  const onMove = (move: MouseEvent) => {
    const next = startWidth - (move.clientX - startX)
    panelWidth.value = Math.min(900, Math.max(280, Math.round(next)))
  }
  const onUp = () => {
    panelResizing.value = false
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
    settings.value.sftpPanelWidth = panelWidth.value
    void SaveSettings(settings.value).catch(() => {
      // A UI preference: failing to persist it must not interrupt the session.
    })
  }
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
}

/** SFTP-SUDO: manage files as root through sudo on the live session. */
async function toggleRootSftp() {
  const pane = focusedPane.value
  if (!pane) {
    toast('error', '请先打开一个会话')
    return
  }
  if (rootBusy.value) return
  rootBusy.value = true
  try {
    const message = await SftpAsRoot(pane)
    sudoSessions.value = { ...sudoSessions.value, [pane]: true }
    rootKey.value++
    toast('info', message)
  } catch (e) {
    toast('error', errorText(e))
  } finally {
    rootBusy.value = false
  }
}

// ---------- sessions ----------

function activateTab(tab: Tab) {
  tabContextMenu.value = null
  activeTabId.value = tab.id
  const livePane = tab.panes.find((pane) => !closedPanes.value[pane]) ?? tab.panes[0] ?? ''
  focusedPane.value = livePane
  selectedAsset.value = tab.assetId
}

async function openAsset(asset: model.Asset, layout: Layout = 'single', forceNew = false): Promise<string | null> {
  selectedAsset.value = asset.id
  const existing = forceNew ? undefined : tabs.value.find((tab) => tab.assetId === asset.id)
  if (existing) {
    activeTabId.value = existing.id
    focusedPane.value = existing.panes[0] ?? ''
    lastError.value = ''
    const hasLivePane = existing.panes.some((pane) => !closedPanes.value[pane])
    if (!hasLivePane && !openingAssetId.value) {
      openingAssetId.value = asset.id
      try {
        await reconnectTab(existing)
      } finally {
        openingAssetId.value = ''
      }
    }
    return null
  }
  if (openingAssetId.value) return null
  openingAssetId.value = asset.id
  const pendingId = `connecting-${asset.id}-${Date.now()}`
  const pendingTab = reactive<Tab>({
    id: pendingId,
    assetId: asset.id,
    title: asset.name,
    host: asset.host,
    panes: [],
    layout,
    cwd: asset.initPath || '',
    recording: false,
    recPath: '',
    sftpOpen: false,
    connecting: true,
    connectError: '',
  })
  tabs.value.push(pendingTab)
  activeTabId.value = pendingId
  focusedPane.value = ''
  lastError.value = ''
  try {
    const session = await OpenSession(new model.OpenOptions({ assetID: asset.id, cols: 100, rows: 30 }))
    // The user may have closed the connecting tab while the SSH handshake was
    // still in flight. Do not leave a session running without a visible tab.
    if (!tabs.value.includes(pendingTab)) {
      void closeUserSession(session.id).catch(() => {})
      return null
    }
    pendingTab.id = session.id
    pendingTab.panes = [session.id]
    pendingTab.connecting = false
    pendingTab.connectError = ''
    // 启用SFTP 的语义就是"连上后终端侧边显示文件列表"，所以这里自动展开，
    // 而不是让用户去工具栏里找那个小按钮。
    pendingTab.sftpOpen = asset.enableSftp && !asset.enabledPureTerm
    activeTabId.value = session.id
    focusedPane.value = session.id
    lastError.value = ''
    void refresh()
    return null
  } catch (e) {
    const message = errorText(e)
    pendingTab.connecting = false
    pendingTab.connectError = message
    lastError.value = `${asset.name}（${asset.user}@${asset.host}:${asset.port}）：${message}`
    toast('error', message)
    return message
  } finally {
    openingAssetId.value = ''
  }
}

// Keep recovery scoped to one pane. Closing it invalidates even an in-flight dial.
type ReconnectJob = { timer?: number; attempt: number; tunnelIDs: string[] }
const reconnectJobs = new Map<string, ReconnectJob>()
const reconnectingPanes = ref<Record<string, boolean>>({})
const suppressedReconnects = new Set<string>()
const interruptedTunnels = new Map<string, string[]>()

function cancelAutomaticReconnect(id: string) {
  const job = reconnectJobs.get(id)
  if (job?.timer !== undefined) window.clearTimeout(job.timer)
  reconnectJobs.delete(id)
  delete reconnectingPanes.value[id]
}

function closeUserSession(id: string) {
  suppressedReconnects.add(id)
  cancelAutomaticReconnect(id)
  interruptedTunnels.delete(id)
  return CloseSession(id)
}

function stopAutomaticReconnect(id: string) {
  suppressedReconnects.add(id)
  cancelAutomaticReconnect(id)
  closedPanes.value = { ...closedPanes.value, [id]: '已停止自动重连，可手动重新连接' }
}

async function restoreInterruptedTunnels(sessionID: string, tunnelIDs: string[]) {
  for (const id of new Set(tunnelIDs)) {
    try {
      await StartTunnel(sessionID, id)
    } catch (e) {
      toast('error', `SSH 已重连，但隧道恢复失败：${errorText(e)}`)
    }
  }
}

function handleSessionClosed(event: SessionClosedEvent) {
  closedPanes.value = { ...closedPanes.value, [event.sessionID]: event.reason }
  const restoreIDs = [...new Set([
    ...(event.reconnect ? interruptedTunnels.get(event.sessionID) ?? [] : []),
    ...event.tunnelIDs ?? [],
  ])]
  interruptedTunnels.set(event.sessionID, restoreIDs)
  if (!event.reconnect || suppressedReconnects.has(event.sessionID)) return
  const tab = tabs.value.find((item) => item.panes.includes(event.sessionID))
  if (!tab || tab.external || reconnectJobs.has(event.sessionID)) return
  const id = event.sessionID
  const job: ReconnectJob = { attempt: 0, tunnelIDs: restoreIDs }
  reconnectJobs.set(id, job)
  reconnectingPanes.value[id] = true
  const valid = () => reconnectJobs.get(id) === job && tabs.value.includes(tab) && tab.panes.includes(id)
  const schedule = () => {
    if (!valid()) { cancelAutomaticReconnect(id); return }
    const delay = Math.min(1000 * 2 ** Math.min(job.attempt, 5), 30000)
    closedPanes.value[id] = `${event.reason}；${delay / 1000} 秒后自动重连（第 ${job.attempt + 1} 次）`
    job.timer = window.setTimeout(() => { void attempt() }, delay)
  }
  const attempt = async () => {
    if (!valid()) return
    job.attempt++
    closedPanes.value[id] = `正在自动重连（第 ${job.attempt} 次）…`
    try {
      const session = await OpenSession(new model.OpenOptions({ assetID: tab.assetId, cols: 100, rows: 30, skipAutoStartTunnels: true }))
      if (!valid()) { void closeUserSession(session.id).catch(() => {}); return }
      if (closedPanes.value[session.id]) {
        void closeUserSession(session.id).catch(() => {})
        throw new Error('新连接在就绪前已断开')
      }
      interruptedTunnels.set(session.id, job.tunnelIDs)
      const index = tab.panes.indexOf(id)
      tab.panes.splice(index, 1, session.id)
      if (tab.id === id) {
        const wasActive = activeTabId.value === id
        tab.id = session.id
        if (wasActive) activeTabId.value = session.id
      }
      if (focusedPane.value === id) focusedPane.value = session.id
      paneRefs.delete(id)
      broadcastTargets.value = broadcastTargets.value.filter((target) => target !== id)
      delete closedPanes.value[id]
      interruptedTunnels.delete(id)
      cancelAutomaticReconnect(id)
      await restoreInterruptedTunnels(session.id, job.tunnelIDs)
      if (!closedPanes.value[session.id]) interruptedTunnels.delete(session.id)
    } catch (e) {
      if (!valid()) return
      const message = errorText(e)
      // Authentication and host-key decisions require the user's intervention.
      if (/认证|密码|私钥|指纹|主机密钥|取消|资产不存在|authentication|host key|permission denied/i.test(message)) {
        cancelAutomaticReconnect(id)
        closedPanes.value[id] = `自动重连已暂停：${message}；请检查后手动重连`
        return
      }
      schedule()
    }
  }
  schedule()
}

function updateAssetTunnels(assetID: string, rules: model.Tunnel[]) {
  assets.value = assets.value.map((asset) => asset.id === assetID
    ? new model.Asset({ ...asset, tunnels: rules }) : asset)
}

function closeTab(tab: Tab) {
  for (const id of tab.panes) {
    if (!openingPanes.value[id]) void closeUserSession(id).catch(() => {})
  }
  for (const id of tab.panes) {
    paneRefs.delete(id)
    delete openingPanes.value[id]
    delete closedPanes.value[id]
    broadcastTargets.value = broadcastTargets.value.filter((target) => target !== id)
  }
  openingPanes.value = { ...openingPanes.value }
  tabs.value = tabs.value.filter((t) => t.id !== tab.id)
  if (activeTabId.value === tab.id) {
    activeTabId.value = tabs.value.length ? tabs.value[tabs.value.length - 1].id : ''
    const next = activeTab.value
    focusedPane.value = next && next.panes.length ? next.panes[0] : ''
  }
}

function requestCloseTab(tab: Tab) {
  const hasLivePane = tab.panes.some(
    (pane) => !openingPanes.value[pane] && !closedPanes.value[pane],
  )
  if (settings.value.confirmCloseTab && hasLivePane) {
    closeConfirmTab.value = tab
    return
  }
  closeTab(tab)
}

function confirmCloseTabAction() {
  const tab = closeConfirmTab.value
  closeConfirmTab.value = null
  if (tab) closeTab(tab)
}

function closePane(tab: Tab, sessionId: string) {
  if (!openingPanes.value[sessionId]) void closeUserSession(sessionId).catch(() => {})
  tab.panes = tab.panes.filter((p) => p !== sessionId)
  delete openingPanes.value[sessionId]
  openingPanes.value = { ...openingPanes.value }
  paneRefs.delete(sessionId)
  if (tab.panes.length === 0) {
    requestCloseTab(tab)
    return
  }
  if (tab.panes.length === 1) tab.layout = 'single'
  if (focusedPane.value === sessionId) focusedPane.value = tab.panes[0]
}

function tabHasLivePane(tab: Tab): boolean {
  if (tab.connecting || tab.connectError) return false
  return tab.panes.some((pane) => !openingPanes.value[pane] && !closedPanes.value[pane])
}

function tabCanSplit(tab: Tab): boolean {
  return !tab.external && !tab.connecting && !tab.connectError && !tabHasOpeningPane(tab) && tabHasLivePane(tab)
}

function paneIsLive(tab: Tab, paneId?: string): boolean {
  return Boolean(paneId && tab.panes.includes(paneId) && !openingPanes.value[paneId] && !closedPanes.value[paneId])
}

function contextHasLivePane(menu: TabContextMenu): boolean {
  return menu.paneId ? paneIsLive(menu.tab, menu.paneId) : tabHasLivePane(menu.tab)
}

function contextCanReconnect(menu: TabContextMenu): boolean {
  return !menu.tab.external && !menu.tab.connecting && (!menu.paneId || !openingPanes.value[menu.paneId])
}

function disconnectTab(tab: Tab) {
  for (const id of tab.panes) if (reconnectJobs.has(id)) stopAutomaticReconnect(id)
  const livePanes = tab.panes.filter((pane) => !openingPanes.value[pane] && !closedPanes.value[pane])
  if (!livePanes.length) return
  const nextClosed = { ...closedPanes.value }
  for (const id of livePanes) {
    nextClosed[id] = '已主动断开连接'
    void closeUserSession(id).catch((e) => toast('error', errorText(e)))
  }
  closedPanes.value = nextClosed
  broadcastTargets.value = broadcastTargets.value.filter((id) => !livePanes.includes(id))
  tab.recording = false
  toast('info', `已断开「${tab.title}」的 ${livePanes.length} 个会话`)
}

function disconnectPane(tab: Tab, paneId: string) {
  if (reconnectJobs.has(paneId)) stopAutomaticReconnect(paneId)
  if (!paneIsLive(tab, paneId)) return
  closedPanes.value = { ...closedPanes.value, [paneId]: '已主动断开连接' }
  broadcastTargets.value = broadcastTargets.value.filter((id) => id !== paneId)
  void closeUserSession(paneId).catch((e) => toast('error', errorText(e)))
  toast('info', `已断开「${tab.title}」当前窗格`)
}

function closeOtherPanes(tab: Tab, paneId: string) {
  if (!tab.panes.includes(paneId) || tab.panes.length <= 1) return
  for (const id of tab.panes) {
    if (id === paneId) continue
    if (!openingPanes.value[id]) void closeUserSession(id).catch(() => {})
    paneRefs.delete(id)
    delete openingPanes.value[id]
    delete closedPanes.value[id]
  }
  openingPanes.value = { ...openingPanes.value }
  broadcastTargets.value = broadcastTargets.value.filter((id) => id === paneId || !tab.panes.includes(id))
  tab.panes = [paneId]
  tab.layout = 'single'
  focusedPane.value = paneId
}

async function reconnectPane(tab: Tab, paneId: string) {
  const asset = assets.value.find((item) => item.id === tab.assetId)
  const index = tab.panes.indexOf(paneId)
  if (!asset || index < 0 || openingPanes.value[paneId]) return

  const recovering = interruptedTunnels.has(paneId)
  const restoreIDs = interruptedTunnels.get(paneId) ?? []
  cancelAutomaticReconnect(paneId)
  suppressedReconnects.add(paneId)
  const pendingId = `reconnecting-pane-${Date.now()}-${Math.random().toString(16).slice(2)}`
  if (!closedPanes.value[paneId]) void closeUserSession(paneId).catch(() => {})
  broadcastTargets.value = broadcastTargets.value.filter((id) => id !== paneId)
  paneRefs.delete(paneId)
  tab.panes.splice(index, 1, pendingId)
  openingPanes.value = { ...openingPanes.value, [pendingId]: { assetId: asset.id } }
  focusedPane.value = tab.panes.find((id) => id !== pendingId && paneIsLive(tab, id)) ?? ''

  try {
    await nextTick()
    await new Promise<void>((resolve) => window.requestAnimationFrame(() => resolve()))
    const session = await OpenSession(new model.OpenOptions({ assetID: asset.id, cols: 100, rows: 24, skipAutoStartTunnels: recovering }))
    const pendingIndex = tab.panes.indexOf(pendingId)
    if (!tabs.value.includes(tab) || pendingIndex < 0) {
      void closeUserSession(session.id).catch(() => {})
      return
    }
    tab.panes.splice(pendingIndex, 1, session.id)
    delete openingPanes.value[pendingId]
    delete closedPanes.value[paneId]
    openingPanes.value = { ...openingPanes.value }
    closedPanes.value = { ...closedPanes.value }
    if (tab.id === paneId) {
      const wasActive = activeTabId.value === paneId
      tab.id = session.id
      if (wasActive) activeTabId.value = session.id
    }
    focusedPane.value = session.id
    interruptedTunnels.delete(paneId)
    await restoreInterruptedTunnels(session.id, restoreIDs)
  } catch (e) {
    const pendingIndex = tab.panes.indexOf(pendingId)
    if (pendingIndex >= 0) tab.panes.splice(pendingIndex, 1, paneId)
    delete openingPanes.value[pendingId]
    openingPanes.value = { ...openingPanes.value }
    closedPanes.value = { ...closedPanes.value, [paneId]: `重新连接失败：${errorText(e)}` }
    focusedPane.value = paneId
    toast('error', errorText(e))
  }
}

async function copyConnectionText(tab: Tab, field: 'name' | 'host') {
  const asset = assets.value.find((item) => item.id === tab.assetId)
  const text = field === 'name' ? tab.title : (asset?.host ?? tab.host)
  try {
    await ClipboardSetText(text)
    toast('info', field === 'name' ? '已复制连接名称' : '已复制 Host')
  } catch (e) {
    toast('error', errorText(e))
  }
}

function editTabConnection(tab: Tab) {
  const asset = assets.value.find((item) => item.id === tab.assetId)
  if (!asset) {
    toast('error', '该连接已不存在')
    return
  }
  startEdit(asset)
}

function runTabContextAction(
  action: 'copy-name' | 'copy-host' | 'edit' | 'reconnect' | 'disconnect' | 'split-h' | 'split-v' | 'close-others' | 'close-pane' | 'close-tab',
) {
  const menu = tabContextMenu.value
  tabContextMenu.value = null
  if (!menu) return
  const { tab, paneId } = menu
  if (action === 'copy-name') void copyConnectionText(tab, 'name')
  else if (action === 'copy-host') void copyConnectionText(tab, 'host')
  else if (action === 'edit') editTabConnection(tab)
  else if (action === 'reconnect') paneId ? void reconnectPane(tab, paneId) : void reconnectTab(tab)
  else if (action === 'disconnect') paneId ? disconnectPane(tab, paneId) : disconnectTab(tab)
  else if (action === 'split-h') void split('h', tab)
  else if (action === 'split-v') void split('v', tab)
  else if (action === 'close-others' && paneId) closeOtherPanes(tab, paneId)
  else if (action === 'close-pane' && paneId) closePane(tab, paneId)
  else if (action === 'close-tab') requestCloseTab(tab)
}

async function split(layout: Layout, targetTab?: Tab) {
  const tab = targetTab ?? activeTab.value
  const asset = tab ? assets.value.find((item) => item.id === tab.assetId) ?? null : null
  if (!tab || !asset || !tabCanSplit(tab)) return
  const pendingId = `opening-pane-${Date.now()}-${Math.random().toString(16).slice(2)}`
  tab.panes.push(pendingId)
  openingPanes.value = { ...openingPanes.value, [pendingId]: { assetId: asset.id } }
  tab.layout = layout
  try {
    // Let Vue paint the new pane before the native SSH call starts doing work.
    await nextTick()
    await new Promise<void>((resolve) => window.requestAnimationFrame(() => resolve()))
    const session = await OpenSession(new model.OpenOptions({ assetID: asset.id, cols: 100, rows: 24 }))
    const index = tab.panes.indexOf(pendingId)
    if (!tabs.value.includes(tab) || index < 0) {
      void closeUserSession(session.id).catch(() => {})
      return
    }
    tab.panes.splice(index, 1, session.id)
    delete openingPanes.value[pendingId]
    openingPanes.value = { ...openingPanes.value }
    focusedPane.value = session.id
  } catch (e) {
    if (tab.panes.includes(pendingId)) {
      tab.panes = tab.panes.filter((pane) => pane !== pendingId)
      delete openingPanes.value[pendingId]
      openingPanes.value = { ...openingPanes.value }
      if (tab.panes.length === 1) tab.layout = 'single'
      focusedPane.value = tab.panes[0] ?? ''
      toast('error', errorText(e))
    }
  }
}

async function reconnectTab(tab: Tab) {
  if (tab.connecting) return
  const recovering = tab.panes.some((id) => interruptedTunnels.has(id))
  const restoreIDs = tab.panes.flatMap((id) => interruptedTunnels.get(id) ?? [])
  const asset = assets.value.find((a) => a.id === tab.assetId)
  if (!asset) {
    toast('error', '该连接已不存在，请重新创建')
    return
  }
  for (const id of tab.panes) {
    delete closedPanes.value[id]
    void closeUserSession(id).catch(() => {})
  }
  tab.connecting = true
  tab.connectError = ''
  activeTabId.value = tab.id
  focusedPane.value = ''
  try {
    const session = await OpenSession(new model.OpenOptions({ assetID: asset.id, cols: 100, rows: 30, skipAutoStartTunnels: recovering }))
    if (!tabs.value.includes(tab)) {
      void closeUserSession(session.id).catch(() => {})
      return
    }
    tab.panes = [session.id]
    tab.layout = 'single'
    tab.connecting = false
    tab.connectError = ''
    tab.id = session.id
    activeTabId.value = session.id
    focusedPane.value = session.id
    await restoreInterruptedTunnels(session.id, restoreIDs)
  } catch (e) {
    tab.connecting = false
    tab.connectError = errorText(e)
    toast('error', errorText(e))
  }
}

// ---------- toolbar actions ----------

async function doCopy() {
  const api = paneApi()
  const count = api ? await api.copySelection() : 0
  toast(count ? 'info' : 'error', count ? `已复制 ${count} 个字符` : '没有选中的文本')
}

async function doPaste() {
  const api = paneApi()
  if (!api) return
  await api.pasteFromClipboard()
}

function doClear() {
  paneApi()?.clear()
}

async function openNewTab() {
  const asset = activeAsset.value
    ?? assets.value.find((item) => item.id === selectedAsset.value)
    ?? assets.value[0]
  if (!asset) {
    startCreate()
    return
  }
  await openAsset(asset, 'single', true)
}

function closeCurrent() {
  const tab = activeTab.value
  if (!tab) return
  if (tab.panes.length > 1 && focusedPane.value) closePane(tab, focusedPane.value)
  else requestCloseTab(tab)
}

function activateTabAt(index: number) {
  const tab = tabs.value[index]
  if (tab) activateTab(tab)
}

function cycleTab(offset: number) {
  if (tabs.value.length < 2) return
  const current = Math.max(0, tabs.value.findIndex((tab) => tab.id === activeTabId.value))
  activateTabAt((current + offset + tabs.value.length) % tabs.value.length)
}

function changeTerminalFont(next: number) {
  settings.value.fontSize = Math.min(32, Math.max(8, next))
  void SaveSettings(settings.value).catch(() => {})
}

function handleAppShortcut(action: string) {
  if (pureTerm.value) return
  if (action === 'new-tab') void openNewTab()
  else if (action === 'focus-search') {
    if (!document.querySelector('.modal-backdrop, .deploy-backdrop, [aria-modal="true"]')) {
      focusConnectionSearch()
    }
  }
  else if (action === 'close-current') closeCurrent()
  else if (action === 'search') {
    // When the SFTP online editor is open, route Cmd/Ctrl+F to its file search
    // instead of opening the terminal scrollback search underneath it.
    if (sftpRef.value?.openEditorSearch?.()) return
    void paneApi()?.openSearch()
  }
  else if (action === 'clear') doClear()
  else if (action === 'previous-tab') cycleTab(-1)
  else if (action === 'next-tab') cycleTab(1)
  else if (action.startsWith('tab-')) activateTabAt(Number(action.slice(4)) - 1)
  else if (action === 'split-vertical') void split('v')
  else if (action === 'split-horizontal') void split('h')
  else if (action === 'font-increase') changeTerminalFont((settings.value.fontSize || 13) + 1)
  else if (action === 'font-decrease') changeTerminalFont((settings.value.fontSize || 13) - 1)
  else if (action === 'font-reset') changeTerminalFont(13)
  else if (action === 'settings') settingsOpen.value = true
}

async function toggleRecording() {
  const tab = activeTab.value
  const pane = focusedPane.value
  if (!tab || !pane) return
  try {
    if (tab.recording) {
      const path = await StopRecording(pane)
      tab.recording = false
      tab.recPath = ''
      tab.recStartedAt = undefined
      toast('info', path ? `已保存日志：${path}` : '已停止记录')
    } else {
      const path = await StartRecording(pane)
      tab.recording = true
      tab.recPath = path
      tab.recStartedAt = Date.now()
      toast('info', `开始记录终端输出：${path}`)
    }
  } catch (e) {
    toast('error', errorText(e))
  }
}

function toggleBroadcastTarget(sessionId: string) {
  if (broadcastTargets.value.includes(sessionId)) {
    broadcastTargets.value = broadcastTargets.value.filter((id) => id !== sessionId)
  } else {
    broadcastTargets.value = [...broadcastTargets.value, sessionId]
  }
}

async function sendBatchCommand(rawCommand: string) {
  const command = rawCommand.trim()
  if (!command) return
  if (broadcastTargets.value.length === 0) {
    toast('error', '请先在「广播」里选择目标会话')
    return
  }
  try {
    await BroadcastWrite(broadcastTargets.value, b64Encode(command + '\n'))
    toast('info', `已向 ${broadcastTargets.value.length} 个会话发送命令`)
    batchCmdOpen.value = false
  } catch (e) {
    toast('error', errorText(e))
  }
}

async function runQuickCmd(cmd: model.QuickCmd) {
  quickMenuOpen.value = false
  const pane = focusedPane.value
  if (!pane) {
    toast('error', '请先打开一个会话')
    return
  }
  if ((cmd.params ?? []).length > 0) {
    paramCmd.value = cmd
    return
  }
  if (executeInPane(cmd.content)) {
    toast('info', `已发送快捷命令：${cmd.name || cmd.content.split('\n')[0]}`)
  }
}

function sendToPane(text: string) {
  const api = paneApi()
  if (!api) {
    toast('error', '当前终端尚未就绪')
    return false
  }
  api.write(text)
  return true
}

function executeInPane(text: string) {
  const api = paneApi()
  if (!api) {
    toast('error', '当前终端尚未就绪')
    return false
  }
  api.execute(text)
  return true
}

async function submitParams(values: Record<string, string>) {
  const cmd = paramCmd.value
  paramCmd.value = null
  if (!cmd) return
  const text = applyParams(cmd.content, values)
  if (!executeInPane(text)) return
  toast('info', `已发送快捷命令：${cmd.name || text.split('\n')[0]}`)
  for (const [key, value] of Object.entries(values)) {
    try {
      await RememberQuickParam(cmd.id, key, value)
    } catch {
      // Parameter history is a convenience; failing to store it is not fatal.
    }
  }
}

async function pickHistory(command: string) {
  historyOpen.value = false
  sendToPane(command)
}

/** Target directory for an upload: the shell's directory, unless one is given. */
function uploadDir(): string {
  const tab = activeTab.value
  return tab?.cwd || activeAsset.value?.initPath || '.'
}

/** Toolbar "上传": pick files and put them in the terminal's directory. */
async function uploadToCwd() {
  const tab = activeTab.value
  const pane = focusedPane.value
  if (!tab || !pane) {
    toast('error', '请先打开一个会话')
    return
  }
  if (pureTerm.value) {
    toast('error', '纯终端模式不支持 SFTP 上传')
    return
  }
  let picked: string[] = []
  try {
    picked = (await PickLocalFiles()) ?? []
  } catch (e) {
    toast('error', errorText(e))
    return
  }
  if (!picked.length) return
  if (!tab.sftpOpen) tab.sftpOpen = true
  const dir = uploadDir()
  try {
    const records = await SftpUploadMany(pane, [...picked], dir, false)
    const ok = (records ?? []).filter((r) => !r.error).length
    if (ok > 0) toast('info', `已上传 ${ok} 项到 ${dir}`)
    else toast('error', '上传未完成，请查看 SFTP 面板中的错误')
  } catch (e) {
    toast('error', errorText(e))
  }
}

function openJarDeploy(target: { dir: string; jar: string }) {
  if (!focusedPane.value || !activeTab.value) return
  deployTarget.value = {
    sessionId: focusedPane.value,
    host: activeTab.value.host,
    dir: target.dir,
    jar: target.jar,
  }
}

function pointInside(rect: DOMRect, x: number, y: number): boolean {
  return x >= rect.left && x <= rect.right && y >= rect.top && y <= rect.bottom
}

/**
 * Native file drop. WKWebView never gives JavaScript the local path of a dropped
 * file, so Wails delivers real paths here; dropping inside the SFTP panel
 * uploads to the directory it shows, dropping on a terminal uploads to the
 * directory that terminal is in.
 */
async function handleFileDrop(x: number, y: number, paths: string[]) {
  const dropped = (paths ?? []).filter(Boolean)
  if (!dropped.length) return
  const pane = focusedPane.value
  if (!pane) {
    toast('error', '请先打开一个会话来接收文件')
    return
  }
  const tab = activeTab.value
  void ClientLog('info', `drop: ${dropped.length} path(s) at ${Math.round(x)},${Math.round(y)}`)

  const transferModalEl = document.querySelector('.transfer-center-glass') as HTMLElement | null
  if (transferModalEl && pointInside(transferModalEl.getBoundingClientRect(), x, y) && sftpRef.value?.uploadPaths) {
    await sftpRef.value.uploadPaths(dropped)
    return
  }

  const panelEl = document.querySelector('.sftp') as HTMLElement | null
  if (panelEl && tab?.sftpOpen && pointInside(panelEl.getBoundingClientRect(), x, y) && sftpRef.value?.uploadPaths) {
    await sftpRef.value.uploadPaths(dropped)
    return
  }

  if (pureTerm.value) {
    toast('error', '纯终端模式不支持文件上传')
    return
  }
  if (tab && !tab.sftpOpen) tab.sftpOpen = true
  const dir = uploadDir()
  try {
    const records = await SftpUploadMany(pane, dropped, dir, false)
    const ok = (records ?? []).filter((r) => !r.error).length
    if (ok > 0) toast('info', `已上传 ${ok} 项到 ${dir}`)
    else toast('error', '上传未完成，请查看 SFTP 面板中的错误')
  } catch (e) {
    toast('error', errorText(e))
  }
}

// ---------- sidebar actions ----------

function startCreate() {
  editing.value = null
  editorOpen.value = true
}

function focusConnectionSearch() {
  if (sidebarCollapsed.value) sidebarCollapsed.value = false
  search.value = ''
  window.requestAnimationFrame(() => connectionSearchInput.value?.focus())
}

function handleConnectionSearchShortcut(event: KeyboardEvent) {
  if (!(event.metaKey || event.ctrlKey) || event.altKey || event.shiftKey || event.key.toLowerCase() !== 'k') return
  if (pureTerm.value) return
  if (document.querySelector('.modal-backdrop, .deploy-backdrop, [aria-modal="true"]')) return
  event.preventDefault()
  event.stopPropagation()
  focusConnectionSearch()
}

function startEdit(asset: model.Asset) {
  editing.value = asset
  editorOpen.value = true
}

async function onAssetSaved() {
  editorOpen.value = false
  editing.value = null
  await refresh()
}

async function askDelete(asset: model.Asset) {
  if (confirming.value !== asset.id) {
    confirming.value = asset.id
    window.setTimeout(() => {
      if (confirming.value === asset.id) confirming.value = ''
    }, 4000)
    return
  }
  confirming.value = ''
  const liveTabs = tabs.value.filter(
    (tab) => tab.assetId === asset.id && tab.panes.some((pane) => !closedPanes.value[pane]),
  )
  if (liveTabs.length > 0) {
    toast('error', `连接「${asset.name}」仍有活动会话，请先关闭会话`)
    return
  }
  try {
    await DeleteAsset(asset.id)
    await refresh()
    toast('info', `已删除连接「${asset.name}」`)
  } catch (e) {
    toast('error', errorText(e))
  }
}

async function duplicate(asset: model.Asset) {
  try {
    await DuplicateAsset(asset.id)
    await refresh()
    toast('info', `已复制「${asset.name}」`)
  } catch (e) {
    toast('error', errorText(e))
  }
}

async function exportAssets() {
  try {
    const path = await ExportAssets()
    if (path) toast('info', `已导出到 ${path}`)
  } catch (e) {
    toast('error', errorText(e))
  }
}

function toggleBatchMode() {
  if (batchMode.value) {
    exitBatchMode()
    return
  }
  batchMode.value = true
  batchIds.value = []
  connectionsCollapsed.value = false
}

function exitBatchMode() {
  batchMode.value = false
  batchOpen.value = false
  batchDeleteOpen.value = false
  batchDeleteError.value = ''
  batchIds.value = []
}

function toggleBatchAsset(id: string) {
  batchIds.value = batchIds.value.includes(id)
    ? batchIds.value.filter((item) => item !== id)
    : [...batchIds.value, id]
}

function toggleVisibleBatchAssets() {
  const visible = new Set(visibleBatchIds.value)
  if (allVisibleBatchSelected.value) {
    batchIds.value = batchIds.value.filter((id) => !visible.has(id))
    return
  }
  batchIds.value = Array.from(new Set([...batchIds.value, ...visibleBatchIds.value]))
}

function handleAssetAction(asset: model.Asset, newSession = false) {
  if (batchMode.value) {
    toggleBatchAsset(asset.id)
    return
  }
  if (newSession) {
    void openAsset(asset, 'single', true)
    return
  }
  // A double-click delivers two clicks first. Neither click may create a
  // session, otherwise fast connections can produce two tabs per double-click.
  selectedAsset.value = asset.id
  const existing = tabs.value.find((tab) => tab.assetId === asset.id)
  if (existing) activateTab(existing)
}

function handleAssetDoubleClick(asset: model.Asset) {
  // Batch selection is handled by clicks only, never by an extra dblclick.
  if (!batchMode.value) handleAssetAction(asset, true)
}

function openBatchEdit() {
  if (!batchIds.value.length) {
    toast('error', '请先选择要修改的连接')
    return
  }
  batchOpen.value = true
}

function askBatchDelete() {
  if (!batchIds.value.length) {
    toast('error', '请先选择要删除的连接')
    return
  }
  batchDeleteError.value = ''
  batchDeleteOpen.value = true
}

async function confirmBatchDelete() {
  if (batchDeleting.value) return
  const selected = batchSelectedAssets.value
  const activeNames = selected
    .filter((asset) => tabs.value.some(
      (tab) => tab.assetId === asset.id && tab.panes.some((pane) => !closedPanes.value[pane]),
    ))
    .map((asset) => asset.name)
  if (activeNames.length) {
    batchDeleteError.value = `以下连接仍有活动会话，请先关闭：${activeNames.join('、')}`
    return
  }

  batchDeleting.value = true
  batchDeleteError.value = ''
  let deleted = 0
  const failed: string[] = []
  for (const asset of selected) {
    try {
      await DeleteAsset(asset.id)
      deleted++
    } catch {
      failed.push(asset.name)
    }
  }
  await refresh()
  batchDeleting.value = false
  if (failed.length) {
    batchDeleteError.value = `已删除 ${deleted} 个连接；删除失败：${failed.join('、')}`
    return
  }
  batchDeleteOpen.value = false
  toast('info', `已删除 ${deleted} 个连接`)
  exitBatchMode()
}

async function onBatchEditDone(changed: number) {
  batchOpen.value = false
  await refresh()
  toast('info', `已修改 ${changed} 个连接`)
  exitBatchMode()
}

function toggleRecordingEvent(event: RecordingEvent) {
  for (const tab of tabs.value) {
    if (tab.panes.includes(event.sessionID)) {
      tab.recording = event.active
      if (event.active) {
        tab.recPath = event.path
        if (!tab.recStartedAt) tab.recStartedAt = Date.now()
      } else {
        tab.recStartedAt = undefined
      }
    }
  }
  if (event.message && !event.active) toast('info', event.message)
}

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleConnectionSearchShortcut, true)
  for (const id of reconnectJobs.keys()) cancelAutomaticReconnect(id)
  systemThemeQuery.removeEventListener('change', handleSystemThemeChange)
  window.removeEventListener('resize', syncResponsiveSidebar)
  if (recordClockTimer !== null) {
    window.clearInterval(recordClockTimer)
    recordClockTimer = null
  }
  if (nativeThemeSyncTimer !== null) {
    window.clearTimeout(nativeThemeSyncTimer)
    nativeThemeSyncTimer = null
  }
  if (themePersistTimer !== null) {
    window.clearTimeout(themePersistTimer)
    themePersistTimer = null
  }
  stopPointerEffects?.()
  stopPointerEffects = null
  if (hasWailsRuntime()) OnFileDropOff()
  for (const off of eventOffs) off()
  eventOffs.length = 0
})

onMounted(async () => {
  warmupPondRipple()
  systemThemeQuery.addEventListener('change', handleSystemThemeChange)
  window.addEventListener('keydown', handleConnectionSearchShortcut, true)
  window.addEventListener('resize', syncResponsiveSidebar)
  stopPointerEffects = setupPointerEffects(appShellRef.value)
  if (!hasWailsRuntime()) {
    runtimeUnavailable.value = true
    return
  }
  runtimeUnavailable.value = false
  // 先监听再读取待处理队列，避免初始化窗口期间到达的外部请求丢失。
  eventOffs.push(EventsOn('external:launch', (request: model.ExternalLaunchRequest) => {
    enqueueExternalLaunch(request)
  }))
  try {
    for (const request of await PendingExternalLaunches()) enqueueExternalLaunch(request)
  } catch {
    // 外部集成是可选能力，不影响正常启动和已有连接。
  }
  try {
    info.value = await Info()
  } catch {
    // Cosmetic only.
  }
  await loadSettings()
  await refresh()

  eventOffs.push(EventsOn('app:shortcut', handleAppShortcut))
  eventOffs.push(watch(
    pureTerm,
    (enabled) => void SetNativeShortcutsEnabled(!enabled).catch(() => {}),
    { immediate: true },
  ))

  eventOffs.push(EventsOn('session:closed', handleSessionClosed))
  eventOffs.push(EventsOn('session:hostkey', (event: HostKeyEvent) => {
    if (event.status === 'mismatch') toast('error', event.message)
    else if (event.status === 'added') toast('info', `首次连接，已记录主机指纹 ${event.fingerprint}`)
    else if (event.status === 'unverified') toast('info', '已连接（未校验主机指纹）')
  }))
  eventOffs.push(EventsOn('session:auth-prompt', (event: AuthPromptEvent) => {
    if (!event?.id || authPrompts.value.some((prompt) => prompt.id === event.id)) return
    authPrompts.value = [...authPrompts.value, event]
  }))
  eventOffs.push(EventsOn('session:auth-prompt-done', (id: string) => removeAuthPrompt(id)))
  eventOffs.push(EventsOn('session:cwd', (event: CwdEvent) => {
    for (const tab of tabs.value) {
      if (tab.panes.includes(event.sessionID)) tab.cwd = event.path
    }
  }))
  eventOffs.push(EventsOn('session:recording', toggleRecordingEvent))
  eventOffs.push(EventsOn('tunnel:status', (event: TunnelStatusEvent) => {
    if (event.state === 'error') toast('error', `隧道「${event.name}」启动失败：${event.message}`)
  }))

  eventOffs.push(EventsOn('sftp:root', (event: { sessionID: string; ok?: string; error?: string }) => {
    const title = tabs.value.find((t) => t.panes.includes(event.sessionID))?.title ?? '会话'
    if (event.error) {
      toast('error', `${title} SFTP 提权失败：${event.error}`)
      return
    }
    sudoSessions.value = { ...sudoSessions.value, [event.sessionID]: true }
    rootKey.value++
    toast('info', `${title} 已以 root 权限管理文件`)
  }))

  // Native file drop (enabled in main.go via DragAndDrop.EnableFileDrop).
  OnFileDrop((x: number, y: number, paths: string[]) => {
    void handleFileDrop(x, y, paths)
  }, true)

  // A webview reload keeps Go alive, so re-attach to sessions still running.
  try {
    const live = await Sessions()
    for (const session of live) {
      const asset = assets.value.find((a) => a.id === session.assetID)
      tabs.value.push({
        id: session.id,
        assetId: session.assetID,
        title: session.title,
        host: asset?.host ?? session.host,
        panes: [session.id],
        layout: 'single',
        cwd: asset?.initPath ?? '',
        recording: session.recording,
        recPath: '',
        sftpOpen: Boolean(asset?.enableSftp && !asset?.enabledPureTerm),
      })
    }
    if (tabs.value.length) {
      activeTabId.value = tabs.value[0].id
      focusedPane.value = tabs.value[0].panes[0]
    }
  } catch {
    // Nothing to restore.
  }

  void runSelfTest()
})

function handleSystemThemeChange(event: MediaQueryListEvent) {
  systemDark.value = event.matches
}

async function runSelfTest() {
  let request: model.SelfTest
  try {
    request = await SelfTest()
  } catch {
    return
  }
  if (!request?.enabled) return
  const { executeSelfTest } = await import('./lib/selfTest')
  await executeSelfTest(request, {
    assets: () => assets.value,
    openAsset: (asset) => openAsset(asset),
    focusedPane: () => focusedPane.value,
    paneApi,
    activeTab: () => activeTab.value,
    sftpPanel: () => sftpRef.value,
    uploadDir,
    handleFileDrop,
  })
}
</script>

<template>
  <div ref="appShellRef" class="app" :class="{ 'has-sessions': tabs.length > 0, 'sidebar-collapsed': sidebarCollapsed, 'env-prod-active': activeEnvironment === 'prod', 'env-test-active': activeEnvironment === 'test' }">
    <div class="app-ambient-mesh" aria-hidden="true"></div>
    <LensIntro :version="info?.version" :logo-src="hexShellLogo" />

    <header class="tabs session-tabs">
      <div class="topbar-brand">
        <img class="logo" :src="hexShellLogo" alt="" width="24" height="26" aria-hidden="true" />
        <div class="brand-line">
          <span class="brand-name">HexShell</span>
          <span v-if="info?.version" class="brand-version metal-badge">v{{ info.version }}</span>
        </div>
        <button
          type="button"
          class="sidebar-collapse-btn"
          :title="sidebarCollapsed ? '展开侧边栏' : '收起侧边栏'"
          :aria-label="sidebarCollapsed ? '展开侧边栏' : '收起侧边栏'"
          @click="toggleSidebar"
        >
          <PanelLeftOpen v-if="sidebarCollapsed" :size="15" />
          <PanelLeftClose v-else :size="15" />
        </button>
      </div>
      <div class="session-tab-list" role="tablist" aria-label="会话标签">
        <div
          v-for="tab in tabs"
          :key="tab.id"
          class="tab"
          :class="[
            { active: tab.id === activeTabId },
            tabEnvironment(tab) ? `env-${tabEnvironment(tab)}` : '',
          ]"
          role="tab"
          :aria-selected="tab.id === activeTabId"
          :tabindex="tab.id === activeTabId ? 0 : -1"
          aria-haspopup="menu"
          :title="`${tab.title}${envBadgeShort(tabEnvironment(tab)) ? ` · ${envLabel(tabEnvironment(tab))}` : ''} · 右键管理会话`"
          @click="activateTab(tab)"
          @contextmenu.prevent.stop="openTabContextMenu($event, tab)"
          @keydown="openTabContextMenuFromKeyboard($event, tab)"
        >
          <span class="tab-state" :class="{ connecting: tab.connecting, closed: !tab.connecting && !tabHasLivePane(tab) }"></span>
          <span v-if="envBadgeShort(tabEnvironment(tab))" class="tab-env-badge" :class="`env-${tabEnvironment(tab)}`">{{ envBadgeShort(tabEnvironment(tab)) }}</span>
          <span class="tab-title">{{ tab.title }}</span>
          <button class="tab-close" title="关闭" aria-label="关闭会话" @click.stop="requestCloseTab(tab)"><X :size="12" /></button>
        </div>
        <div v-if="!tabs.length" class="tab-empty"><LayoutDashboard :size="14" />工作台<span class="workspace-tab-label">概览</span></div>
      </div>
      <!-- Keep the new-connection button outside the scrollable tab list: when
           many sessions overflow the strip it must stay clickable instead of
           scrolling out of view with the tabs. -->
      <button class="new-tab" title="新建连接" aria-label="新建连接" @click="startCreate"><Plus :size="15" /></button>
      <div class="tabs-spacer window-drag-region" aria-hidden="true"></div>
      <div v-if="tabs.length" class="tabs-count">{{ allPanes.length }} 个会话</div>
      <div v-if="activeTab && !activeTab.connecting && !activeTab.connectError" class="session-tools">
        <button
          class="window-tool session-tool"
          :class="{
            on: broadcastOpen || broadcastTargets.length > 1,
            'is-pill is-warning': broadcastTargets.length > 1,
          }"
          :title="broadcastTargets.length > 1 ? `输入广播已开启（${broadcastTargets.length} 个会话）` : '输入广播'"
          aria-label="输入广播"
          @click="broadcastOpen = !broadcastOpen"
        >
          <RadioTower :size="15" />
          <span v-if="broadcastTargets.length > 1" class="tool-pill-label">广播 {{ broadcastTargets.length }}</span>
        </button>
        <button
          v-if="isRootSftpActive && !pureTerm"
          class="window-tool session-tool is-pill is-danger"
          title="当前会话的 SFTP 已提权至 Root 模式"
          aria-label="Root 文件权限已开启"
          @click="activeTab.sftpOpen = true"
        >
          <ShieldAlert :size="14" />
          <span class="tool-pill-label">Root</span>
        </button>
        <button
          v-if="!pureTerm"
          class="window-tool session-tool transfer-toolbar-btn"
          :class="{ on: transferState.open, 'has-running': transferState.running > 0 }"
          :title="transferState.running > 0 ? `文件传输（${transferState.running} 项进行中）` : transferState.total > 0 ? `文件传输（共 ${transferState.total} 条记录）` : '上传与传输任务'"
          aria-label="上传与传输任务"
          @click="toggleTransferDialog"
        >
          <FileUp :size="15" />
          <span v-if="transferState.running > 0" class="transfer-toolbar-badge">{{ transferState.running }}</span>
          <span v-else-if="transferState.total > 0" class="transfer-toolbar-dot" aria-hidden="true"></span>
        </button>
        <button
          v-if="!pureTerm"
          class="window-tool session-tool"
          :class="{ on: activeTab.sftpOpen }"
          :title="activeTab.sftpOpen ? '收起 SFTP 文件栏' : '展开 SFTP 文件栏'"
          aria-label="显示或隐藏 SFTP"
          @click="activeTab.sftpOpen = !activeTab.sftpOpen"
        ><PanelRight :size="15" /></button>
        <button
          ref="quickButtonRef"
          class="window-tool session-tool"
          :class="{ on: quickMenuOpen }"
          title="快捷命令"
          aria-label="快捷命令"
          aria-haspopup="menu"
          :aria-expanded="quickMenuOpen"
          @click="toggleQuickMenu"
        ><Zap :size="15" /></button>
        <button class="window-tool session-tool" title="命令历史" aria-label="命令历史" @click="historyOpen = true"><History :size="15" /></button>
        <button
          class="window-tool session-tool record-action"
          :class="{ on: activeTab.recording, 'is-pill is-danger': activeTab.recording }"
          :title="activeTab.recording ? '结束记录终端日志' : '记录终端日志'"
          :aria-label="activeTab.recording ? '结束记录' : '记录终端日志'"
          @click="toggleRecording"
        >
          <span v-if="activeTab.recording" class="record-pulse" aria-hidden="true"></span>
          <CircleDot v-else :size="15" />
          <span v-if="activeTab.recording" class="tool-pill-label">录制 {{ recordingElapsed(activeTab) }}</span>
        </button>
        <button
          ref="sessionMoreButtonRef"
          class="window-tool session-tool"
          :class="{ on: sessionMenuOpen }"
          title="更多会话操作"
          aria-label="更多会话操作"
          aria-haspopup="menu"
          :aria-expanded="sessionMenuOpen"
          @click="toggleSessionMenu"
        ><EllipsisVertical :size="16" /></button>
      </div>
      <span class="session-tool-separator"></span>
      <button class="window-tool theme-toggle" :title="resolvedTheme === 'dark' ? '切换浅色外观' : '切换深色外观'" :aria-label="resolvedTheme === 'dark' ? '切换浅色外观' : '切换深色外观'" :disabled="!settingsLoaded || themeSaving" @click="toggleTheme($event)"><Transition name="theme-icon" mode="out-in"><Sun v-if="resolvedTheme === 'dark'" key="sun" :size="16" /><Moon v-else key="moon" :size="16" /></Transition></button>
      <button class="window-tool" title="设置" aria-label="设置" @click="settingsOpen = true"><SettingsIcon :size="16" /></button>
    </header>

    <div v-if="runtimeUnavailable" class="runtime-banner" role="alert">
      界面预览 · 连接服务器和保存配置请使用 HexShell 桌面应用。
    </div>

    <div class="workspace-shell">
      <aside class="sidebar glass-specular" aria-label="连接资产">

      <div class="search-wrap beam-border">
        <Search :size="14" />
        <input ref="connectionSearchInput" v-model="search" class="search" aria-label="搜索连接" placeholder="搜索连接/主机/IP" />
        <kbd class="search-shortcut">⌘ K</kbd>
      </div>

      <button class="btn primary sidebar-create" @click="startCreate"><Plus :size="16" />新建连接</button>

      <div class="side-actions" aria-label="连接操作">
        <button class="side-icon-btn" title="新建分类" aria-label="新建分类" @click="categoryOpen = true"><FolderPlus :size="17" /></button>
        <button class="side-icon-btn" title="导入连接" aria-label="导入连接" @click="importOpen = true"><Upload :size="17" /></button>
        <button class="side-icon-btn" title="导出连接" aria-label="导出连接" @click="exportAssets"><Download :size="17" /></button>
        <button
          class="side-icon-btn"
          :class="{ on: batchMode }"
          :title="batchMode ? '退出批量管理' : '批量管理连接'"
          :aria-label="batchMode ? '退出批量管理' : '批量管理连接'"
          @click="toggleBatchMode"
        ><SlidersHorizontal :size="16" /></button>
      </div>

      <section v-if="batchMode" class="batch-selection" aria-label="批量管理">
        <div class="batch-selection-head">
          <strong>已选择 {{ batchIds.length }} 项</strong>
          <button type="button" @click="toggleVisibleBatchAssets">
            {{ allVisibleBatchSelected ? '取消全选' : '全选当前' }}
          </button>
        </div>
        <div class="batch-selection-actions">
          <button type="button" class="btn ghost" :disabled="!batchIds.length" @click="openBatchEdit">
            <Pencil :size="13" />批量修改
          </button>
          <button type="button" class="btn ghost danger-outline" :disabled="!batchIds.length" @click="askBatchDelete">
            <Trash2 :size="13" />批量删除
          </button>
        </div>
      </section>

      <div class="list">
        <section class="sidebar-section quick-section">
          <button class="connections-heading" type="button" @click="quickCollapsed = !quickCollapsed">
            <ChevronRight v-if="quickCollapsed" :size="13" />
            <ChevronDown v-else :size="13" />
            <Star class="section-icon quick-icon" :size="16" />
            <span>快速连接</span>
            <span class="group-count">{{ quickAssets.length }}</span>
          </button>
          <div v-if="!quickCollapsed" class="group-assets quick-assets">
            <div
              v-for="asset in quickAssets"
              :key="`quick-${asset.id}`"
              class="asset compact-asset glass-specular"
              :class="{ selected: !batchMode && asset.id === selectedAsset, opening: !batchMode && asset.id === openingAssetId, 'env-prod': asset.environment === 'prod' }"
              :aria-busy="asset.id === openingAssetId"
              :role="batchMode ? undefined : 'button'"
              :tabindex="batchMode ? -1 : 0"
              @click="handleAssetAction(asset)"
              @dblclick="handleAssetDoubleClick(asset)"
              @keydown.enter.prevent="!$event.repeat && handleAssetAction(asset, true)"
              @keydown.space.prevent="!$event.repeat && handleAssetAction(asset, true)"
              :title="batchMode ? undefined : '单击选中，双击新建会话'"
            >
              <ChevronRight class="asset-chevron" :size="13" />
              <span class="asset-terminal-icon"><Terminal :size="15" /></span>
              <div class="asset-main"><div class="asset-name">{{ asset.name }}</div><div class="asset-sub">{{ asset.host }}:{{ asset.port }}</div></div>
              <span class="asset-user">{{ asset.user || '—' }}</span>
              <span class="dot" :style="{ background: asset.color || ENV_COLORS[asset.environment] || '#667085' }"></span>
            </div>
          </div>
        </section>

        <button class="connections-heading main-connections-heading" type="button" @click="toggleAllAssetGroups">
          <ChevronRight v-if="connectionsCollapsed" :size="13" />
          <ChevronDown v-else :size="13" />
          <Folder class="section-icon folder-icon" :size="16" />
          <span>我的连接</span>
          <span class="group-count">{{ filteredAssets.length }}</span>
        </button>
        <div v-if="!connectionsCollapsed" class="connection-groups">
          <section v-for="group in assetGroups" :key="group.key" class="asset-group">
            <button class="group-heading" type="button" @click="toggleAssetGroup(group.key)">
              <ChevronRight v-if="collapsedGroups[group.key]" :size="13" />
              <ChevronDown v-else :size="13" />
              <Folder :size="15" :class="['group-folder', group.custom ? 'custom' : `env-${group.assets[0]?.environment || 'none'}`]" />
              <span>{{ group.title }}</span>
              <span class="group-count">{{ group.assets.length }}</span>
            </button>
            <div v-if="!collapsedGroups[group.key]" class="group-assets">
              <div
                v-for="asset in group.assets"
                :key="asset.id"
                class="asset glass-specular"
                :class="{
                  selected: !batchMode && asset.id === selectedAsset,
                  'batch-selected': batchMode && batchIds.includes(asset.id),
                  opening: !batchMode && asset.id === openingAssetId,
                  'env-prod': asset.environment === 'prod',
                }"
                :aria-busy="asset.id === openingAssetId"
                :role="batchMode ? undefined : 'button'"
                :tabindex="batchMode ? -1 : 0"
                @click="handleAssetAction(asset)"
                @dblclick="handleAssetDoubleClick(asset)"
                @keydown.enter.prevent="!$event.repeat && handleAssetAction(asset, true)"
                @keydown.space.prevent="!$event.repeat && handleAssetAction(asset, true)"
                :title="batchMode ? undefined : '单击选中，双击新建会话'"
              >
                <input
                  v-if="batchMode"
                  class="batch-checkbox"
                  type="checkbox"
                  :checked="batchIds.includes(asset.id)"
                  :aria-label="`选择 ${asset.name}`"
                  @click.stop="toggleBatchAsset(asset.id)"
                />
                <span v-else class="asset-terminal-icon"><Terminal :size="15" /></span>
                <div class="asset-main">
                  <div class="asset-name">{{ asset.name }}</div>
                  <div class="asset-sub">
                    <span v-if="asset.id === openingAssetId" class="asset-status">连接中…</span>
                    <template v-else>{{ asset.host }}:{{ asset.port }}</template>
                  </div>
                </div>
                <span class="asset-user">{{ asset.user || '—' }}</span>
                <span class="dot" :style="{ background: asset.color || ENV_COLORS[asset.environment] || '#667085' }"></span>
                <div v-if="!batchMode" class="asset-side" @dblclick.stop @keydown.stop>
                  <button class="mini icon-only" title="编辑" @click.stop="startEdit(asset)"><Pencil :size="12" /></button>
                  <button class="mini icon-only" title="复制" @click.stop="duplicate(asset)"><Copy :size="12" /></button>
                  <button
                    class="mini icon-only"
                    :class="{ danger: confirming === asset.id }"
                    :title="confirming === asset.id ? '再点一次确认删除' : '删除'"
                    @click.stop="askDelete(asset)"
                  >
                    <Trash2 :size="12" />
                  </button>
                </div>
              </div>
            </div>
          </section>
        </div>
        <p v-if="assetsLoading" class="empty loading-state">
          正在读取连接…
        </p>
        <p v-else-if="!filteredAssets.length" class="empty">
          {{ assets.length ? '没有匹配的连接' : '还没有连接，点上面的「新建连接」开始。' }}
        </p>
      </div>

      <footer class="meta">
        <span class="meta-badge" :title="info?.knownHostsPath"><ShieldCheck :size="13" /></span>
        <span class="meta-link" :title="info?.knownHostsPath">指纹库</span>
        <span class="meta-path" :title="info?.knownHostsPath">{{ info?.knownHostsPath ? 'known_hosts 已启用' : '…' }}</span>
      </footer>
    </aside>

    <main class="main">

      <div v-if="broadcastOpen" class="broadcast-bar">
        <span class="bb-label">输入广播目标（键入的内容会同时发送到勾选的会话）</span>
        <label v-for="pane in allPanes" :key="pane.sessionId" class="bb-item">
          <input
            type="checkbox"
            :checked="broadcastTargets.includes(pane.sessionId)"
            @change="toggleBroadcastTarget(pane.sessionId)"
          />
          {{ pane.title }} · {{ pane.host }}
        </label>
        <button class="btn ghost" @click="broadcastTargets = []; broadcastOpen = false">全部关闭</button>
      </div>

      <div v-if="lastError" class="error-banner">
        <span class="eb-text">连接失败：{{ lastError }}</span>
        <button class="btn ghost" @click="lastError = ''">关闭</button>
      </div>

      <div class="body">
        <div class="panes" :class="activeEnvironment ? `env-${activeEnvironment}` : ''">
          <div
            v-for="tab in tabs"
            :key="tab.id"
            class="tab-panes"
            :class="[`layout-${tab.layout}`, { visible: tab.id === activeTabId }]"
          >
            <div
              v-for="pane in tab.panes"
              :key="pane"
              class="pane"
              :class="{ focused: pane === focusedPane }"
              @mousedown="focusPane(pane)"
            >
              <div v-if="tab.panes.length > 1" class="pane-bar">
                <div
                  class="pane-tab active"
                  tabindex="0"
                  aria-haspopup="menu"
                  :title="`${tab.title} · 右键管理当前窗格`"
                  @contextmenu.prevent.stop="openPaneContextMenu($event, tab, pane)"
                >
                  <span>{{ tab.title }}</span>
                  <button title="关闭窗格" @click.stop="closePane(tab, pane)"><X :size="11" /></button>
                </div>
                <button
                  class="pane-add"
                  :disabled="!tabCanSplit(tab)"
                  title="新建分屏"
                  @click.stop="split('h')"
                ><Plus :size="13" /></button>
                <span class="tabs-spacer"></span>
              </div>
              <div v-if="openingPanes[pane]" class="pane-connecting" role="status">
                <ThinkingOrb :size="44" />
                <strong>正在创建分屏</strong>
                <span>SSH 握手中，终端就绪后会自动显示</span>
              </div>
              <TerminalPane
                v-else
                :ref="(el: any) => setPaneRef(pane, el)"
                :session-id="pane"
                :active="tab.id === activeTabId"
                :font-family="settings.fontFamily"
                :font-size="settings.fontSize"
                :line-height="settings.lineHeight"
                :scrollback="settings.scrollback"
                :cursor-blink="settings.cursorBlink"
                :cursor-style="settings.cursorStyle"
                :rules="activeRules"
                :broadcast-ids="broadcastTargets"
                :confirm-multi-line-paste="settings.confirmMultiLinePaste"
                :copy-on-select="settings.copyOnSelect"
                :theme="resolvedTheme"
                :pure-term="pureTerm"
                :environment="tabEnvironment(tab)"
                :host-label="tab.title"
                @command="(cmd: string) => RecordHistory(tab.assetId, cmd).catch(() => {})"
                @notice="(msg: string) => toast('error', msg)"
                @feedback="(msg: string) => toast('info', msg)"
              />
              <div
                v-if="closedPanes[pane]"
                class="overlay session-ended-overlay"
                role="dialog"
                aria-modal="true"
                :aria-labelledby="`session-ended-title-${pane}`"
                @pointerdown.stop
                @mousedown.stop
                @click.stop
              >
                <div class="overlay-card">
                  <div :id="`session-ended-title-${pane}`" class="overlay-title">会话已结束</div>
                  <div class="overlay-reason">{{ closedPanes[pane] }}</div>
                  <div class="overlay-actions">
                    <button v-if="!tab.external" type="button" class="btn primary" @click="reconnectPane(tab, pane)">重新连接</button>
                    <button v-if="reconnectingPanes[pane]" type="button" class="btn ghost" @click="stopAutomaticReconnect(pane)">停止重连</button>
                    <button type="button" class="btn ghost" @click="closePane(tab, pane)">关闭窗格</button>
                  </div>
                </div>
              </div>
            </div>
          </div>

          <WorkspaceHome
            v-if="!tabs.length"
            :assets="assets"
            :loading="assetsLoading"
            :unavailable="runtimeUnavailable"
            @create="startCreate"
            @import="importOpen = true"
            @search="focusConnectionSearch"
            @connect="openAsset($event)"
            @commands="openQuickManager(false)"
            @settings="settingsOpen = true"
          />
          <div v-if="activeTab?.connecting" class="connection-state">
            <ThinkingOrb :size="56" />
            <h2>正在连接 {{ activeTab.title }}</h2>
            <p>{{ activeTab.host }} · SSH 握手中，请稍候</p>
            <button class="btn ghost" @click="closeTab(activeTab)">取消连接</button>
          </div>
          <div v-else-if="activeTab?.connectError" class="connection-state connection-failed">
            <div class="connection-mark" aria-hidden="true">!</div>
            <h2>连接失败</h2>
            <p>{{ activeTab.connectError }}</p>
            <div class="connection-actions">
              <button v-if="!activeTab.external" class="btn primary" @click="reconnectTab(activeTab)">重新连接</button>
              <button class="btn ghost" @click="closeTab(activeTab)">关闭</button>
            </div>
          </div>
        </div>

        <Transition name="sftp-dock">
          <div
            v-if="activeTab && activeTab.sftpOpen && focusedPane && !pureTerm"
            class="sftp-dock"
            :class="{ resizing: panelResizing }"
            :style="{ '--panel-width': `${panelWidth}px` }"
          >
            <div
              class="panel-splitter"
              title="拖动调整面板宽度"
              @mousedown="startPanelResize"
            ></div>
            <SftpPanel
              :key="`sftp-${rootKey}-${focusedPane}`"
              :ref="(el: any) => (sftpRef = el)"
              class="right-panel"
              :session-id="focusedPane"
              :asset-id="activeTab.assetId"
              :cwd="activeTab.cwd"
              :init-path="activeAsset?.initPath ?? ''"
              :local-dir="settings.sftpLocalDir"
              @close="activeTab.sftpOpen = false"
              @error="(msg: string) => toast('error', msg)"
              @notice="(msg: string) => toast('info', msg)"
              @deploy-jar="openJarDeploy"
              @transfer-state="(state) => (transferState = state)"
            />
          </div>
        </Transition>
      </div>

      <RemoteStatsRail
        v-if="showRemoteStatsRail"
        class="workspace-stats"
        :session-id="focusedPane"
        :active="true"
        :enabled="true"
        :collapsed="statsCollapsed"
        @toggle="statsCollapsed = !statsCollapsed"
      />
    </main>
    </div>

    <AssetEditor
      v-if="editorOpen"
      :asset="editing"
      :defaults="settings"
      @saved="onAssetSaved"
      @cancel="editorOpen = false"
    />
    <BatchEditDialog
      v-if="batchOpen"
      :ids="batchIds"
      @close="batchOpen = false"
      @done="onBatchEditDone"
    />
    <ImportDialog v-if="importOpen" @close="importOpen = false" @done="refresh" />
    <SettingsDialog v-if="settingsOpen" @close="settingsOpen = false" @saved="loadSettings" />
    <SessionContextMenus
      v-if="sessionMenuOpen || tabContextDescriptor"
      :session-menu-open="sessionMenuOpen"
      :session-anchor="sessionMoreButtonRef"
      :pure-term="pureTerm"
      :root-busy="rootBusy"
      :tab-menu="tabContextDescriptor"
      @close-session-menu="sessionMenuOpen = false"
      @session-action="runSessionMenuAction"
      @close-tab-menu="tabContextMenu = null"
      @tab-action="runTabContextAction"
    />
    <QuickCmdPopover
      v-if="quickMenuOpen"
      :anchor="quickButtonRef"
      :commands="quickList"
      :loading="quickLoading"
      :error="quickError"
      @close="quickMenuOpen = false"
      @run="runQuickCmd"
      @manage="openQuickManager"
      @retry="loadQuickCommands(true)"
    />
    <QuickCmdDialog
      v-if="quickOpen"
      :start-new="quickStartNew"
      @close="quickOpen = false"
      @saved="loadQuickCommands"
    />
    <ParamDialog v-if="paramCmd" :cmd="paramCmd" @submit="submitParams" @cancel="paramCmd = null" />
    <HistoryPopup
      v-if="historyOpen && activeTab"
      :asset-id="activeTab.assetId"
      @pick="pickHistory"
      @close="historyOpen = false"
    />
    <TunnelManager
      v-if="tunnelOpen"
      :assets="assets"
      :session-id="focusedPane"
      :asset-id="activeTab?.assetId ?? ''"
      @close="tunnelOpen = false"
      @changed="updateAssetTunnels"
    />
    <DeployJarDialog
      v-if="deployTarget"
      :session-id="deployTarget.sessionId"
      :host="deployTarget.host"
      :initial-dir="deployTarget.dir"
      :initial-jar="deployTarget.jar"
      @close="deployTarget = null"
    />
    <AuthPromptDialog
      v-if="activeAuthPrompt"
      :prompt="activeAuthPrompt"
      :busy="authPromptBusy"
      :error="authPromptError"
      @submit="submitAuthPrompt"
      @cancel="cancelAuthPrompt"
    />
    <ExternalLaunchDialog
      v-if="activeExternalLaunch"
      :request="activeExternalLaunch"
      :busy="externalLaunchBusy"
      :error="externalLaunchError"
      @connect="connectExternalLaunch"
      @cancel="cancelExternalLaunch"
      @diagnostic="openExternalDiagnostic"
    />

    <WorkspaceActionModals
      v-if="categoryOpen || batchCmdOpen || batchDeleteOpen || closeConfirmTab"
      :category-open="categoryOpen"
      :category-saving="categorySaving"
      :category-error="categoryError"
      :batch-cmd-open="batchCmdOpen"
      :broadcast-count="broadcastTargets.length"
      :batch-targets-need-guard="batchTargetsNeedGuard"
      :batch-delete-open="batchDeleteOpen"
      :batch-delete-assets="batchSelectedAssets"
      :batch-deleting="batchDeleting"
      :batch-delete-error="batchDeleteError"
      :close-confirm-title="closeConfirmTab?.title ?? ''"
      @close-category="categoryOpen = false; categoryError = ''"
      @create-category="createCategory"
      @close-batch-cmd="batchCmdOpen = false"
      @send-batch-cmd="sendBatchCommand"
      @close-batch-delete="batchDeleteOpen = false"
      @confirm-batch-delete="confirmBatchDelete"
      @cancel-close-tab="closeConfirmTab = null"
      @confirm-close-tab="confirmCloseTabAction"
    />

    <TransitionGroup name="toast-pop" tag="div" class="toasts">
      <div v-for="t in toasts" :key="t.id" class="toast" :class="t.kind">{{ t.text }}</div>
    </TransitionGroup>
  </div>
</template>

<style scoped>
.side-actions {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 7px;
}
.side-icon-btn {
  width: 100%;
  height: 36px;
  display: inline-grid;
  place-items: center;
  padding: 0;
  color: var(--muted-strong);
  background: color-mix(in srgb, var(--panel-2) 78%, transparent);
  border: 1px solid var(--border);
  border-radius: 9px;
  cursor: pointer;
  transition: color 0.12s, background 0.12s, border-color 0.12s, transform 0.12s;
}
.side-icon-btn:hover,
.side-icon-btn:focus-visible {
  color: var(--text);
  background: var(--surface-hover);
  border-color: var(--border-strong);
}
.side-icon-btn:active { transform: translateY(1px); }
.side-icon-btn.on {
  color: var(--accent);
  background: var(--accent-soft);
  border-color: var(--accent);
}
.side-actions .btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
}
.create-connection {
  width: 100%;
  min-height: 42px;
  font-size: 13px;
  border-radius: 8px;
  box-shadow: 0 5px 14px rgba(22, 119, 255, 0.18);
}
.side-row {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 6px;
}
.side-row .btn {
  min-width: 0;
  min-height: 32px;
  padding: 6px 4px;
  gap: 4px;
  font-size: 10.5px;
}
.side-row .btn.on {
  color: var(--accent);
  background: var(--accent-soft);
  border-color: var(--accent);
}
.search-wrap {
  display: flex;
  align-items: center;
  gap: 7px;
  min-height: 36px;
  padding: 0 9px;
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  color: var(--muted);
}
.search-shortcut {
  flex: 0 0 auto;
  min-width: 38px;
  padding: 4px 6px;
  border: 1px solid var(--border);
  border-radius: 6px;
  color: var(--muted);
  background: var(--panel-2);
  font: 11px/1 var(--ui-font);
  text-align: center;
}
.batch-selection {
  flex: 0 0 auto;
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 9px;
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
}
.batch-selection-head {
  min-height: 20px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.batch-selection-head strong {
  color: var(--text);
  font-size: 11.5px;
  font-weight: 600;
}
.batch-selection-head button {
  padding: 2px 0;
  color: var(--accent);
  background: transparent;
  border: 0;
  font-size: 10.5px;
  cursor: pointer;
}
.batch-selection-actions {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 6px;
}
.batch-selection-actions .btn {
  min-width: 0;
  min-height: 30px;
  padding: 5px 7px;
  font-size: 11px;
}
.batch-selection-actions .danger-outline:not(:disabled) {
  color: var(--danger);
  border-color: var(--danger-border);
}
.batch-selection-actions .danger-outline:hover:not(:disabled) {
  background: var(--danger-soft);
}
.search {
  flex: 1;
  min-width: 0;
  background: transparent;
  border: 0;
  color: var(--text);
  padding: 7px 0;
  font-size: 12px;
  outline: none;
}
.search-wrap:focus-within {
  border-color: var(--accent);
  box-shadow: 0 0 0 3px var(--accent-soft);
}
.search-filter {
  flex: 0 0 auto;
}

.session-tools {
  flex: 0 0 auto;
  align-self: center;
  display: flex;
  align-items: center;
  gap: 5px;
}
.session-tool.on {
  color: var(--accent);
  background: var(--accent-soft);
}
.session-tool:disabled {
  opacity: 0.42;
  cursor: default;
}
.session-tool.is-pill {
  width: auto !important;
  flex: 0 0 auto !important;
  padding: 0 9px;
  gap: 5px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}
.session-tool.is-pill.is-danger {
  color: var(--danger);
  background: var(--danger-soft);
  border: 1px solid var(--danger-border);
}
.session-tool.is-pill.is-warning {
  color: var(--warning-text);
  background: var(--warning-bg);
  border: 1px solid var(--warning-border);
}
.tool-pill-label {
  line-height: 1;
}
.record-pulse {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--danger);
  box-shadow: 0 0 0 0 color-mix(in srgb, var(--danger) 55%, transparent);
  animation: recordPulse 1.5s ease-out infinite;
}
@keyframes recordPulse {
  0% { box-shadow: 0 0 0 0 color-mix(in srgb, var(--danger) 55%, transparent); }
  70% { box-shadow: 0 0 0 6px transparent; }
  100% { box-shadow: 0 0 0 0 transparent; }
}
.session-tool-separator {
  flex: 0 0 1px;
  width: 1px;
  height: 18px;
  align-self: center;
  margin: 0 3px;
  background: var(--border);
}

.asset.batch-selected {
  background: var(--accent-soft);
  border-color: rgba(47, 143, 255, 0.48);
}
.batch-checkbox {
  width: 16px;
  height: 16px;
  flex: 0 0 16px;
  margin: 0;
  accent-color: var(--accent);
  cursor: pointer;
}

.broadcast-bar {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  padding: 7px 10px;
  background: var(--accent-soft);
  border-bottom: 1px solid var(--border-strong);
  font-size: 11.5px;
  color: var(--muted);
}
.bb-label {
  color: var(--accent);
}
.bb-item {
  display: flex;
  align-items: center;
  gap: 5px;
  color: var(--text);
}

.body {
  flex: 1;
  display: flex;
  min-height: 0;
  min-width: 0;
  position: relative;
}

/* A toast vanishes after a few seconds; this keeps the failure on screen until
   the user acknowledges it. */
.error-banner {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 7px 10px;
  background: var(--danger-bg);
  border-bottom: 1px solid var(--danger-border);
  color: var(--danger-text);
  font-size: 11.5px;
}

.runtime-banner {
  padding: 9px 12px;
  background: var(--warning-bg);
  border-bottom: 1px solid var(--warning-border);
  color: var(--warning-text);
  font-size: 12px;
  line-height: 1.5;
}
.eb-text {
  flex: 1;
  word-break: break-all;
}
.panes {
  position: relative;
  flex: 1;
  min-height: 0;
  background: var(--surface-terminal);
}
.tab-panes {
  position: absolute;
  inset: 0;
  display: none;
}
.tab-panes.visible {
  display: flex;
}
.layout-single {
  flex-direction: column;
}
.layout-h {
  flex-direction: row;
}
.layout-v {
  flex-direction: column;
}
.pane {
  position: relative;
  flex: 1;
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  border: 1px solid transparent;
}
.pane-bar {
  flex: 0 0 32px;
  min-height: 32px;
  display: flex;
  align-items: flex-end;
  gap: 4px;
  padding: 4px 7px 0;
  background: var(--surface-pane-bar);
  border-bottom: 1px solid var(--border);
}
.pane-tab {
  height: 27px;
  min-width: 150px;
  max-width: 240px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 0 8px;
  color: var(--muted-strong);
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-bottom-color: var(--panel-2);
  border-radius: 5px 5px 0 0;
  font-size: 10.5px;
}
.pane-tab button,
.pane-add {
  border: 0;
  background: transparent;
  color: var(--muted);
  display: grid;
  place-items: center;
  cursor: pointer;
}
.pane-tab button:hover,
.pane-add:hover {
  color: var(--text);
}
.pane-tab button:active:not(:disabled),
.pane-add:active:not(:disabled) {
  color: var(--accent);
  background: var(--accent-soft);
}
.pane-add {
  width: 26px;
  height: 26px;
  align-self: center;
  border-radius: var(--radius-sm);
}
.pane-add:disabled {
  opacity: 0.4;
  cursor: default;
}
.pane :deep(.term-wrap) {
  flex: 1;
  min-height: 0;
}
.layout-h .pane + .pane {
  border-left-color: var(--border);
}
.layout-v .pane + .pane {
  border-top-color: var(--border);
}
.pane.focused {
  border-color: rgba(76, 154, 255, 0.5);
}
.pane-connecting {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 9px;
  padding: 24px;
  color: var(--text);
  background: var(--surface-terminal);
  text-align: center;
}
.pane-connecting .connection-spinner {
  width: 24px;
  height: 24px;
}
.pane-connecting strong {
  font-size: 13px;
  font-weight: 600;
}
.pane-connecting span {
  color: var(--muted);
  font-size: 11.5px;
  line-height: 1.6;
}
.connection-state {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 9px;
  background: var(--surface-terminal);
  color: var(--text);
  text-align: center;
}
.connection-state h2 {
  margin: 4px 0 0;
  font-size: 16px;
  font-weight: 600;
}
.connection-state p {
  max-width: min(560px, 80%);
  margin: 0 0 8px;
  color: var(--muted);
  line-height: 1.6;
  word-break: break-word;
}
.connection-spinner {
  width: 28px;
  height: 28px;
  border: 3px solid var(--border-strong);
  border-top-color: var(--accent);
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}
.connection-mark {
  width: 28px;
  height: 28px;
  display: grid;
  place-items: center;
  border-radius: 50%;
  background: var(--danger-soft);
  color: var(--danger);
  font-weight: 700;
}
.connection-actions {
  display: flex;
  gap: 8px;
}
.right-panel {
  min-width: 280px;
  max-width: min(840px, calc(100% - 370px));
  overflow: hidden;
}

.panel-splitter {
  position: relative;
  width: 5px;
  flex: 0 0 5px;
  cursor: col-resize;
  background: transparent;
  /* The focused terminal/panel boundary already provides the visual divider.
     A second rule here appeared as an extra vertical line beside the arrow. */
  border-left: 0;
  transition: background 0.12s;
  z-index: 5;
}
.panel-splitter:hover {
  background: var(--accent-soft);
}

@media (max-width: 980px) {
  .sidebar {
    width: 232px;
    min-width: 232px;
  }

  .side-row {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .side-row .btn {
    min-height: 30px;
    font-size: 11px;
  }

  .brand-sub,
  .meta {
    display: none;
  }

  .right-panel {
    min-width: 240px;
  }

}

@media (max-width: 720px) {
  .sidebar {
    width: 204px;
    min-width: 204px;
    padding-inline: 8px;
  }

  .brand {
    padding-inline: 3px;
  }

  .asset {
    padding-inline: 7px;
  }

  .asset-side .badge {
    display: none;
  }

  .tabs-count {
    display: none;
  }

  .right-panel {
    position: static;
    width: 100% !important;
    min-width: 0;
    max-width: 100%;
    height: 100%;
    box-shadow: -12px -8px 30px rgba(0, 0, 0, 0.28);
  }

  .panel-splitter {
    display: none;
  }
}
</style>
