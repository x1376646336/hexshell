<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { CheckCircle2, LoaderCircle, PlugZap, X, XCircle, Server, Waypoints, ShieldCheck, Braces, SlidersHorizontal, KeyRound } from 'lucide-vue-next'
import WorkbenchHeading from './WorkbenchHeading.vue'
import { model } from '../../wailsjs/go/models'
import { Assets, DeleteTunnel, SaveAsset, SaveTunnel, TestAsset } from '../../wailsjs/go/main/App'
import { errorText } from '../lib/api'
import { useDropletIndicator } from '../lib/motion'

const props = defineProps<{
  asset: model.Asset | null
  defaults?: model.Settings | null
}>()
const emit = defineEmits<{ (e: 'saved', asset: model.Asset): void; (e: 'cancel'): void }>()

type TabKey = 'basic' | 'tunnel' | 'proxy' | 'env' | 'advanced'

interface EnvRow {
  key: string
  value: string
}

interface TunnelDraft {
  id: string
  name: string
  type: string
  bindIp: string
  bindPort: number
  targetHost: string
  targetPort: number
  autoStart: boolean
  disabled: boolean
  note: string
  color: string
}

interface FieldErrors {
  name?: string
  host?: string
  port?: string
  user?: string
  privateKeyPath?: string
  proxyHost?: string
  proxyPort?: string
  proxyTimeout?: string
  proxySshId?: string
  timeout?: string
  heartbeat?: string
  expiry?: string
  tunnelName?: string
  tunnelBindIp?: string
  tunnelBindPort?: string
  tunnelTargetHost?: string
  tunnelTargetPort?: string
}

interface FormState {
  id: string
  name: string
  host: string
  port: number
  user: string
  authType: string
  enableInteractiveAuth: boolean
  secret: string
  privateKeyPath: string
  jumpPrivateKeyPath: string
  agentSocket: string
  color: string
  environment: string
  category: string
  note: string
  proxyMethod: string
  proxyHost: string
  proxyPort: number
  proxyUser: string
  proxySecret: string
  proxyTimeout: number
  proxySshId: string
  jumpSecret: string
  envVars: EnvRow[]
  terminalType: string
  charset: string
  heartbeat: number
  timeout: number
  initialCommand: string
  workDir: string
  enabledEnhanced: boolean
  enabledPureTerm: boolean
  enableSftp: boolean
  enableLog: boolean
  enableZmodem: boolean
  enableTrzsz: boolean
  enableX11: boolean
  sftpRoot: boolean
  initPath: string
  sftpCommand: string
  verifyHostKey: boolean
  expiry: string
  clearSecret: boolean
}

const TABS: { key: TabKey; label: string; description: string; icon: typeof Server }[] = [
  { key: 'basic', label: '标准', description: '身份与认证', icon: Server },
  { key: 'tunnel', label: '隧道', description: '端口转发规则', icon: Waypoints },
  { key: 'proxy', label: '代理', description: '网络与跳板', icon: ShieldCheck },
  { key: 'env', label: '环境变量', description: '会话运行环境', icon: Braces },
  { key: 'advanced', label: '高级', description: '终端与传输', icon: SlidersHorizontal },
]

const AUTH_TYPES: { value: string; label: string }[] = [
  { value: 'password', label: '密码' },
  { value: 'privateKey', label: '私钥' },
  { value: 'agent', label: 'ssh-agent' },
  { value: 'none', label: '不验证' },
]

const ENVIRONMENTS: { value: string; label: string }[] = [
  { value: 'none', label: '无' },
  { value: 'auto', label: '自动' },
  { value: 'dev', label: '开发' },
  { value: 'test', label: '测试' },
  { value: 'prod', label: '生产' },
]

const CHARSETS: { value: string; label: string }[] = [
  { value: 'auto', label: '自动（跟随服务器）' },
  { value: 'UTF-8', label: 'UTF-8' },
  { value: 'GB18030', label: 'GB18030（中文）' },
  { value: 'GBK', label: 'GBK' },
  { value: 'BIG5', label: 'BIG5（繁体）' },
  { value: 'ISO-8859-1', label: 'ISO-8859-1' },
]

function normalizeCharsetOption(value?: string): string {
  const clean = (value ?? '').trim()
  if (!clean) return 'auto'
  const matched = CHARSETS.find((item) => item.value.toLowerCase() === clean.toLowerCase())
  return matched ? matched.value : clean
}

const PROXY_METHODS: { value: string; label: string }[] = [
  { value: 'none', label: '无' },
  { value: 'http', label: 'HTTP' },
  { value: 'https', label: 'HTTPS' },
  { value: 'socks5', label: 'SOCKS5' },
  { value: 'ssh', label: 'SSH跳板' },
]

const TUNNEL_TYPES: { value: string; label: string }[] = [
  { value: 'local', label: '本地' },
  { value: 'remote', label: '远程' },
  { value: 'localSocks5', label: '本地SOCKS5' },
  { value: 'remoteSocks5', label: '远程SOCKS5' },
]

const TERMINAL_TYPES = [
  'xterm-256color',
  'xterm',
  'screen-256color',
  'tmux-256color',
  'vt100',
  'linux',
  'ansi',
]

const SOCKS5_TYPES = ['localSocks5', 'remoteSocks5']

function emptyForm(): FormState {
  return {
    id: '',
    name: '',
    host: '',
    port: 22,
    user: '',
    authType: 'password',
    enableInteractiveAuth: false,
    secret: '',
    privateKeyPath: '',
    jumpPrivateKeyPath: '',
    agentSocket: '',
    color: '#4c9aff',
    environment: 'none',
    category: '',
    note: '',
    proxyMethod: 'none',
    proxyHost: '',
    proxyPort: 0,
    proxyUser: '',
    proxySecret: '',
    proxyTimeout: 12,
    proxySshId: '',
    jumpSecret: '',
    envVars: [],
    terminalType: 'xterm-256color',
    charset: 'auto',
    heartbeat: 0,
    timeout: 12,
    initialCommand: '',
    workDir: '',
    enabledEnhanced: false,
    enabledPureTerm: false,
    enableSftp: true,
    enableLog: false,
    enableZmodem: false,
    enableTrzsz: false,
    enableX11: false,
    sftpRoot: false,
    initPath: '',
    sftpCommand: '',
    verifyHostKey: true,
    expiry: '',
    clearSecret: false,
  }
}

function emptyTunnelDraft(): TunnelDraft {
  return {
    id: '',
    name: '',
    type: 'local',
    bindIp: '127.0.0.1',
    bindPort: 0,
    targetHost: '',
    targetPort: 0,
    autoStart: false,
    disabled: false,
    note: '',
    color: '',
  }
}

const form = reactive<FormState>(emptyForm())
const fieldErrors = reactive<FieldErrors>({})
const tab = ref<TabKey>('basic')
const navTrackRef = ref<HTMLElement | null>(null)
const { indicatorStyle: navIndicatorStyle, flowing: navFlowing } = useDropletIndicator(
  navTrackRef,
  () => tab.value,
  '.studio-nav-button.active',
  'both',
)

const tunnels = ref<model.Tunnel[]>([])
const tunnelEditing = ref(false)
const tunnelDraft = reactive<TunnelDraft>(emptyTunnelDraft())
const tunnelError = ref('')
const tunnelSaving = ref(false)
const confirmTunnel = ref('')

const hasSecret = ref(false)
const proxyHasSecret = ref(false)

const saving = ref(false)
const testing = ref(false)
const error = ref('')
const test = ref<model.ConnectTest | null>(null)

const jumpOptions = ref<model.Asset[]>([])
const jumpError = ref('')

const isEdit = computed(() => form.id !== '')
const isSocks5Draft = computed(() => SOCKS5_TYPES.includes(tunnelDraft.type))
const needsProxyEndpoint = computed(
  () => form.proxyMethod === 'http' || form.proxyMethod === 'https' || form.proxyMethod === 'socks5',
)

const secretHint = computed(() => {
  if (hasSecret.value) return '已保存，留空表示不修改'
  if (form.authType === 'privateKey') return '私钥未加密时留空；填写后写入 macOS 钥匙串'
  return '将写入 macOS 钥匙串，不落盘明文'
})

const proxySecretHint = computed(() =>
  proxyHasSecret.value ? '已保存，留空表示不修改' : '将写入 macOS 钥匙串',
)

const jumpSecretHint = computed(() =>
  isEdit.value ? '已保存过则留空表示不修改' : '跳板机私钥的口令，未加密时留空',
)

const title = computed(() => (isEdit.value ? '编辑连接' : '新建连接'))
const testDetail = computed(() => {
  if (error.value) return error.value
  if (!test.value) return '仅验证 SSH 握手与认证，不会打开终端'

  const result = test.value
  return [
    result.message,
    result.serverVersion ? `服务端版本：${result.serverVersion}` : '',
    result.fingerprint ? `主机指纹：${result.fingerprint}` : '',
    result.expectedKey ? `已保存指纹：${result.expectedKey}` : '',
    result.presentedKey ? `本次指纹：${result.presentedKey}` : '',
  ]
    .filter(Boolean)
    .join('\n')
})

/** Coerce whatever an <input type="number"> left in the model into a number. */
function num(value: unknown, fallback = 0): number {
  if (typeof value === 'number') return Number.isFinite(value) ? value : fallback
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    if (Number.isFinite(parsed)) return parsed
  }
  return fallback
}

function newLocalID(): string {
  const c = globalThis.crypto as { randomUUID?: () => string } | undefined
  if (c && typeof c.randomUUID === 'function') return c.randomUUID()
  return `tun-${Date.now().toString(16)}-${Math.floor(Math.random() * 0xffffff).toString(16)}`
}

function setTab(key: TabKey) {
  tab.value = key
  if (key === 'proxy') void loadJumpOptions()
  if (key !== 'tunnel') {
    tunnelEditing.value = false
    tunnelError.value = ''
  }
}

function clearFieldErrors() {
  for (const key of Object.keys(fieldErrors) as (keyof FieldErrors)[]) delete fieldErrors[key]
}

function tunnelTypeLabel(value: string): string {
  return TUNNEL_TYPES.find((t) => t.value === value)?.label ?? value
}

function load(asset: model.Asset | null) {
  const next = emptyForm()
  if (asset) {
    const proxy = asset.proxy
    next.id = asset.id ?? ''
    next.name = asset.name ?? ''
    next.host = asset.host ?? ''
    next.port = asset.port || 22
    next.user = asset.user ?? ''
    next.authType = asset.authType || 'password'
    next.enableInteractiveAuth = asset.enableInteractiveAuth ?? false
    next.privateKeyPath = asset.privateKeyPath ?? ''
    next.jumpPrivateKeyPath = asset.jumpPrivateKeyPath ?? ''
    next.agentSocket = asset.agentSocket ?? ''
    next.color = asset.color || '#4c9aff'
    next.environment = asset.environment || 'none'
    next.category = asset.category ?? ''
    next.note = asset.note ?? ''
    next.proxyMethod = proxy?.method || 'none'
    next.proxyHost = proxy?.host ?? ''
    next.proxyPort = proxy?.port ?? 0
    next.proxyUser = proxy?.user ?? ''
    next.proxyTimeout = proxy?.timeout ?? 12
    next.proxySshId = proxy?.sshId ?? ''
    next.envVars = (asset.envVars ?? []).map((v) => ({ key: v.key ?? '', value: v.value ?? '' }))
    next.terminalType = asset.terminalType || 'xterm-256color'
    next.charset = normalizeCharsetOption(asset.charset)
    next.heartbeat = asset.heartbeat ?? 0
    next.timeout = asset.timeout || 12
    next.initialCommand = asset.initialCommand ?? ''
    next.workDir = asset.workDir ?? ''
    next.enabledEnhanced = asset.enabledEnhanced ?? false
    next.enabledPureTerm = asset.enabledPureTerm ?? false
    next.enableSftp = asset.enableSftp ?? false
    next.enableLog = asset.enableLog ?? false
    next.enableZmodem = asset.enableZmodem ?? false
    next.enableTrzsz = asset.enableTrzsz ?? false
    next.enableX11 = asset.enableX11 ?? false
    next.sftpRoot = asset.sftpRoot ?? false
    next.initPath = asset.initPath ?? ''
    next.sftpCommand = asset.sftpCommand ?? ''
    next.verifyHostKey = asset.verifyHostKey ?? true
    next.expiry = asset.expiry ?? ''
    tunnels.value = (asset.tunnels ?? []).map((t) => model.Tunnel.createFrom({ ...t }))
    hasSecret.value = asset.hasSecret ?? false
    proxyHasSecret.value = proxy?.hasSecret ?? false
  } else {
    next.heartbeat = props.defaults?.heartbeat ?? next.heartbeat
    next.timeout = props.defaults?.timeout ?? next.timeout
    next.terminalType = props.defaults?.terminalType || next.terminalType
    next.charset = normalizeCharsetOption(props.defaults?.charset || next.charset)
    tunnels.value = []
    hasSecret.value = false
    proxyHasSecret.value = false
  }
  Object.assign(form, next)
  form.secret = ''
  form.proxySecret = ''
  form.jumpSecret = ''
  form.clearSecret = false
  clearFieldErrors()
  error.value = ''
  tunnelError.value = ''
  tunnelEditing.value = false
  confirmTunnel.value = ''
  test.value = null
  Object.assign(tunnelDraft, emptyTunnelDraft())
  if (props.asset) void loadJumpOptions()
}

watch(() => props.asset, (asset) => load(asset), { immediate: true })

// Give a freshly chosen proxy method a sensible default port instead of the
// port 22 fallback the backend would otherwise use.
const PROXY_DEFAULT_PORTS: Record<string, number> = { http: 8080, https: 8080, socks5: 1080 }

watch(
  () => form.proxyMethod,
  (method, previous) => {
    const current = num(form.proxyPort)
    const autoForPrevious = previous ? PROXY_DEFAULT_PORTS[previous] ?? 0 : 0
    if (current === 0 || current === autoForPrevious) {
      form.proxyPort = PROXY_DEFAULT_PORTS[method] ?? current
    }
  },
)

async function loadJumpOptions() {
  jumpError.value = ''
  try {
    const all = await Assets()
    jumpOptions.value = all.filter((a) => a.id !== form.id)
  } catch (e) {
    jumpError.value = errorText(e)
  }
}

function addEnvVar() {
  form.envVars.push({ key: '', value: '' })
}

function removeEnvVar(index: number) {
  form.envVars.splice(index, 1)
}

function startNewTunnel() {
  Object.assign(tunnelDraft, emptyTunnelDraft())
  tunnelError.value = ''
  tunnelEditing.value = true
}

function startEditTunnel(tunnel: model.Tunnel) {
  Object.assign(tunnelDraft, {
    id: tunnel.id ?? '',
    name: tunnel.name ?? '',
    type: tunnel.type || 'local',
    bindIp: tunnel.bindIp || '127.0.0.1',
    bindPort: tunnel.bindPort ?? 0,
    targetHost: tunnel.targetHost ?? '',
    targetPort: tunnel.targetPort ?? 0,
    autoStart: tunnel.autoStart ?? false,
    disabled: tunnel.disabled ?? false,
    note: tunnel.note ?? '',
    color: tunnel.color ?? '',
  })
  tunnelError.value = ''
  tunnelEditing.value = true
}

function cancelTunnelEdit() {
  tunnelEditing.value = false
  tunnelError.value = ''
  Object.assign(tunnelDraft, emptyTunnelDraft())
}

function validateTunnel(): string {
  const bindPort = num(tunnelDraft.bindPort)
  if (!(bindPort >= 1 && bindPort <= 65535)) return '绑定端口必须在 1-65535 之间'
  if (!tunnelDraft.bindIp.trim()) return '绑定 IP 不能为空（通常为 127.0.0.1）'
  if (!isSocks5Draft.value) {
    if (!tunnelDraft.targetHost.trim()) return '本地/远程转发需要填写目标地址'
    const targetPort = num(tunnelDraft.targetPort)
    if (!(targetPort >= 1 && targetPort <= 65535)) return '目标端口必须在 1-65535 之间'
  }
  return ''
}

async function saveTunnelDraft() {
  tunnelError.value = ''
  const problem = validateTunnel()
  if (problem) {
    tunnelError.value = problem
    return
  }
  const payload = model.Tunnel.createFrom({
    id: tunnelDraft.id,
    name: tunnelDraft.name.trim(),
    type: tunnelDraft.type,
    bindIp: tunnelDraft.bindIp.trim() || '127.0.0.1',
    bindPort: num(tunnelDraft.bindPort),
    targetHost: isSocks5Draft.value ? '' : tunnelDraft.targetHost.trim(),
    targetPort: isSocks5Draft.value ? 0 : num(tunnelDraft.targetPort),
    autoStart: tunnelDraft.autoStart,
    disabled: tunnelDraft.disabled,
    note: tunnelDraft.note,
    color: tunnelDraft.color,
  })
  tunnelSaving.value = true
  try {
    if (isEdit.value) {
      const saved = await SaveTunnel(
        model.TunnelInput.createFrom({ assetID: form.id, tunnel: payload }),
      )
      const index = tunnels.value.findIndex((t) => t.id === saved.id)
      if (index >= 0) tunnels.value[index] = saved
      else tunnels.value.push(saved)
    } else {
      if (!payload.id) payload.id = newLocalID()
      const index = tunnels.value.findIndex((t) => t.id === payload.id)
      if (index >= 0) tunnels.value[index] = payload
      else tunnels.value.push(payload)
    }
    tunnelEditing.value = false
    Object.assign(tunnelDraft, emptyTunnelDraft())
  } catch (e) {
    tunnelError.value = errorText(e)
  } finally {
    tunnelSaving.value = false
  }
}

async function removeTunnel(tunnel: model.Tunnel) {
  if (confirmTunnel.value !== tunnel.id) {
    confirmTunnel.value = tunnel.id
    window.setTimeout(() => {
      if (confirmTunnel.value === tunnel.id) confirmTunnel.value = ''
    }, 4000)
    return
  }
  confirmTunnel.value = ''
  tunnelError.value = ''
  if (isEdit.value) {
    try {
      await DeleteTunnel(form.id, tunnel.id)
    } catch (e) {
      tunnelError.value = errorText(e)
      return
    }
  }
  tunnels.value = tunnels.value.filter((t) => t.id !== tunnel.id)
}

function validate(): boolean {
  clearFieldErrors()
  const port = num(form.port)
  if (!form.host.trim()) fieldErrors.host = '主机地址不能为空'
  if (!(port >= 1 && port <= 65535)) fieldErrors.port = '端口必须在 1-65535 之间'
  if (form.authType !== 'none' && !form.user.trim()) fieldErrors.user = '用户名不能为空'
  if (form.authType === 'privateKey' && !form.privateKeyPath.trim()) {
    fieldErrors.privateKeyPath = '私钥认证需要填写私钥文件路径'
  }
  if (form.proxyMethod === 'ssh') {
    if (!form.proxySshId) fieldErrors.proxySshId = '代理方式为 SSH 跳板时必须选择跳板连接'
    else if (form.proxySshId === form.id) fieldErrors.proxySshId = '跳板连接不能是自己'
  } else if (needsProxyEndpoint.value) {
    if (!form.proxyHost.trim()) fieldErrors.proxyHost = '代理地址不能为空'
    const proxyPort = num(form.proxyPort)
    if (!(proxyPort >= 1 && proxyPort <= 65535)) {
      fieldErrors.proxyPort = '端口必须在 1-65535 之间'
    }
  }
  const proxyTimeout = num(form.proxyTimeout)
  if (proxyTimeout !== 0 && !(proxyTimeout >= 1 && proxyTimeout <= 3600)) {
    fieldErrors.proxyTimeout = '代理超时必须在 1-3600 秒之间（0 使用默认值）'
  }
  const timeout = num(form.timeout)
  if (timeout !== 0 && !(timeout >= 1 && timeout <= 3600)) {
    fieldErrors.timeout = '连接超时必须在 1-3600 秒之间（留空/0 使用默认 12 秒）'
  }
  if (num(form.heartbeat) < 0) fieldErrors.heartbeat = '心跳时间不能为负数'
  const expiry = form.expiry.trim()
  if (expiry && !/^\d{4}-\d{2}-\d{2}/.test(expiry)) {
    fieldErrors.expiry = '格式应为 YYYY-MM-DD，留空表示永不过期'
  }
  return Object.keys(fieldErrors).length === 0
}

function firstErrorTab(): TabKey {
  if (fieldErrors.host || fieldErrors.port || fieldErrors.user || fieldErrors.privateKeyPath) {
    return 'basic'
  }
  if (fieldErrors.proxyHost || fieldErrors.proxyPort || fieldErrors.proxyTimeout || fieldErrors.proxySshId) {
    return 'proxy'
  }
  return 'advanced'
}

function buildAsset(): model.Asset {
  return model.Asset.createFrom({
    id: form.id,
    name: form.name.trim(),
    host: form.host.trim(),
    port: num(form.port, 22),
    user: form.user.trim(),
    authType: form.authType,
    enableInteractiveAuth: form.enableInteractiveAuth,
    proxy: model.ProxyConfig.createFrom({
      method: form.proxyMethod,
      host: form.proxyHost.trim(),
      port: num(form.proxyPort),
      user: form.proxyUser.trim(),
      timeout: num(form.proxyTimeout),
      sshId: form.proxyMethod === 'ssh' ? form.proxySshId : '',
      hasSecret: proxyHasSecret.value,
    }),
    privateKeyPath: form.privateKeyPath.trim(),
    jumpPrivateKeyPath: form.jumpPrivateKeyPath.trim(),
    agentSocket: form.agentSocket.trim(),
    terminalType: form.terminalType.trim() || 'xterm-256color',
    charset: form.charset,
    heartbeat: num(form.heartbeat),
    timeout: num(form.timeout, 12),
    initialCommand: form.initialCommand,
    workDir: form.workDir.trim(),
    envVars: form.envVars
      .filter((row) => row.key.trim() !== '' || row.value.trim() !== '')
      .map((row) => model.EnvVar.createFrom({ key: row.key.trim(), value: row.value })),
    enabledEnhanced: form.enabledEnhanced,
    enabledPureTerm: form.enabledPureTerm,
    enableSftp: form.enableSftp,
    enableLog: form.enableLog,
    enableZmodem: form.enableZmodem,
    enableTrzsz: form.enableTrzsz,
    enableX11: form.enableX11,
    sftpRoot: form.sftpRoot,
    initPath: form.initPath.trim(),
    sftpCommand: form.sftpCommand.trim(),
    verifyHostKey: form.verifyHostKey,
    environment: form.environment,
    category: form.category.trim(),
    color: form.color,
    note: form.note,
    expiry: form.expiry.trim(),
    tunnels: tunnels.value,
    hasSecret: hasSecret.value,
    // Kept for completeness; the backend owns these timestamps when saving.
    createdAt: props.asset?.createdAt ?? '',
    updatedAt: props.asset?.updatedAt ?? '',
    lastUsedAt: props.asset?.lastUsedAt ?? '',
  })
}

function buildInput(trustFingerprint = ''): model.AssetInput {
  return model.AssetInput.createFrom({
    asset: buildAsset(),
    secret: form.secret,
    proxySecret: form.proxySecret,
    jumpSecret: form.jumpSecret,
    clearSecret: form.clearSecret,
    trustFingerprint,
  })
}

async function submit() {
  error.value = ''
  if (!validate()) {
    tab.value = firstErrorTab()
    error.value = '请先修正标红的字段'
    return
  }
  saving.value = true
  try {
    const saved = await SaveAsset(buildInput())
    // Keep the editor usable if the caller leaves it open: a brand new asset
    // now has an ID, so tunnels can be managed individually.
    form.id = saved.id
    hasSecret.value = saved.hasSecret ?? hasSecret.value
    proxyHasSecret.value = saved.proxy?.hasSecret ?? proxyHasSecret.value
    tunnels.value = (saved.tunnels ?? tunnels.value).map((t) => model.Tunnel.createFrom({ ...t }))
    form.secret = ''
    form.proxySecret = ''
    form.jumpSecret = ''
    form.clearSecret = false
    void loadJumpOptions()
    emit('saved', saved)
  } catch (e) {
    error.value = errorText(e)
  } finally {
    saving.value = false
  }
}

async function runTest(trustFingerprint = '') {
  error.value = ''
  if (!trustFingerprint) test.value = null
  if (!validate()) {
    tab.value = firstErrorTab()
    error.value = '请先修正标红的字段'
    return
  }
  testing.value = true
  try {
    test.value = await TestAsset(buildInput(trustFingerprint))
  } catch (e) {
    error.value = errorText(e)
  } finally {
    testing.value = false
  }
}

async function trustPresentedHostKey() {
  const fp = test.value?.presentedKey?.trim()
  if (!fp || testing.value) return
  await runTest(fp)
}

function onKeydown(event: KeyboardEvent) {
  if (event.key !== 'Escape') return
  if (tunnelEditing.value) {
    cancelTunnelEdit()
    return
  }
  if (!saving.value) emit('cancel')
}

onMounted(() => {
  document.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <div class="modal-backdrop">
    <div class="modal studio-dialog connection-dialog" role="dialog" aria-modal="true" aria-label="连接配置">
      <header class="modal-head">
        <WorkbenchHeading :title="title" :subtitle="isEdit ? `${form.user || '—'}@${form.host || '—'}` : '配置服务器身份与认证，建立你的下一次连接。'" eyebrow="CONNECTION PROFILE" :icon="Server" />
        <div class="head-side">
          <button class="icon-btn" title="关闭" aria-label="关闭" @click="emit('cancel')">
            <X :size="16" />
          </button>
        </div>
      </header>

      <div class="tabs-bar studio-sidebar">
        <div class="studio-nav-label">连接配置</div>
        <nav ref="navTrackRef" class="tabs has-nav-indicator" :class="{ 'is-flowing': navFlowing }" aria-label="连接配置">
          <span class="studio-nav-indicator" :style="navIndicatorStyle" aria-hidden="true">
            <span class="studio-nav-lens"></span>
          </span>
          <button
            v-for="item in TABS"
            :key="item.key"
            class="tab studio-nav-button"
            :class="{ active: tab === item.key }"
            :aria-current="tab === item.key ? 'page' : undefined"
            @click="setTab(item.key)"
          >
            <component :is="item.icon" :size="17" /><span><strong>{{ item.label }}</strong><small>{{ item.description }}</small></span>
          </button>
        </nav>
        <div class="studio-sidebar-note"><KeyRound :size="16" /><strong>凭据留在本机</strong><p>密码和私钥口令由 macOS 钥匙串保管。</p></div>
      </div>

      <div class="modal-body">
        <div class="studio-page-title"><span>{{ TABS.find(item => item.key === tab)?.description }}</span><small>{{ TABS.findIndex(item => item.key === tab) + 1 }} / {{ TABS.length }}</small></div>
        <Transition name="studio-panel" mode="out-in">
        <!-- ---------- 标准 ---------- -->
        <section v-if="tab === 'basic'" key="basic" class="tab-panel">
          <section class="studio-section"><div class="studio-section-title"><span>01</span><h3>连接信息</h3><small>给服务器一个易识别的名字</small></div>
          <div class="grid3">
            <label class="field">
              <span class="lbl">名称</span>
              <input v-model="form.name" placeholder="留空则用 user@host" />
            </label>
            <label class="field">
              <span class="lbl">环境</span>
              <select v-model="form.environment">
                <option v-for="item in ENVIRONMENTS" :key="item.value" :value="item.value">
                  {{ item.label }}
                </option>
              </select>
            </label>
            <label class="field">
              <span class="lbl" title="自定义分类可在主界面“新建分类”中创建">所属分类</span>
              <select v-model="form.category" title="自定义分类可在主界面“新建分类”中创建">
                <option value="">按环境自动分组</option>
                <option v-for="name in (props.defaults?.categories ?? [])" :key="name" :value="name">{{ name }}</option>
              </select>
            </label>
          </div>
          </section>
          <section class="studio-section"><div class="studio-section-title"><span>02</span><h3>访问与认证</h3><small>指定连接目标与登录方式</small></div>
          <div class="row">
            <label class="field grow">
              <span class="lbl">主机 <em>*</em></span>
              <input v-model="form.host" placeholder="192.168.1.10 或 host.example.com" />
              <small v-if="fieldErrors.host" class="err">{{ fieldErrors.host }}</small>
            </label>
            <label class="field port">
              <span class="lbl">端口</span>
              <input v-model.number="form.port" type="number" min="1" max="65535" />
              <small v-if="fieldErrors.port" class="err">{{ fieldErrors.port }}</small>
            </label>
          </div>

          <div class="row">
            <label class="field grow">
              <span class="lbl">用户名 <em>*</em></span>
              <input
                v-model="form.user"
                autocomplete="off"
                autocapitalize="none"
                autocorrect="off"
                spellcheck="false"
                placeholder="root"
              />
              <small v-if="fieldErrors.user" class="err">{{ fieldErrors.user }}</small>
            </label>
            <label class="field grow">
              <span class="lbl">认证方式</span>
              <select v-model="form.authType">
                <option v-for="item in AUTH_TYPES" :key="item.value" :value="item.value">
                  {{ item.label }}
                </option>
              </select>
            </label>
          </div>

          <label v-if="form.authType === 'password'" class="field">
            <span class="lbl">密码</span>
            <input
              v-model="form.secret"
              type="password"
              autocomplete="off"
              autocapitalize="none"
              autocorrect="off"
              spellcheck="false"
              placeholder="••••••••"
            />
            <small class="hint">{{ secretHint }}</small>
          </label>

          <label v-if="form.authType === 'password'" class="check">
            <input v-model="form.enableInteractiveAuth" type="checkbox" />
            <span>
              启用交互认证
              <small class="hint">服务器询问验证码、动态口令或确认信息时弹窗输入；关闭时单个问题继续使用已保存密码。</small>
            </span>
          </label>

          <template v-if="form.authType === 'privateKey'">
            <label class="field">
              <span class="lbl">私钥路径 <em>*</em></span>
              <input v-model="form.privateKeyPath" placeholder="~/.ssh/id_ed25519" />
              <small v-if="fieldErrors.privateKeyPath" class="err">{{ fieldErrors.privateKeyPath }}</small>
            </label>
            <label class="field">
              <span class="lbl">私钥密码</span>
              <input
                v-model="form.secret"
                type="password"
                autocomplete="off"
                autocapitalize="none"
                autocorrect="off"
                spellcheck="false"
                placeholder="私钥未加密时留空"
              />
              <small class="hint">{{ secretHint }}</small>
            </label>
          </template>

          <label v-if="form.authType === 'agent'" class="field">
            <span class="lbl">SSH Agent Socket 路径</span>
            <input v-model="form.agentSocket" placeholder="留空使用 SSH_AUTH_SOCK" />
            <small class="hint">例如 /private/tmp/com.apple.launchd.xxxx/Listeners</small>
          </label>

          <p v-if="form.authType === 'none'" class="note">
            不验证：只发送 SSH 的 none 认证请求（交换机等设备常见），不提供任何口令或密钥。
          </p>

          <label v-if="hasSecret" class="check">
            <input v-model="form.clearSecret" type="checkbox" />
            <span>
              删除已保存的密码
              <small class="hint">勾选并保存后，会从 macOS 钥匙串中清除该连接的口令</small>
            </span>
          </label>

          </section>
          <section class="studio-section"><div class="studio-section-title"><span>03</span><h3>标记与备注</h3></div>
          <div class="row">
            <label class="field color">
              <span class="lbl">标签颜色</span>
              <span class="color-control">
                <input v-model="form.color" type="color" aria-label="选择标签颜色" />
                <code>{{ form.color.toUpperCase() }}</code>
              </span>
            </label>
            <label class="field grow">
              <span class="lbl">备注</span>
              <input v-model="form.note" placeholder="可选" />
            </label>
          </div>

          </section>
        </section>

        <!-- ---------- 隧道 ---------- -->
        <section v-else-if="tab === 'tunnel'" key="tunnel" class="tab-panel">
          <p v-if="!isEdit" class="note">
            新建连接还没有保存：此处添加的隧道会随连接一起保存。保存后即可单独新增、修改、删除。
          </p>
          <p v-else class="note">
            隧道规则保存后立即写入配置；勾选「自动启动」的规则会在连接建立时自动开启。
          </p>

          <div v-if="tunnelError" class="banner error">{{ tunnelError }}</div>

          <table class="table">
            <thead>
              <tr>
                <th>名称</th>
                <th>类型</th>
                <th>绑定</th>
                <th>目标</th>
                <th>自动启动</th>
                <th>状态</th>
                <th class="right">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="item in tunnels" :key="item.id">
                <td>
                  <span v-if="item.color" class="dot" :style="{ background: item.color }"></span>
                  {{ item.name || '—' }}
                  <div v-if="item.note" class="dim small">{{ item.note }}</div>
                </td>
                <td>{{ tunnelTypeLabel(item.type) }}</td>
                <td>
                  <code>{{ item.bindIp }}:{{ item.bindPort }}</code>
                </td>
                <td>
                  <code v-if="SOCKS5_TYPES.includes(item.type)">—</code>
                  <code v-else>{{ item.targetHost }}:{{ item.targetPort }}</code>
                </td>
                <td>{{ item.autoStart ? '是' : '否' }}</td>
                <td>{{ item.disabled ? '已禁用' : '启用' }}</td>
                <td class="right nowrap">
                  <button class="mini" @click="startEditTunnel(item)">编辑</button>
                  <button
                    class="mini"
                    :class="{ danger: confirmTunnel === item.id }"
                    :title="confirmTunnel === item.id ? '再点一次确认删除' : '删除'"
                    @click="removeTunnel(item)"
                  >
                    {{ confirmTunnel === item.id ? '确认' : '删除' }}
                  </button>
                </td>
              </tr>
              <tr v-if="!tunnels.length">
                <td colspan="7" class="empty">还没有隧道规则。</td>
              </tr>
            </tbody>
          </table>

          <div v-if="!tunnelEditing" class="box-actions">
            <button class="btn" @click="startNewTunnel">＋ 新增隧道</button>
          </div>

          <section v-else class="box">
            <div class="box-head">
              <span>{{ tunnelDraft.id ? '编辑隧道' : '新增隧道' }}</span>
            </div>

            <div class="grid2">
              <label class="field">
                <span class="lbl">名称</span>
                <input v-model="tunnelDraft.name" placeholder="留空自动生成 bindIp:bindPort" />
              </label>
              <label class="field">
                <span class="lbl">类型</span>
                <select v-model="tunnelDraft.type">
                  <option v-for="item in TUNNEL_TYPES" :key="item.value" :value="item.value">
                    {{ item.label }}
                  </option>
                </select>
              </label>
            </div>

            <div class="row">
              <label class="field grow">
                <span class="lbl">绑定IP</span>
                <input v-model="tunnelDraft.bindIp" placeholder="127.0.0.1" />
              </label>
              <label class="field port">
                <span class="lbl">绑定端口 <em>*</em></span>
                <input v-model.number="tunnelDraft.bindPort" type="number" min="1" max="65535" />
              </label>
            </div>

            <div v-if="!isSocks5Draft" class="row">
              <label class="field grow">
                <span class="lbl">目标IP <em>*</em></span>
                <input v-model="tunnelDraft.targetHost" placeholder="10.0.0.5 或 db.internal" />
              </label>
              <label class="field port">
                <span class="lbl">目标端口 <em>*</em></span>
                <input v-model.number="tunnelDraft.targetPort" type="number" min="1" max="65535" />
              </label>
            </div>
            <p v-else class="hint">SOCKS5 动态转发不需要目标地址，全部 TCP 流量由客户端协商目标。</p>

            <div class="grid2">
              <label class="field">
                <span class="lbl">标签颜色</span>
                <span class="color-control">
                  <input v-model="tunnelDraft.color" type="color" aria-label="选择标签颜色" />
                  <code>{{ (tunnelDraft.color || '#000000').toUpperCase() }}</code>
                </span>
              </label>
              <label class="field">
                <span class="lbl">备注</span>
                <input v-model="tunnelDraft.note" placeholder="可选" />
              </label>
            </div>

            <div class="row checks">
              <label class="check">
                <input v-model="tunnelDraft.autoStart" type="checkbox" />
                <span>自动启动</span>
              </label>
              <label class="check">
                <input v-model="tunnelDraft.disabled" type="checkbox" />
                <span>禁用</span>
              </label>
            </div>

            <div class="box-actions">
              <button class="btn ghost" @click="cancelTunnelEdit">取消</button>
              <button class="btn primary" :disabled="tunnelSaving" @click="saveTunnelDraft">
                {{ tunnelSaving ? '保存中…' : '保存隧道' }}
              </button>
            </div>
          </section>
        </section>

        <!-- ---------- 代理 ---------- -->
        <section v-else-if="tab === 'proxy'" key="proxy" class="tab-panel proxy-panel">
          <div class="grid2 proxy-header-grid">
            <label class="field">
              <span class="lbl">代理方式</span>
              <select v-model="form.proxyMethod">
                <option v-for="item in PROXY_METHODS" :key="item.value" :value="item.value">
                  {{ item.label }}
                </option>
              </select>
            </label>
            <label class="field">
              <span class="lbl">连接超时(秒)</span>
              <input v-model.number="form.proxyTimeout" type="number" min="0" max="3600" />
              <small v-if="fieldErrors.proxyTimeout" class="err">{{ fieldErrors.proxyTimeout }}</small>
              <small class="hint">0 表示使用默认 12 秒</small>
            </label>
          </div>

          <div class="proxy-fields">
            <div v-if="form.proxyMethod === 'none'" class="proxy-empty">
              <PlugZap :size="22" />
              <div>
                <strong>直连目标主机</strong>
                <span>不经过代理服务器，由本机直接建立 SSH 连接。</span>
              </div>
            </div>

            <template v-else-if="form.proxyMethod === 'ssh'">
              <label class="field">
                <span class="lbl">SSH 跳板 <em>*</em></span>
                <select v-model="form.proxySshId">
                  <option value="">请选择已保存的连接…</option>
                  <option v-for="item in jumpOptions" :key="item.id" :value="item.id">
                    {{ item.name }} （{{ item.user }}@{{ item.host }}:{{ item.port }}）
                  </option>
                </select>
                <small v-if="fieldErrors.proxySshId" class="err">{{ fieldErrors.proxySshId }}</small>
                <small v-if="jumpError" class="err">读取连接列表失败：{{ jumpError }}</small>
                <small v-else-if="!jumpOptions.length" class="hint">没有其它可用的连接，请先创建一条。</small>
                <small v-else class="hint">先连接跳板机，再由跳板机连接 {{ form.host || '目标主机' }}</small>
              </label>

              <div class="grid2">
                <label class="field">
                  <span class="lbl">跳板私钥路径</span>
                  <input v-model="form.jumpPrivateKeyPath" placeholder="~/.ssh/id_ed25519（可留空）" />
                  <small class="hint">仅当跳板连接单独使用一把私钥时填写</small>
                </label>
                <label class="field">
                  <span class="lbl">跳板私钥密码</span>
                  <input
                    v-model="form.jumpSecret"
                    type="password"
                    autocomplete="off"
                    autocapitalize="none"
                    autocorrect="off"
                    spellcheck="false"
                    placeholder="••••••••"
                  />
                  <small class="hint">{{ jumpSecretHint }}</small>
                </label>
              </div>
            </template>

            <template v-else>
              <div class="proxy-endpoint-grid">
                <label class="field">
                  <span class="lbl">代理主机 <em>*</em></span>
                  <input v-model="form.proxyHost" placeholder="127.0.0.1 或 proxy.example.com" />
                  <small v-if="fieldErrors.proxyHost" class="err">{{ fieldErrors.proxyHost }}</small>
                </label>
                <label class="field">
                  <span class="lbl">端口 <em>*</em></span>
                  <input v-model.number="form.proxyPort" type="number" min="1" max="65535" />
                  <small v-if="fieldErrors.proxyPort" class="err">{{ fieldErrors.proxyPort }}</small>
                </label>
              </div>

              <div class="grid2">
                <label class="field">
                  <span class="lbl">代理账号</span>
                  <input
                    v-model="form.proxyUser"
                    autocomplete="off"
                    autocapitalize="none"
                    autocorrect="off"
                    spellcheck="false"
                    placeholder="无认证时留空"
                  />
                </label>
                <label class="field">
                  <span class="lbl">代理密码</span>
                  <input
                    v-model="form.proxySecret"
                    type="password"
                    autocomplete="off"
                    autocapitalize="none"
                    autocorrect="off"
                    spellcheck="false"
                    placeholder="••••••••"
                  />
                  <small class="hint">{{ proxySecretHint }}</small>
                </label>
              </div>
            </template>
          </div>
        </section>

        <!-- ---------- 环境变量 ---------- -->
        <section v-else-if="tab === 'env'" key="env" class="tab-panel">
          <p class="note">会话建立后注入远端 shell 的环境变量，例如 <code>LANG=zh_CN.UTF-8</code>。</p>

          <div v-for="(row, index) in form.envVars" :key="index" class="env-row">
            <input v-model="row.key" class="env-key" placeholder="变量名，如 LANG" />
            <input v-model="row.value" class="env-value" placeholder="值，如 zh_CN.UTF-8" />
            <button class="mini" title="删除" @click="removeEnvVar(index)">✕</button>
          </div>

          <p v-if="!form.envVars.length" class="empty">还没有环境变量。</p>

          <div class="box-actions">
            <button class="btn" @click="addEnvVar">＋ 添加变量</button>
          </div>
        </section>

        <!-- ---------- 高级 ---------- -->
        <section v-else key="advanced" class="tab-panel">
          <div class="grid2">
            <label class="field">
              <span class="lbl">终端类型</span>
              <input v-model="form.terminalType" list="terminal-types" placeholder="xterm-256color" />
              <datalist id="terminal-types">
                <option v-for="item in TERMINAL_TYPES" :key="item" :value="item"></option>
              </datalist>
            </label>
            <label class="field">
              <span class="lbl">编码</span>
              <select v-model="form.charset">
                <option v-for="item in CHARSETS" :key="item.value" :value="item.value">
                  {{ item.label }}
                </option>
              </select>
            </label>
          </div>

          <div class="row">
            <label class="field grow">
              <span class="lbl">终端心跳时间(秒)</span>
              <input v-model.number="form.heartbeat" type="number" min="0" max="3600" />
              <small class="hint">SSH 协议保活间隔；留 0 使用默认 30 秒</small>
            </label>
            <label class="field grow">
              <span class="lbl">连接超时(秒)</span>
              <input v-model.number="form.timeout" type="number" min="0" max="3600" />
              <small class="hint">0 表示使用默认 12 秒</small>
            </label>
          </div>

          <label class="field">
            <span class="lbl">初始执行命令</span>
            <input v-model="form.initialCommand" placeholder="登录后自动执行，如 cd /var/log" />
          </label>

          <label class="field">
            <span class="lbl">工作路径</span>
            <input v-model="form.workDir" placeholder="登录后的默认目录，如 /data" />
          </label>

          <div class="grid2 checks">
            <label class="check">
              <input v-model="form.enabledEnhanced" type="checkbox" />
              <span>终端增强模式<small class="hint">启用终端增强交互；SFTP 路径联动不依赖此开关</small></span>
            </label>
            <label class="check">
              <input v-model="form.enabledPureTerm" type="checkbox" />
              <span>纯终端模式<small class="hint">不拦截本地快捷键，按键原样发送</small></span>
            </label>
            <label class="check">
              <input v-model="form.enableSftp" type="checkbox" />
              <span>启用SFTP<small class="hint">连接后同时打开文件传输面板</small></span>
            </label>
            <label class="check">
              <input v-model="form.enableLog" type="checkbox" />
              <span>录制日志<small class="hint">把会话输出写入日志文件</small></span>
            </label>
            <label class="check">
              <input v-model="form.enableX11" type="checkbox" disabled />
              <span>启用X11转发<small class="hint">暂未支持</small></span>
            </label>
            <label class="check">
              <input v-model="form.enableZmodem" type="checkbox" disabled />
              <span>启用lrzsz(rz/sz)<small class="hint">暂未支持</small></span>
            </label>
            <label class="check">
              <input v-model="form.enableTrzsz" type="checkbox" disabled />
              <span>启用trzsz<small class="hint">暂未支持</small></span>
            </label>
            <label class="check">
              <input v-model="form.sftpRoot" type="checkbox" />
              <span>SFTP 以 root 身份操作<small class="hint">通过 sudo 读写文件</small></span>
            </label>
          </div>

          <div class="grid2">
            <label class="field">
              <span class="lbl">SFTP默认路径</span>
              <input v-model="form.initPath" placeholder="/home/user 或留空" />
            </label>
            <label class="field">
              <span class="lbl">SFTP 命令</span>
              <input
                v-model="form.sftpCommand"
                placeholder="留空则用 /usr/lib/openssh/sftp-server"
              />
            </label>
            <p class="hint">
              「以 root 操作 SFTP」勾选后，本机将通过 <code>sudo -S</code> 在服务器上运行上面的 SFTP 子系统命令，
              从而管理 root 拥有的文件；需要连接里保存了登录密码，且该账号在 sudoers 中。
            </p>
          </div>

          <label class="check" :class="{ 'danger-check': !form.verifyHostKey }">
            <input v-model="form.verifyHostKey" type="checkbox" />
            <span>
              主机指纹校验
              <small class="hint">
                勾选=校验并记录主机指纹，指纹变化时拒绝连接；取消勾选=不验证（存在中间人攻击风险，仅用于可信内网）
              </small>
            </span>
          </label>

          <label class="field">
            <span class="lbl">到期时间</span>
            <input v-model="form.expiry" placeholder="YYYY-MM-DD" />
            <small v-if="fieldErrors.expiry" class="err">{{ fieldErrors.expiry }}</small>
            <small class="hint">留空表示永不过期</small>
          </label>

          <p v-if="fieldErrors.timeout || fieldErrors.heartbeat" class="banner error">
            {{ fieldErrors.timeout || fieldErrors.heartbeat }}
          </p>

          <section v-if="isEdit" class="box">
            <div class="box-head"><span>元信息</span></div>
            <div class="kv"><span>ID</span><code>{{ form.id }}</code></div>
            <div class="kv"><span>创建时间</span><code>{{ props.asset?.createdAt || '—' }}</code></div>
            <div class="kv"><span>更新时间</span><code>{{ props.asset?.updatedAt || '—' }}</code></div>
            <div class="kv"><span>最近使用</span><code>{{ props.asset?.lastUsedAt || '—' }}</code></div>
          </section>
        </section>
        </Transition>
        <section v-if="test && test.hostKeyChanged && test.presentedKey" class="hostkey-mismatch-box" role="alert">
          <div class="hostkey-mismatch-copy">
            <strong>主机指纹已变更，已阻止连接</strong>
            <p>若确认服务器已重装系统或更换密钥，核对下方指纹后可更新信任记录：</p>
            <div class="kv"><span>已保存指纹</span><code>{{ test.expectedKey || '—' }}</code></div>
            <div class="kv"><span>本次指纹</span><code>{{ test.presentedKey }}</code></div>
          </div>
          <button type="button" class="btn danger sm" :disabled="testing || saving" @click="trustPresentedHostKey">
            {{ testing ? '更新中…' : '信任新指纹并更新' }}
          </button>
        </section>
      </div>

      <footer class="modal-foot">
        <div class="test-actions">
          <button class="btn test-btn" :disabled="testing || saving" @click="runTest()">
            <LoaderCircle v-if="testing" class="spin" :size="15" />
            <PlugZap v-else :size="15" />
            {{ testing ? '测试中…' : '测试连接' }}
          </button>
          <div
            class="connection-state"
            :class="{
              success: test && test.ok && !test.hostKeyChanged && !error,
              danger: error || (test && (!test.ok || test.hostKeyChanged)),
            }"
            :title="testDetail"
            aria-live="polite"
          >
            <LoaderCircle v-if="testing" class="spin" :size="14" />
            <XCircle v-else-if="error || (test && (!test.ok || test.hostKeyChanged))" :size="14" />
            <CheckCircle2 v-else-if="test && test.ok" :size="14" />
            <span v-if="testing">正在验证握手与认证…</span>
            <span v-else-if="error">{{ error }}</span>
            <span v-else-if="test && test.hostKeyChanged">主机指纹已改变，请先确认服务器密钥</span>
            <span v-else-if="test && test.ok">{{ test.message || '连接成功' }}</span>
            <span v-else-if="test">{{ test.message || '连接失败' }}</span>
            <span v-else>仅验证连接，不会打开终端</span>
          </div>
        </div>
        <div class="foot-actions">
          <button class="btn ghost" :disabled="saving" @click="emit('cancel')">取消</button>
          <button class="btn primary" :disabled="saving || testing" @click="submit">
            <LoaderCircle v-if="saving" class="spin" :size="15" />
            {{ saving ? '保存中…' : '保存' }}
          </button>
        </div>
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
  z-index: 50;
}

.modal {
  width: 760px;
  max-width: calc(100vw - 48px);
  height: min(720px, calc(100vh - 48px));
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
  padding: 13px 16px;
  border-bottom: 1px solid var(--border);
}

.modal-head h2 {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
}

.head-side {
  display: flex;
  align-items: center;
  gap: 10px;
}

.tabs {
  flex: 0 0 42px;
  display: flex;
  align-items: stretch;
  gap: 4px;
  padding: 8px 12px 0;
  border-bottom: 1px solid var(--border);
  background: var(--panel-2);
  overflow: hidden;
}

.tab {
  flex: 1 1 0;
  min-width: 0;
  max-width: none;
  justify-content: center;
  background: transparent;
  border: 1px solid transparent;
  border-bottom: none;
  border-radius: 8px 8px 0 0;
  color: var(--muted);
  font-size: 12.5px;
  padding: 7px 14px;
  cursor: pointer;
  white-space: nowrap;
}

.tab:hover {
  color: var(--text);
}

.tab.active {
  background: var(--panel);
  border-color: var(--border);
  color: var(--text);
  margin-bottom: -1px;
  padding-bottom: 8px;
}

.modal-body {
  flex: 1;
  min-height: 0;
  overflow-x: hidden;
  overflow-y: auto;
  scrollbar-gutter: stable;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.modal-foot {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  padding: 12px 16px;
  border-top: 1px solid var(--border);
  background: var(--panel-2);
}

.foot-hint {
  flex: 1;
  font-size: 11px;
  color: var(--muted);
}

.row {
  display: flex;
  gap: 12px;
  align-items: flex-start;
}

.row.checks {
  flex-wrap: wrap;
  gap: 18px;
}

.grid2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}

.grid3 {
  display: grid;
  grid-template-columns: minmax(0, 1.3fr) minmax(0, 0.85fr) minmax(0, 1fr);
  gap: 10px;
}

@media (max-width: 720px) {
  .grid3 {
    grid-template-columns: 1fr;
  }
}

.grid2.checks {
  gap: 10px 18px;
}

.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.field.grow {
  flex: 1;
}

.field.port {
  max-width: 120px;
}

.field.color {
  max-width: 90px;
}

.lbl {
  font-size: 12px;
  color: var(--muted);
}

.lbl em {
  color: var(--danger);
  font-style: normal;
}

input,
select {
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 7px;
  color: var(--text);
  padding: 8px 10px;
  font-size: 13px;
  outline: none;
  min-width: 0;
}

input:focus,
select:focus {
  border-color: var(--accent);
}

input[type='color'] {
  padding: 2px;
  height: 34px;
}

input[type='checkbox'] {
  width: 14px;
  height: 14px;
  accent-color: var(--accent);
  padding: 0;
  flex: 0 0 14px;
}

.hint {
  font-size: 11px;
  color: var(--muted);
  line-height: 1.5;
}

.err {
  font-size: 11px;
  color: var(--danger);
  line-height: 1.5;
}

.dim {
  color: var(--muted);
}

.small {
  font-size: 11px;
}

.nowrap {
  white-space: nowrap;
}

.right {
  text-align: right;
}

.note {
  margin: 0;
  padding: 9px 11px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--panel-2);
  color: var(--muted);
  font-size: 11.5px;
  line-height: 1.7;
}

.check {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  font-size: 12.5px;
  color: var(--text);
  cursor: pointer;
}

.check > span {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.danger-check > span {
  color: var(--danger-text);
}

.box {
  border: 1px solid var(--border);
  border-radius: 10px;
  background: var(--panel-2);
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.box-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12.5px;
  font-weight: 600;
}

.box-actions {
  display: flex;
  gap: 8px;
}

.kv {
  display: flex;
  gap: 8px;
  align-items: baseline;
  font-size: 11.5px;
  line-height: 1.6;
}

.kv > span {
  flex: 0 0 132px;
  color: var(--muted);
}

.kv code {
  flex: 1;
  word-break: break-all;
  white-space: pre-wrap;
}

.test {
  border-radius: 8px;
  padding: 10px 11px;
  border: 1px solid var(--border);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.test.ok {
  border-color: var(--success-border);
  background: var(--success-bg);
}

.test.bad {
  border-color: var(--danger-border);
  background: var(--danger-bg);
}

.test-title {
  font-size: 12.5px;
  font-weight: 600;
}

.hostkey {
  border: 1px solid var(--warning-border);
  background: var(--warning-bg);
  border-radius: 8px;
  padding: 11px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.hostkey-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--warning);
}

.hostkey-text {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.7;
  color: var(--warning-text);
}

.table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
}

.table th {
  text-align: left;
  color: var(--muted);
  font-weight: 500;
  font-size: 11px;
  padding: 6px 8px;
  border-bottom: 1px solid var(--border);
  white-space: nowrap;
}

.table td {
  padding: 7px 8px;
  border-bottom: 1px solid var(--border);
  vertical-align: top;
}

.table th.right,
.table td.right {
  text-align: right;
}

.dot {
  display: inline-block;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  margin-right: 4px;
}

.env-row {
  display: flex;
  gap: 8px;
  align-items: center;
}

.env-key {
  flex: 0 0 220px;
}

.env-value {
  flex: 1;
}

.banner {
  margin: 0;
  border-radius: 8px;
  padding: 9px 11px;
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
}

.banner.error {
  border: 1px solid var(--danger-border);
  background: var(--danger-bg);
  color: var(--danger-text);
}

.foot-banner {
  border-radius: 0;
  border-left: none;
  border-right: none;
  border-bottom: none;
}

.empty {
  color: var(--muted);
  font-size: 12px;
  padding: 14px 8px;
  margin: 0;
}

.mini {
  background: transparent;
  border: 1px solid transparent;
  color: var(--muted);
  border-radius: 6px;
  padding: 3px 6px;
  font-size: 11px;
  cursor: pointer;
}

.mini:hover {
  color: var(--text);
  border-color: var(--border);
  background: var(--surface-hover);
}

.mini.danger {
  color: #fff;
  background: var(--danger);
  border-color: var(--danger);
}

.modal {
  width: 720px;
  max-width: calc(100vw - 32px);
  height: min(660px, calc(100vh - 32px));
  border-radius: 10px;
}

.modal-head {
  height: 52px;
  box-sizing: border-box;
  padding: 0 16px 0 20px;
  background: var(--panel);
}

.head-title {
  min-width: 0;
  display: flex;
  align-items: baseline;
  gap: 10px;
}

.modal-head h2 {
  flex: 0 0 auto;
  font-size: 15px;
}

.head-target {
  overflow: hidden;
  color: var(--muted);
  font-size: 11.5px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.icon-btn {
  width: 30px;
  height: 30px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: var(--muted);
  cursor: pointer;
}

.icon-btn:hover {
  border-color: var(--border);
  background: var(--surface-hover);
  color: var(--text);
}

.tabs-bar {
  flex: 0 0 48px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-bottom: 1px solid var(--border);
  background: var(--panel);
}

.tabs {
  flex: 0 0 auto;
  height: 32px;
  align-items: center;
  gap: 2px;
  padding: 3px;
  border: 0;
  border-radius: 7px;
  background: var(--panel-2);
}

.tab {
  flex: 0 0 84px;
  height: 26px;
  padding: 0 12px;
  border: 0;
  border-radius: 5px;
  font-size: 12px;
  line-height: 26px;
}

.tab:hover {
  background: var(--surface-hover);
}

.tab.active {
  margin: 0;
  padding: 0 12px;
  border: 0;
  background: var(--panel);
  color: var(--text);
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.18);
}

.modal-body {
  padding: 20px;
  gap: 0;
  background: var(--panel);
}

.tab-panel {
  width: 100%;
  min-height: 100%;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.grid2,
.row {
  gap: 16px;
}

.field {
  gap: 6px;
}

.field.port,
.field.color {
  width: auto;
  max-width: none;
  flex: 1 1 0;
}

.lbl {
  height: 16px;
  line-height: 16px;
  color: var(--text);
  font-size: 12px;
  font-weight: 500;
}

input,
select {
  width: 100%;
  height: 36px;
  box-sizing: border-box;
  border-radius: 6px;
  padding: 0 10px;
  transition: border-color 0.12s, box-shadow 0.12s, background 0.12s;
}

input:hover,
select:hover {
  border-color: var(--border-strong);
}

input:focus,
select:focus {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft);
}

input[type='color'] {
  height: 36px;
}

.color-control {
  width: 100%;
  height: 36px;
  display: flex;
  align-items: center;
  gap: 9px;
  box-sizing: border-box;
  padding: 5px 10px 5px 6px;
  border: 1px solid var(--border);
  border-radius: 6px;
  background: var(--input);
}

.color-control:hover {
  border-color: var(--border-strong);
}

.color-control:focus-within {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft);
}

.color-control input[type='color'] {
  width: 28px;
  height: 24px;
  flex: 0 0 28px;
  padding: 0;
  border: 0;
  border-radius: 4px;
  background: transparent;
  box-shadow: none;
  cursor: pointer;
}

.color-control code {
  color: var(--muted);
  font-size: 11.5px;
}

input[type='checkbox'] {
  width: 14px;
  height: 14px;
}

.hint,
.err {
  min-height: 16px;
  line-height: 16px;
}

.note {
  padding: 10px 12px;
  border-radius: 6px;
  line-height: 1.55;
}

.box {
  border-radius: 8px;
  padding: 14px;
  gap: 12px;
}

.proxy-panel {
  gap: 18px;
}

.proxy-header-grid {
  align-items: start;
}

.proxy-fields {
  min-height: 230px;
  display: flex;
  flex-direction: column;
  gap: 18px;
  padding-top: 2px;
  border-top: 1px solid var(--border);
}

.proxy-fields > :first-child {
  margin-top: 16px;
}

.proxy-empty {
  min-height: 132px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  border: 1px dashed var(--border-strong);
  border-radius: 8px;
  background: var(--panel-2);
  color: var(--muted);
}

.proxy-empty > svg {
  flex: 0 0 auto;
  color: var(--accent);
}

.proxy-empty > div {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.proxy-empty strong {
  color: var(--text);
  font-size: 12.5px;
  font-weight: 600;
}

.proxy-empty span {
  font-size: 11.5px;
}

.proxy-endpoint-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}

.modal-foot {
  flex: 0 0 64px;
  min-width: 0;
  box-sizing: border-box;
  justify-content: space-between;
  gap: 16px;
  padding: 12px 16px 12px 20px;
  background: var(--panel-2);
}

.test-actions,
.foot-actions {
  display: flex;
  align-items: center;
  gap: 10px;
}

.test-actions {
  min-width: 0;
  flex: 1 1 auto;
}

.foot-actions {
  flex: 0 0 auto;
  gap: 8px;
}

.modal-foot .btn {
  height: 34px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 0 14px;
  white-space: nowrap;
}

.test-btn {
  flex: 0 0 auto;
}

.connection-state {
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--muted);
  font-size: 11.5px;
}

.connection-state > svg {
  flex: 0 0 auto;
}

.connection-state > span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.connection-state.success {
  color: var(--success-text);
}

.connection-state.danger {
  color: var(--danger-text);
}

.spin {
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.env-row {
  min-height: 36px;
}

.env-row .mini {
  width: 30px;
  height: 30px;
  flex: 0 0 30px;
  padding: 0;
}

.hostkey-mismatch-box {
  margin-top: 12px;
  padding: 12px 14px;
  border-radius: 10px;
  border: 1px solid var(--danger-border);
  background: var(--danger-bg);
  color: var(--danger-text);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.hostkey-mismatch-copy {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 12px;
}

.hostkey-mismatch-copy p {
  margin: 0;
  opacity: 0.9;
}

.hostkey-mismatch-box .btn.danger {
  align-self: flex-start;
  background: var(--danger);
  border-color: var(--danger);
  color: #fff;
}

@media (max-width: 640px) {
  .modal {
    max-width: calc(100vw - 16px);
    height: calc(100vh - 16px);
  }

  .tabs {
    width: calc(100% - 24px);
  }

  .tab {
    flex: 1 1 0;
    padding: 0 6px;
  }

  .grid2,
  .proxy-endpoint-grid {
    grid-template-columns: 1fr;
  }

  .row {
    flex-wrap: wrap;
  }

  .field.port,
  .field.color {
    width: 100%;
    max-width: none;
    flex-basis: 100%;
  }

  .connection-state {
    display: none;
  }
}
</style>
