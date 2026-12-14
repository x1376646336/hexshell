<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  ArrowRight,
  CircleHelp,
  Monitor,
  Pencil,
  Plus,
  RefreshCw,
  Server,
  Share2,
  Trash2,
  X,
} from 'lucide-vue-next'
import { model } from '../../wailsjs/go/models'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import {
  Assets,
  DeleteTunnel,
  SaveTunnel,
  StartTunnel,
  StopTunnel,
  TunnelStatuses,
} from '../../wailsjs/go/main/App'
import { errorText } from '../lib/api'

const props = defineProps<{ assets: model.Asset[]; sessionId: string; assetId: string }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'changed', assetID: string, tunnels: model.Tunnel[]): void }>()

type TunnelKind = 'local' | 'remote' | 'localSocks5' | 'remoteSocks5'

const TUNNEL_TYPES: Array<{ value: TunnelKind; label: string }> = [
  { value: 'local', label: '本地转发 -L' },
  { value: 'remote', label: '远程转发 -R' },
  { value: 'localSocks5', label: '本地 SOCKS5 -D' },
  { value: 'remoteSocks5', label: '远程 SOCKS5' },
]

const FORM_TUNNEL_TYPES: Array<{ value: TunnelKind; label: string }> = [
  { value: 'local', label: '本地转发 (Local)' },
  { value: 'remote', label: '远程转发 (Remote)' },
  { value: 'localSocks5', label: '动态 SOCKS5' },
  { value: 'remoteSocks5', label: '远程 SOCKS5' },
]

const SOCKS_TYPES: TunnelKind[] = ['localSocks5', 'remoteSocks5']
const REMOTE_TYPES: TunnelKind[] = ['remote', 'remoteSocks5']

const selectedAssetId = ref('')
const statuses = ref<model.TunnelStatus[]>([])
const loadingStatuses = ref(false)
const error = ref('')
const notice = ref('')
const viewMode = ref<'rules' | 'new'>('rules')
const now = ref(Date.now())

/** Two-step delete confirmation: the tunnel id awaiting the second click. */
const confirmDeleteId = ref('')
const busyTunnelId = ref('')
const confirmingTunnel = computed<model.Tunnel | null>(() =>
  tunnels.value.find((t) => t.id === confirmDeleteId.value) ?? null,
)

/** Editor state; null closes the inline editor. */
const editorOpen = ref(false)
const editing = ref<model.Tunnel | null>(null)
const saving = ref(false)

/** Locally refreshed tunnels per asset, so edits show without a parent reload. */
const localTunnels = ref<Record<string, model.Tunnel[]>>({})

let offTunnelStatus: (() => void) | null = null
let runtimeTimer: number | null = null

const assets = computed<model.Asset[]>(() => (Array.isArray(props.assets) ? props.assets : []))
const currentAsset = computed<model.Asset | null>(
  () => assets.value.find((a) => a.id === selectedAssetId.value) ?? null,
)
const tunnels = computed<model.Tunnel[]>(() => {
  const id = selectedAssetId.value
  const local = localTunnels.value[id]
  if (local) return local
  const asset = assets.value.find((a) => a.id === id)
  return asset && Array.isArray(asset.tunnels) ? asset.tunnels : []
})

const isSocksEditor = computed(() => isSocks(editing.value?.type ?? 'local'))
const isRemoteEditor = computed(() => REMOTE_TYPES.includes((editing.value?.type ?? 'local') as TunnelKind))
const noteLength = computed(() => editing.value?.note?.length ?? 0)
const visibleFormTunnelTypes = computed(() => {
  if (editing.value?.type === 'remoteSocks5') return FORM_TUNNEL_TYPES
  return FORM_TUNNEL_TYPES.slice(0, 3)
})
const listenLocalOnly = computed({
  get: () => editing.value?.bindIp === '127.0.0.1',
  set: (value: boolean) => {
    if (editing.value) editing.value.bindIp = value ? '127.0.0.1' : '0.0.0.0'
  },
})

/** Live status for one tunnel, if the backend currently knows about it. */
function statusFor(tunnelID: string): model.TunnelStatus | null {
  return statuses.value.find((s) => s.tunnelID === tunnelID && s.sessionID === props.sessionId) ?? null
}

function stateOf(tunnelID: string): string {
  return statusFor(tunnelID)?.state ?? 'stopped'
}

function stateLabel(tunnelID: string): string {
  switch (stateOf(tunnelID)) {
    case 'running':
      return '运行中'
    case 'error':
      return '错误'
    default:
      return '未启动'
  }
}

function isSocks(type: string): boolean {
  return SOCKS_TYPES.includes(type as TunnelKind)
}

function isRemote(type: string): boolean {
  return REMOTE_TYPES.includes(type as TunnelKind)
}

function typeLabel(type: string): string {
  const found = TUNNEL_TYPES.find((t) => t.value === type)
  return found ? found.label : type
}

function typeDisplayLabel(type: string): string {
  if (type === 'local') return '本地转发'
  if (type === 'remote') return '远程转发'
  if (type === 'localSocks5') return '动态 SOCKS5'
  if (type === 'remoteSocks5') return '远程 SOCKS5'
  return typeLabel(type)
}

function typeDescription(type: TunnelKind): string {
  if (type === 'local') return '将本地端口转发到远程主机'
  if (type === 'remote') return '将远程主机端口转发到本地'
  if (type === 'localSocks5') return '建立 SOCKS5 代理，支持多目标访问'
  return '在远程主机建立 SOCKS5 代理'
}

function targetLabel(t: model.Tunnel): string {
  if (isSocks(t.type)) {
    return '—'
  }
  return `${t.targetHost || '—'}:${t.targetPort || '—'}`
}

function socksEndpoint(t: model.Tunnel): string {
  const ip = t.bindIp || '127.0.0.1'
  const port = t.bindPort || 0
  if (isRemote(t.type)) {
    return `在远端服务器上监听 ${ip}:${port}`
  }
  return `127.0.0.1:${port}`
}

function defaultAssetId(): string {
  return props.assetId || ''
}

/** Refresh the status list; failures stay visible. */
async function refreshStatuses() {
  loadingStatuses.value = true
  try {
    const assetID = selectedAssetId.value
    const [list, latestAssets] = await Promise.all([TunnelStatuses(), Assets()])
    statuses.value = Array.isArray(list) ? list : []
    const latest = latestAssets.find((a) => a.id === assetID)
    if (latest) updateTunnels(assetID, latest.tunnels ?? [])
  } catch (e) {
    error.value = `读取隧道状态失败：${errorText(e)}`
  } finally {
    loadingStatuses.value = false
  }
}

function updateTunnels(assetID: string, rules: model.Tunnel[]) {
  localTunnels.value = { ...localTunnels.value, [assetID]: rules }
  emit('changed', assetID, rules)
}

function applyStatus(status: model.TunnelStatus) {
  const next = statuses.value.filter((s) => s.tunnelID !== status.tunnelID || s.sessionID !== status.sessionID)
  next.push(status)
  statuses.value = next
}

onMounted(async () => {
  selectedAssetId.value = defaultAssetId()
  runtimeTimer = window.setInterval(() => { now.value = Date.now() }, 1000)
  offTunnelStatus = EventsOn('tunnel:status', (payload: model.TunnelStatus) => {
    if (!payload || payload.assetID !== selectedAssetId.value || payload.sessionID !== props.sessionId) return
    applyStatus(payload)
    if (payload.state === 'error' && payload.message) {
      error.value = `${payload.name || payload.tunnelID}：${payload.message}`
    }
  })
  await refreshStatuses()
  if (selectedAssetId.value) {
    openNew()
    viewMode.value = 'rules'
  }
})

onBeforeUnmount(() => {
  offTunnelStatus?.()
  offTunnelStatus = null
  if (runtimeTimer !== null) window.clearInterval(runtimeTimer)
  runtimeTimer = null
})

watch(() => props.sessionId, () => { void refreshStatuses() })

// Adopt parent updates (for example after the asset list is refreshed), but keep
// local edits while they are newer than the props.
watch(
  () => props.assets,
  () => {
    if (selectedAssetId.value === '' || !assets.value.some((a) => a.id === selectedAssetId.value)) {
      selectedAssetId.value = defaultAssetId()
    }
    localTunnels.value = {}
  },
  { deep: false },
)

watch(
  () => props.assetId,
  (id) => {
    selectedAssetId.value = id || ''
    viewMode.value = 'rules'
    if (id) {
      openNew()
      viewMode.value = 'rules'
    }
    else {
      editorOpen.value = false
      editing.value = null
    }
  },
  { immediate: true },
)

function selectAsset(id: string) {
  selectedAssetId.value = id
  confirmDeleteId.value = ''
  editorOpen.value = false
  editing.value = null
  notice.value = ''
  error.value = ''
}

function openNew() {
  error.value = ''
  notice.value = ''
  editing.value = new model.Tunnel({
    id: '',
    name: '',
    type: 'local',
    bindIp: '127.0.0.1',
    bindPort: 0,
    targetHost: '',
    targetPort: 0,
    autoStart: true,
    disabled: false,
    note: '',
    color: '',
  })
  editorOpen.value = true
  viewMode.value = 'new'
}

function openEdit(t: model.Tunnel) {
  error.value = ''
  notice.value = ''
  editing.value = new model.Tunnel({
    id: t.id,
    name: t.name,
    type: t.type,
    bindIp: t.bindIp || '127.0.0.1',
    bindPort: t.bindPort,
    targetHost: t.targetHost,
    targetPort: t.targetPort,
    autoStart: t.autoStart,
    disabled: t.disabled,
    note: t.note,
    color: t.color,
  })
  editorOpen.value = true
  viewMode.value = 'new'
}

function closeEditor() {
  editorOpen.value = false
  editing.value = null
  viewMode.value = 'rules'
}

function validate(t: model.Tunnel): string {
  if (!t.bindPort || t.bindPort <= 0 || t.bindPort > 65535) return '绑定端口必须在 1-65535 之间。'
  if (!isSocks(t.type)) {
    if (!t.targetHost.trim()) return '本地/远程转发需要填写目标 IP。'
    if (!t.targetPort || t.targetPort <= 0 || t.targetPort > 65535)
      return '目标端口必须在 1-65535 之间。'
  }
  return ''
}

async function saveEditor() {
  const t = editing.value
  if (!t || saving.value) return
  const assetID = selectedAssetId.value
  const sessionID = props.sessionId
  error.value = ''
  notice.value = ''
  const invalid = validate(t)
  if (invalid) {
    error.value = invalid
    return
  }
  if (selectedAssetId.value === '') {
    error.value = '请先选择一台主机。'
    return
  }

  const wasRunning = Boolean(t.id && sessionID && stateOf(t.id) === 'running')
  saving.value = true
  try {
    const saved = await SaveTunnel(
      new model.TunnelInput({
        assetID,
        tunnel: new model.Tunnel({
          id: t.id,
          name: t.name,
          type: t.type,
          bindIp: t.bindIp || '127.0.0.1',
          bindPort: Number(t.bindPort) || 0,
          targetHost: isSocks(t.type) ? '' : t.targetHost,
          targetPort: isSocks(t.type) ? 0 : Number(t.targetPort) || 0,
          autoStart: t.autoStart,
          disabled: t.disabled,
          note: t.note,
          color: t.color,
        }),
      }),
    )
    const current = [...(localTunnels.value[assetID] ?? assets.value.find((a) => a.id === assetID)?.tunnels ?? [])]
    const index = current.findIndex((x) => x.id === saved.id)
    if (index >= 0) current[index] = saved
    else current.push(saved)
    updateTunnels(assetID, current)
    if (selectedAssetId.value === assetID && editing.value === t) closeEditor()
    if (wasRunning && sessionID) {
      await StopTunnel(sessionID, saved.id)
      statuses.value = statuses.value.filter((s) => s.tunnelID !== saved.id || s.sessionID !== sessionID)
    }
    if (!saved.disabled && sessionID) {
      try {
        const status = await StartTunnel(sessionID, saved.id)
        applyStatus(status)
        notice.value = `${saved.name || saved.id}：已保存并启用`
      } catch (e) {
        error.value = `配置已保存，但启动失败：${errorText(e)}`
      }
    } else {
      notice.value = '已保存端口转发配置。'
    }
  } catch (e) {
    error.value = `保存隧道失败：${errorText(e)}`
  } finally {
    saving.value = false
  }
}

function askDelete(id: string) {
  error.value = ''
  notice.value = ''
  confirmDeleteId.value = confirmDeleteId.value === id ? '' : id
}

async function doDelete(t: model.Tunnel) {
  const assetID = selectedAssetId.value
  const sessionID = props.sessionId
  error.value = ''
  busyTunnelId.value = t.id
  try {
    if (sessionID && stateOf(t.id) === 'running') {
      await StopTunnel(sessionID, t.id)
      statuses.value = statuses.value.filter((s) => s.tunnelID !== t.id || s.sessionID !== sessionID)
    }
    await DeleteTunnel(assetID, t.id)
    updateTunnels(assetID, (localTunnels.value[assetID] ?? tunnels.value).filter((x) => x.id !== t.id))
    confirmDeleteId.value = ''
    if (editing.value?.id === t.id) closeEditor()
    notice.value = '已删除隧道配置。'
  } catch (e) {
    error.value = `删除隧道失败：${errorText(e)}`
  } finally {
    busyTunnelId.value = ''
  }
}

async function start(t: model.Tunnel) {
  error.value = ''
  notice.value = ''
  busyTunnelId.value = t.id
  try {
    const status = await StartTunnel(props.sessionId, t.id)
    applyStatus(status)
    notice.value = `${status.name || t.name || t.id}：${status.message || '已启动'}`
  } catch (e) {
    error.value = `启动隧道失败：${errorText(e)}`
    await refreshStatuses()
  } finally {
    busyTunnelId.value = ''
  }
}

async function stop(t: model.Tunnel) {
  const sessionID = props.sessionId
  error.value = ''
  notice.value = ''
  busyTunnelId.value = t.id
  try {
    await StopTunnel(sessionID, t.id)
    statuses.value = statuses.value.filter((s) => s.tunnelID !== t.id || s.sessionID !== sessionID)
    notice.value = `${t.name || t.id}：已停止`
  } catch (e) {
    error.value = `停止隧道失败：${errorText(e)}`
    await refreshStatuses()
  } finally {
    busyTunnelId.value = ''
  }
}

function statusStartedAt(tunnelID: string): number {
  const started = statusFor(tunnelID)?.startedAt
  const value = started ? Date.parse(started) : NaN
  return Number.isFinite(value) ? value : 0
}

function runtimeLabel(tunnelID: string): string {
  const started = statusStartedAt(tunnelID)
  if (!started || stateOf(tunnelID) !== 'running') return '—'
  const seconds = Math.max(0, Math.floor((now.value - started) / 1000))
  const days = Math.floor(seconds / 86400)
  const hours = Math.floor((seconds % 86400) / 3600)
  const minutes = Math.floor((seconds % 3600) / 60)
  if (days > 0) return `${days}天 ${hours}小时`
  if (hours > 0) return `${hours}小时 ${minutes}分钟`
  return `${Math.max(1, minutes)}分钟`
}

function typeIcon(type: string) {
  if (type === 'remote') return Server
  if (isSocks(type)) return Share2
  return Monitor
}

function typeBadgeClass(type: string): string {
  if (type === 'remote' || type === 'remoteSocks5') return 'remote'
  if (isSocks(type)) return 'socks'
  return 'local'
}
</script>

<template>
  <div class="modal-backdrop tunnel-manager-backdrop">
    <div class="modal tunnel-manager-modal">
      <header class="modal-head">
        <div class="modal-title-wrap">
          <span class="modal-icon"><Share2 :size="25" /></span>
          <div>
            <h2>端口转发</h2>
            <p>当前会话：{{ currentAsset ? (currentAsset.name || `${currentAsset.user || ''}@${currentAsset.host}`) : '未连接' }}</p>
          </div>
        </div>
        <button class="close-btn" title="关闭" aria-label="关闭端口转发" @click="emit('close')"><X :size="18" /></button>
      </header>

      <div class="toolbar">
        <div class="view-tabs" role="tablist" aria-label="端口转发视图">
          <button class="view-tab" :class="{ active: viewMode === 'rules' }" role="tab" :aria-selected="viewMode === 'rules'" @click="viewMode = 'rules'">端口映射规则</button>
          <button class="view-tab" :class="{ active: viewMode === 'new' }" role="tab" :aria-selected="viewMode === 'new'" @click="openNew">新建端口映射</button>
        </div>
        <span class="toolbar-spacer"></span>
        <button class="btn icon-btn" :disabled="loadingStatuses" title="刷新规则和状态" @click="refreshStatuses"><RefreshCw :size="14" :class="{ spin: loadingStatuses }" /></button>
        <button class="btn primary new" :disabled="selectedAssetId === ''" @click="openNew"><Plus :size="15" /> 新建端口映射</button>
      </div>

      <div class="modal-body">
        <p v-if="error" class="error">{{ error }}</p>
        <p v-if="notice" class="notice">{{ notice }}</p>

        <p v-if="!currentAsset" class="empty">当前没有可用 SSH 会话，请先建立连接。</p>
        <section v-else class="rules-card">
          <div v-if="tunnels.length === 0" class="empty table-empty">当前会话还没有端口映射规则。</div>
          <table v-else class="tunnels">
            <thead>
              <tr>
                <th>#</th><th>类型</th><th>本地地址</th><th></th><th>目标地址</th><th>状态</th><th>运行时长</th><th>操作</th>
              </tr>
            </thead>
            <tbody>
              <template v-for="(t, index) in tunnels" :key="t.id">
                <tr :class="{ disabled: t.disabled }">
                  <td class="index">{{ index + 1 }}</td>
                  <td>
                    <div class="type-badge" :class="typeBadgeClass(t.type)"><component :is="typeIcon(t.type)" :size="13" />{{ typeDisplayLabel(t.type) }}</div>
                  </td>
                  <td class="mono">{{ t.bindIp || '127.0.0.1' }}:{{ t.bindPort }}</td>
                  <td class="arrow"><ArrowRight :size="15" /></td>
                  <td class="mono">{{ targetLabel(t) }}</td>
                  <td class="state-cell">
                    <span class="state" :class="stateOf(t.id)"><span class="state-dot" :class="stateOf(t.id)"></span>{{ stateLabel(t.id) }}</span>
                  </td>
                  <td class="runtime">{{ runtimeLabel(t.id) }}</td>
                  <td class="actions">
                    <div class="actions-inner">
                      <button class="switch" :class="{ on: stateOf(t.id) === 'running' }" :disabled="busyTunnelId === t.id || !sessionId" :aria-label="stateOf(t.id) === 'running' ? '停止转发' : '启动转发'" @click="stateOf(t.id) === 'running' ? stop(t) : start(t)"><span></span></button>
                      <button class="icon-action" title="编辑" @click="openEdit(t)"><Pencil :size="15" /></button>
                      <button class="icon-action danger" title="删除" @click="askDelete(t.id)"><Trash2 :size="15" /></button>
                    </div>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>
        </section>

        <section v-if="editorOpen && editing" class="editor">
          <h3>{{ editing.id === '' ? '新建端口映射' : '编辑端口映射' }}</h3>
          <p class="editor-intro">选择转发类型并填写监听和目标地址，保存后可立即启用。</p>

          <div class="form-label">转发类型</div>
          <div class="type-options">
            <button v-for="t in visibleFormTunnelTypes" :key="t.value" type="button" class="type-option" :class="{ selected: editing.type === t.value }" @click="editing.type = t.value">
              <span class="type-option-icon"><component :is="typeIcon(t.value)" :size="20" /></span>
              <span class="type-option-copy"><strong>{{ t.label }}</strong><small>{{ typeDescription(t.value) }}</small></span>
              <span v-if="editing.type === t.value" class="type-option-check">✓</span>
            </button>
          </div>

          <div class="address-grid">
            <div class="address-field">
              <div class="field-title">本地地址 <CircleHelp :size="14" /></div>
              <div class="address-inputs">
                <input v-model="editing.bindIp" aria-label="本地 IP" placeholder="127.0.0.1" />
                <input v-model.number="editing.bindPort" aria-label="本地端口" type="number" min="1" max="65535" placeholder="8080" />
              </div>
              <label class="check local-only"><input v-model="listenLocalOnly" type="checkbox" />仅监听本地地址（127.0.0.1）<CircleHelp :size="14" /></label>
            </div>
            <div v-if="!isSocksEditor" class="address-field">
              <div class="field-title">目标地址 <CircleHelp :size="14" /></div>
              <div class="address-inputs target-inputs">
                <input v-model="editing.targetHost" aria-label="目标 IP" placeholder="10.0.0.12" />
                <input v-model.number="editing.targetPort" aria-label="目标端口" type="number" min="1" max="65535" placeholder="8080" />
              </div>
            </div>
            <div v-else class="socks-tip"><Share2 :size="18" /><span>SOCKS5 会根据客户端请求动态连接目标地址，不需要填写目标 IP 和端口。</span></div>
          </div>

          <label class="field note-field">
            <span>备注（可选）</span>
            <div class="note-input-wrap"><input v-model="editing.note" maxlength="50" placeholder="例如：数据库访问、本地开发调试等" /><em>{{ noteLength }}/50</em></div>
          </label>

          <small class="hint">
            远程转发（-R / 远程 SOCKS5）由服务器侧监听端口，需要在服务器的 sshd_config 中设置
            <code>AllowTcpForwarding yes</code>，否则会启动失败。
          </small>
          <small v-if="isRemoteEditor" class="hint">
            绑定 IP/端口是远端服务器上的监听地址，请确认该端口未被占用且防火墙放行。
          </small>

          <label class="check">
            <input v-model="editing.autoStart" type="checkbox" />
            建立 SSH 连接时自动启动此隧道
          </label>
          <div class="editor-actions">
            <button class="btn ghost" @click="closeEditor">取消</button>
            <button class="btn primary save" :disabled="saving" @click="saveEditor">{{ saving ? '保存中…' : editing.id ? '保存并启用' : '创建并启用' }}</button>
          </div>
        </section>
      </div>

      <footer class="modal-foot">
        <span class="foot-hint">隧道运行在当前会话 {{ sessionId || '（无）' }} 上</span>
        <button class="btn ghost" @click="emit('close')">关闭</button>
      </footer>
    </div>

    <Teleport to="body">
      <div v-if="confirmingTunnel" class="tunnel-confirm-overlay" @click.self="confirmDeleteId = ''">
        <section class="tunnel-confirm-dialog" role="alertdialog" aria-modal="true" aria-labelledby="tunnel-confirm-title">
          <header class="tunnel-confirm-head">
            <span class="tunnel-confirm-icon"><Trash2 :size="18" /></span>
            <span class="tunnel-confirm-titles">
              <strong id="tunnel-confirm-title">删除端口转发规则</strong>
              <small>{{ typeDisplayLabel(confirmingTunnel.type) }}</small>
            </span>
            <button class="close-btn" title="关闭" aria-label="取消删除" @click="confirmDeleteId = ''"><X :size="15" /></button>
          </header>

          <div class="tunnel-confirm-body">
            <div class="tunnel-confirm-pill">
              <component :is="typeIcon(confirmingTunnel.type)" :size="14" />
              <span class="mono">{{ confirmingTunnel.bindIp || '127.0.0.1' }}:{{ confirmingTunnel.bindPort }}</span>
              <ArrowRight :size="13" />
              <span class="mono">{{ targetLabel(confirmingTunnel) }}</span>
            </div>
            <p class="tunnel-confirm-text">
              确定删除隧道「{{ confirmingTunnel.name || `${confirmingTunnel.bindIp || '127.0.0.1'}:${confirmingTunnel.bindPort}` }}」吗？如果该转发正在运行，将会先自动停止。
            </p>
          </div>

          <footer class="tunnel-confirm-actions">
            <button class="btn tunnel-confirm-cancel" :disabled="busyTunnelId === confirmingTunnel.id" @click="confirmDeleteId = ''">取消</button>
            <button class="btn tunnel-confirm-danger" :disabled="busyTunnelId === confirmingTunnel.id" @click="doDelete(confirmingTunnel)">
              {{ busyTunnelId === confirmingTunnel.id ? '删除中…' : '确认删除' }}
            </button>
          </footer>
        </section>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(15, 23, 42, 0.24);
  backdrop-filter: blur(10px) saturate(130%);
  -webkit-backdrop-filter: blur(10px) saturate(130%);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 42;
}
:global(:root[data-theme='dark'] .tunnel-manager-backdrop) {
  background: rgba(4, 7, 12, 0.56);
}
.modal {
  width: 880px;
  max-width: calc(100vw - 40px);
  height: min(680px, calc(100vh - 40px));
  display: flex;
  flex-direction: column;
  background: rgba(248, 251, 254, 0.86);
  backdrop-filter: blur(26px) saturate(185%);
  -webkit-backdrop-filter: blur(26px) saturate(185%);
  border: 1px solid rgba(255, 255, 255, 0.78);
  border-radius: 16px;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.9),
    0 24px 60px rgba(15, 23, 42, 0.18),
    0 4px 14px rgba(15, 23, 42, 0.08);
  overflow: hidden;
}
:global(:root[data-theme='dark'] .tunnel-manager-modal) {
  background: rgba(22, 27, 36, 0.86);
  border-color: rgba(255, 255, 255, 0.12);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.12),
    0 28px 68px rgba(0, 0, 0, 0.58),
    0 4px 16px rgba(0, 0, 0, 0.34);
}
.modal-head {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 16px;
  border-bottom: 1px solid var(--border);
}
.modal-title-wrap {
  display: flex;
  align-items: center;
  gap: 12px;
}
.modal-title-wrap p {
  margin: 3px 0 0;
  color: var(--muted);
  font-size: 11px;
}
.modal-icon {
  width: 40px;
  height: 40px;
  display: grid;
  place-items: center;
  color: var(--accent);
  background: var(--accent-soft);
  border-radius: 10px;
}
.close-btn {
  display: grid;
  width: 30px;
  height: 30px;
  place-items: center;
  color: var(--muted);
  background: transparent;
  border: 0;
  border-radius: 6px;
  cursor: pointer;
}
.close-btn:hover,
.close-btn:focus-visible {
  color: var(--text);
  background: var(--surface-hover);
}
.modal-head h2 {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
}
.toolbar {
  display: flex;
  align-items: flex-end;
  gap: 10px;
  padding: 10px 16px;
  border-bottom: 1px solid var(--border);
}
.view-tabs {
  display: flex;
  align-self: stretch;
  gap: 4px;
}
.view-tab {
  position: relative;
  padding: 0 12px;
  color: var(--muted);
  background: transparent;
  border: 0;
  border-bottom: 2px solid transparent;
  cursor: pointer;
  font-size: 12px;
}
.view-tab.active {
  color: var(--accent);
  border-bottom-color: var(--accent);
}
.view-tab span {
  margin-left: 4px;
  color: inherit;
  font-size: 10px;
}
.toolbar-spacer {
  flex: 1;
}
.icon-btn {
  width: 34px;
  justify-content: center;
  padding-inline: 0;
}
.spin {
  animation: spin 0.8s linear infinite;
}
@keyframes spin {
  to { transform: rotate(360deg); }
}
.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}
.field > span {
  font-size: 11.5px;
  color: var(--muted);
}
.field.host {
  flex: 1;
  min-width: 0;
}
.field.status-filter {
  flex: 0 0 auto;
}
.grow {
  flex: 1;
  min-width: 0;
}
.narrow {
  flex: 0 0 130px;
}
input,
select {
  height: 34px;
  box-sizing: border-box;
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
.new {
  flex: 0 0 auto;
}
.modal-body {
  flex: 1;
  min-height: 0;
  overflow-x: hidden;
  overflow-y: auto;
  scrollbar-gutter: stable;
  padding: 14px 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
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
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
table.tunnels {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
}
table.tunnels th:first-child,
table.tunnels td.index {
  width: 34px;
  color: var(--muted);
  text-align: center;
  font-variant-numeric: tabular-nums;
}
table.tunnels th:nth-child(4),
table.tunnels td.arrow {
  width: 28px;
  color: var(--muted);
  text-align: center;
}
table.tunnels th:nth-child(7),
table.tunnels td.runtime {
  width: 92px;
  text-align: left;
}
table.tunnels th:last-child,
table.tunnels td.actions {
  width: 118px;
  text-align: right;
}
table.tunnels th {
  text-align: left;
  font-weight: 500;
  color: var(--muted);
  font-size: 11px;
  padding: 9px 10px;
  background: rgba(15, 23, 42, 0.025);
  border-bottom: 1px solid var(--border);
  white-space: nowrap;
}
:global(:root[data-theme='dark'] table.tunnels th) {
  background: rgba(255, 255, 255, 0.03);
}
table.tunnels td {
  padding: 10px;
  border-bottom: 1px solid var(--border);
  vertical-align: middle;
}
table.tunnels tbody tr:last-child td {
  border-bottom: 0;
}
table.tunnels tbody tr:not(.confirm-row):hover td {
  background: rgba(37, 118, 91, 0.04);
}
:global(:root[data-theme='dark'] table.tunnels tbody tr:not(.confirm-row):hover td) {
  background: rgba(255, 255, 255, 0.03);
}
table.tunnels td.arrow svg {
  display: inline-block;
  vertical-align: middle;
}
tr.disabled .name,
tr.disabled .mono {
  opacity: 0.55;
}
.name {
  font-size: 12.5px;
}
.type-badge {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 7px;
  border-radius: 5px;
  font-size: 11px;
  white-space: nowrap;
}
.type-badge.local {
  color: #1677ff;
  background: rgba(22, 119, 255, 0.12);
}
.type-badge.remote {
  color: #7c3aed;
  background: rgba(124, 58, 237, 0.12);
}
.type-badge.socks {
  color: #d97706;
  background: rgba(245, 158, 11, 0.15);
}
.sub {
  font-size: 10.5px;
  color: var(--muted);
  line-height: 1.5;
  word-break: break-all;
}
.mono {
  font-family: Menlo, Monaco, monospace;
  font-size: 11.5px;
}
.state {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  font-weight: 500;
  border: 1px solid var(--border);
  border-radius: 999px;
  padding: 2px 8px;
  color: var(--muted);
  white-space: nowrap;
}
.state-dot {
  display: inline-block;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--muted);
  flex: 0 0 6px;
}
.state-dot.running {
  background: var(--ok);
  box-shadow: 0 0 6px rgba(34, 197, 94, 0.55);
}
.state-dot.error { background: var(--danger); }
.runtime {
  color: var(--muted-strong);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}
.state.running {
  color: var(--ok);
  background: rgba(34, 197, 94, 0.09);
  border-color: rgba(34, 197, 94, 0.28);
}
.state.error {
  color: var(--danger);
  background: rgba(239, 68, 68, 0.09);
  border-color: var(--danger-border);
}
.actions {
  white-space: nowrap;
  text-align: right;
}
.actions-inner {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
}
.switch {
  position: relative;
  width: 34px;
  height: 20px;
  padding: 0;
  background: var(--border-strong);
  border: 0;
  border-radius: 12px;
  cursor: pointer;
  vertical-align: middle;
}
.switch span {
  position: absolute;
  top: 3px;
  left: 3px;
  width: 14px;
  height: 14px;
  background: #fff;
  border-radius: 50%;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.2);
  transition: transform 0.16s ease;
}
.switch.on { background: var(--accent); }
.switch.on span { transform: translateX(14px); }
.switch:disabled { opacity: 0.5; cursor: default; }
.icon-action {
  display: inline-grid;
  width: 28px;
  height: 28px;
  place-items: center;
  color: var(--muted-strong);
  background: transparent;
  border: 1px solid var(--border);
  border-radius: 7px;
  cursor: pointer;
}
.icon-action:hover { color: var(--text); background: var(--surface-hover); }
.icon-action.danger:hover { color: var(--danger); }
.hint-row td {
  border-bottom: 1px solid var(--border);
  color: var(--muted);
  font-size: 11px;
  line-height: 1.6;
  background: var(--surface-subtle);
}
.confirm-row td {
  border-bottom: 1px solid var(--border);
  background: var(--danger-bg);
}
.confirm {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  font-size: 12px;
  color: var(--danger-text);
}
.confirm-actions {
  display: flex;
  gap: 8px;
  flex: 0 0 auto;
}
.btn.danger {
  background: var(--danger);
  border-color: var(--danger);
  color: #fff;
}
.editor {
  border: 1px solid var(--border);
  border-radius: 10px;
  background: var(--panel-2);
  padding: 14px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.editor-intro {
  margin: -6px 0 0;
  color: var(--muted);
  font-size: 11.5px;
}
.editor h3 {
  margin: 0;
  font-size: 13px;
  font-weight: 600;
}
.row {
  display: flex;
  gap: 12px;
  align-items: flex-end;
}
.checks {
  display: flex;
  gap: 18px;
}
.check {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12.5px;
  cursor: pointer;
}
.check input[type='checkbox'] {
  width: 14px;
  height: 14px;
  padding: 0;
  accent-color: var(--accent);
}
.hint {
  font-size: 11px;
  color: var(--muted);
  line-height: 1.7;
}
.editor-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
.notice {
  margin: 0;
  font-size: 12px;
  color: var(--ok);
}
.error {
  margin: 0;
  color: var(--danger);
  font-size: 12px;
  white-space: pre-wrap;
}
.empty {
  margin: 0;
}

/* Prototype-aligned layout: compact rule table followed by the inline creator. */
.modal {
  width: min(900px, calc(100vw - 48px));
  max-width: 900px;
  height: min(790px, calc(100vh - 44px));
  border-radius: 14px;
  border-color: rgba(214, 224, 238, 0.9);
  box-shadow: 0 18px 60px rgba(39, 62, 91, 0.22);
}
.modal-head {
  padding: 20px 22px 17px;
}
.modal-title-wrap {
  gap: 14px;
}
.modal-title-wrap p {
  margin-top: 4px;
  font-size: 12px;
}
.modal-head h2 {
  font-size: 20px;
  line-height: 1.2;
}
.modal-icon {
  width: 42px;
  height: 42px;
  border-radius: 11px;
}
.toolbar {
  align-items: center;
  gap: 14px;
  min-height: 56px;
  padding: 0 20px;
}
.view-tabs {
  gap: 8px;
}
.view-tab {
  padding: 0 15px;
  font-size: 13px;
}
.view-tab span {
  display: none;
}
.modal-body {
  padding: 14px 20px 20px;
  gap: 14px;
}
.modal-foot {
  padding: 10px 20px;
}
.rules-card {
  flex: 0 0 auto;
  overflow: hidden;
  border: 1px solid rgba(15, 23, 42, 0.09);
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.56);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.72);
}

.tunnel-confirm-overlay {
  position: fixed;
  inset: 0;
  z-index: 130;
  display: grid;
  place-items: center;
  background: rgba(15, 23, 42, 0.28);
  backdrop-filter: blur(10px) saturate(130%);
  -webkit-backdrop-filter: blur(10px) saturate(130%);
}
:global(:root[data-theme='dark'] .tunnel-confirm-overlay) {
  background: rgba(4, 7, 12, 0.58);
}

.tunnel-confirm-dialog {
  width: min(420px, 92vw);
  overflow: hidden;
  border-radius: 16px;
  background: rgba(248, 251, 254, 0.88);
  backdrop-filter: blur(26px) saturate(185%);
  -webkit-backdrop-filter: blur(26px) saturate(185%);
  border: 1px solid rgba(255, 255, 255, 0.78);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.9),
    0 24px 60px rgba(15, 23, 42, 0.2),
    0 4px 14px rgba(15, 23, 42, 0.08);
  animation: tunnelConfirmIn 200ms cubic-bezier(0.22, 1.15, 0.36, 1);
}
:global(:root[data-theme='dark'] .tunnel-confirm-dialog) {
  background: rgba(22, 27, 36, 0.88);
  border-color: rgba(255, 255, 255, 0.12);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.12),
    0 28px 68px rgba(0, 0, 0, 0.58),
    0 4px 16px rgba(0, 0, 0, 0.34);
}

.tunnel-confirm-head {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 15px 18px 13px;
  border-bottom: 1px solid rgba(15, 23, 42, 0.07);
}
:global(:root[data-theme='dark'] .tunnel-confirm-head) {
  border-bottom-color: rgba(255, 255, 255, 0.08);
}

.tunnel-confirm-icon {
  width: 36px;
  height: 36px;
  flex: 0 0 36px;
  display: grid;
  place-items: center;
  border-radius: 10px;
  color: #d93838;
  background: linear-gradient(155deg, rgba(239, 68, 68, 0.18), rgba(220, 38, 38, 0.07));
  border: 1px solid rgba(239, 68, 68, 0.24);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.65);
}
:global(:root[data-theme='dark'] .tunnel-confirm-icon) {
  color: #ff7b7b;
  background: linear-gradient(155deg, rgba(248, 113, 113, 0.22), rgba(220, 38, 38, 0.1));
  border-color: rgba(248, 113, 113, 0.28);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.12);
}

.tunnel-confirm-titles {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.tunnel-confirm-titles strong {
  color: var(--text);
  font-size: 14px;
  font-weight: 600;
}
.tunnel-confirm-titles small {
  color: var(--muted);
  font-size: 11px;
}

.tunnel-confirm-body {
  display: flex;
  flex-direction: column;
  gap: 11px;
  padding: 15px 18px 16px;
}

.tunnel-confirm-pill {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  max-width: 100%;
  padding: 8px 11px;
  border-radius: 10px;
  background: rgba(15, 23, 42, 0.045);
  border: 1px solid rgba(15, 23, 42, 0.08);
  color: var(--text);
  font-size: 12px;
  overflow: hidden;
}
:global(:root[data-theme='dark'] .tunnel-confirm-pill) {
  background: rgba(255, 255, 255, 0.05);
  border-color: rgba(255, 255, 255, 0.1);
}

.tunnel-confirm-text {
  margin: 0;
  color: var(--muted);
  font-size: 12.5px;
  line-height: 1.65;
}

.tunnel-confirm-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  padding: 12px 18px 15px;
  background: rgba(15, 23, 42, 0.025);
  border-top: 1px solid rgba(15, 23, 42, 0.06);
}
:global(:root[data-theme='dark'] .tunnel-confirm-actions) {
  background: rgba(255, 255, 255, 0.025);
  border-top-color: rgba(255, 255, 255, 0.07);
}

.btn.tunnel-confirm-cancel {
  min-width: 72px;
  height: 32px;
  border-radius: 9px;
  background: rgba(255, 255, 255, 0.72);
  border: 1px solid rgba(15, 23, 42, 0.12);
  color: var(--text);
  font-weight: 500;
}
.btn.tunnel-confirm-cancel:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.94);
}
:global(:root[data-theme='dark'] .btn.tunnel-confirm-cancel) {
  background: rgba(255, 255, 255, 0.07);
  border-color: rgba(255, 255, 255, 0.14);
}
:global(:root[data-theme='dark'] .btn.tunnel-confirm-cancel:hover:not(:disabled)) {
  background: rgba(255, 255, 255, 0.12);
}

.btn.tunnel-confirm-danger {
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
}
.btn.tunnel-confirm-danger:hover:not(:disabled) {
  color: #ffffff;
  background: linear-gradient(180deg, #f25f5c 0%, #df3d3d 100%);
  border-color: rgba(220, 38, 38, 0.78);
}

@keyframes tunnelConfirmIn {
  from {
    opacity: 0;
    transform: scale(0.95) translateY(6px);
  }
  to {
    opacity: 1;
    transform: scale(1) translateY(0);
  }
}
:global(:root[data-theme='dark'] .rules-card) {
  border-color: rgba(255, 255, 255, 0.1);
  background: rgba(255, 255, 255, 0.035);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.06);
}
.table-empty {
  padding: 32px 16px;
  text-align: center;
  color: var(--muted);
}
table.tunnels {
  font-size: 13px;
  background: var(--panel);
}
table.tunnels th {
  padding: 10px;
  font-size: 12px;
  background: var(--surface-subtle);
}
table.tunnels td {
  padding: 11px 10px;
}
.type-badge {
  padding: 5px 9px;
  border-radius: 6px;
  font-size: 12px;
}
.mono {
  font-size: 12.5px;
}
.state {
  font-size: 12px;
}
.editor {
  border-top: 1px solid #e3eaf4;
  border-right: 0;
  border-bottom: 0;
  border-left: 0;
  border-radius: 0;
  padding: 8px 8px 0;
  gap: 14px;
  background: transparent;
}
.editor h3 {
  font-size: 16px;
  font-weight: 650;
}
.editor-intro {
  margin-top: -7px;
  font-size: 12px;
}
.form-label,
.field-title {
  display: flex;
  align-items: center;
  gap: 5px;
  color: var(--text);
  font-size: 12px;
  font-weight: 600;
}
.type-options {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}
.type-option {
  position: relative;
  min-height: 70px;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 11px 12px;
  color: var(--text);
  background: var(--panel);
  border: 1px solid #dce5f1;
  border-radius: 8px;
  cursor: pointer;
  text-align: left;
}
.type-option:hover,
.type-option.selected {
  color: var(--accent);
  border-color: var(--accent);
  background: rgba(22, 119, 255, 0.05);
}
.type-option-icon {
  display: grid;
  width: 28px;
  height: 28px;
  flex: 0 0 28px;
  place-items: center;
}
.type-option-copy {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 4px;
}
.type-option-copy strong {
  font-size: 13px;
  font-weight: 600;
}
.type-option-copy small {
  color: var(--muted);
  font-size: 11px;
  line-height: 1.35;
}
.type-option-check {
  position: absolute;
  top: 0;
  right: 0;
  width: 22px;
  height: 22px;
  display: grid;
  place-items: center;
  color: #fff;
  background: var(--accent);
  border-radius: 0 7px 0 9px;
  font-size: 13px;
  font-weight: 700;
}
.address-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 20px;
}
.address-field {
  min-width: 0;
}
.address-inputs {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 100px;
  gap: 10px;
  margin-top: 8px;
}
.address-inputs input {
  height: 38px;
  border-radius: 7px;
}
.local-only {
  margin-top: 8px;
  color: var(--muted);
  font-size: 11px;
}
.socks-tip {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 70px;
  padding: 12px;
  color: var(--muted);
  background: var(--surface-subtle);
  border-radius: 8px;
  font-size: 12px;
  line-height: 1.5;
}
.note-field {
  gap: 7px;
}
.note-input-wrap {
  position: relative;
}
.note-input-wrap input {
  width: 100%;
  height: 38px;
  padding-right: 48px;
}
.note-input-wrap em {
  position: absolute;
  top: 50%;
  right: 10px;
  color: var(--muted);
  font-size: 11px;
  font-style: normal;
  transform: translateY(-50%);
}
.editor-actions {
  padding-top: 4px;
}
.editor-actions .save {
  min-width: 120px;
}
@media (max-width: 760px) {
  .modal {
    width: calc(100vw - 24px);
    height: calc(100vh - 24px);
  }
  .type-options,
  .address-grid {
    grid-template-columns: 1fr;
  }
  .toolbar {
    flex-wrap: wrap;
    padding: 0 12px;
  }
  .toolbar .new {
    margin: 8px 0;
  }
}
</style>
