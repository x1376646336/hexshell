<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { model } from '../../wailsjs/go/models'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import {
  DeleteTunnel,
  SaveTunnel,
  StartTunnel,
  StopTunnel,
  TunnelStatuses,
} from '../../wailsjs/go/main/App'
import { errorText } from '../lib/api'

const props = defineProps<{ assets: model.Asset[]; sessionId: string }>()
const emit = defineEmits<{ (e: 'close'): void }>()

type TunnelKind = 'local' | 'remote' | 'localSocks5' | 'remoteSocks5'

const TUNNEL_TYPES: Array<{ value: TunnelKind; label: string }> = [
  { value: 'local', label: '本地转发 -L' },
  { value: 'remote', label: '远程转发 -R' },
  { value: 'localSocks5', label: '本地 SOCKS5 -D' },
  { value: 'remoteSocks5', label: '远程 SOCKS5' },
]

const SOCKS_TYPES: TunnelKind[] = ['localSocks5', 'remoteSocks5']
const REMOTE_TYPES: TunnelKind[] = ['remote', 'remoteSocks5']

const selectedAssetId = ref('')
const statuses = ref<model.TunnelStatus[]>([])
const loadingStatuses = ref(false)
const error = ref('')
const notice = ref('')

/** Two-step delete confirmation: the tunnel id awaiting the second click. */
const confirmDeleteId = ref('')
const busyTunnelId = ref('')

/** Editor state; null closes the inline editor. */
const editorOpen = ref(false)
const editing = ref<model.Tunnel | null>(null)
const saving = ref(false)

/** Locally refreshed tunnels per asset, so edits show without a parent reload. */
const localTunnels = ref<Record<string, model.Tunnel[]>>({})

let offTunnelStatus: (() => void) | null = null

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

/** Live status for one tunnel, if the backend currently knows about it. */
function statusFor(tunnelID: string): model.TunnelStatus | null {
  return statuses.value.find((s) => s.tunnelID === tunnelID) ?? null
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

function targetLabel(t: model.Tunnel): string {
  if (isSocks(t.type)) {
    return isRemote(t.type) ? '远端 SOCKS 代理' : '本机 SOCKS 代理'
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
  const match = assets.value.find((a) => a.id === props.sessionId)
  if (match) return match.id
  return assets.value.length > 0 ? assets.value[0].id : ''
}

/** Refresh the status list; failures stay visible. */
async function refreshStatuses() {
  loadingStatuses.value = true
  try {
    const list = await TunnelStatuses()
    statuses.value = Array.isArray(list) ? list : []
  } catch (e) {
    error.value = `读取隧道状态失败：${errorText(e)}`
  } finally {
    loadingStatuses.value = false
  }
}

function applyStatus(status: model.TunnelStatus) {
  const next = statuses.value.filter((s) => s.tunnelID !== status.tunnelID)
  next.push(status)
  statuses.value = next
}

onMounted(async () => {
  selectedAssetId.value = defaultAssetId()
  offTunnelStatus = EventsOn('tunnel:status', (payload: model.TunnelStatus) => {
    if (!payload || payload.assetID !== selectedAssetId.value) return
    applyStatus(payload)
    if (payload.state === 'error' && payload.message) {
      error.value = `${payload.name || payload.tunnelID}：${payload.message}`
    }
  })
  await refreshStatuses()
})

onBeforeUnmount(() => {
  offTunnelStatus?.()
  offTunnelStatus = null
})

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
    autoStart: false,
    disabled: false,
    note: '',
    color: '',
  })
  editorOpen.value = true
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
}

function closeEditor() {
  editorOpen.value = false
  editing.value = null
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
  if (!t) return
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

  saving.value = true
  try {
    const saved = await SaveTunnel(
      new model.TunnelInput({
        assetID: selectedAssetId.value,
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
    const current = [...tunnels.value]
    const index = current.findIndex((x) => x.id === saved.id)
    if (index >= 0) current[index] = saved
    else current.push(saved)
    localTunnels.value = { ...localTunnels.value, [selectedAssetId.value]: current }
    closeEditor()
    notice.value = '已保存隧道配置。'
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
  error.value = ''
  busyTunnelId.value = t.id
  try {
    await DeleteTunnel(selectedAssetId.value, t.id)
    localTunnels.value = {
      ...localTunnels.value,
      [selectedAssetId.value]: tunnels.value.filter((x) => x.id !== t.id),
    }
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
  error.value = ''
  notice.value = ''
  busyTunnelId.value = t.id
  try {
    await StopTunnel(props.sessionId, t.id)
    statuses.value = statuses.value.filter((s) => s.tunnelID !== t.id)
    notice.value = `${t.name || t.id}：已停止`
  } catch (e) {
    error.value = `停止隧道失败：${errorText(e)}`
    await refreshStatuses()
  } finally {
    busyTunnelId.value = ''
  }
}
</script>

<template>
  <div class="modal-backdrop">
    <div class="modal">
      <header class="modal-head">
        <h2>隧道管理</h2>
        <button class="mini" title="关闭" @click="emit('close')">✕</button>
      </header>

      <div class="toolbar">
        <label class="field host">
          <span>主机</span>
          <select v-model="selectedAssetId" @change="selectAsset(selectedAssetId)">
            <option v-if="assets.length === 0" value="">（没有可用主机）</option>
            <option v-for="a in assets" :key="a.id" :value="a.id">
              {{ a.name || `${a.user}@${a.host}` }}
            </option>
          </select>
        </label>
        <label class="field status-filter">
          <span>运行状态（{{ statuses.length }} 条）</span>
          <button class="btn" :disabled="loadingStatuses" @click="refreshStatuses">
            {{ loadingStatuses ? '刷新中…' : '刷新状态' }}
          </button>
        </label>
        <button class="btn primary new" :disabled="selectedAssetId === ''" @click="openNew">
          ＋ 新增隧道
        </button>
      </div>

      <div class="modal-body">
        <p v-if="error" class="error">{{ error }}</p>
        <p v-if="notice" class="notice">{{ notice }}</p>

        <p v-if="assets.length === 0" class="empty">还没有保存的主机，先创建连接再配置隧道。</p>
        <p v-else-if="tunnels.length === 0" class="empty">
          「{{ currentAsset?.name || currentAsset?.host || '当前主机' }}」还没有隧道规则。
        </p>

        <table v-else class="tunnels">
          <thead>
            <tr>
              <th>类型</th>
              <th>绑定</th>
              <th>目标</th>
              <th>自动启动</th>
              <th>运行状态</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            <template v-for="t in tunnels" :key="t.id">
              <tr :class="{ disabled: t.disabled }">
                <td>
                  <div class="name">{{ t.name || '(未命名)' }}</div>
                  <div class="sub">{{ typeLabel(t.type) }}</div>
                </td>
                <td class="mono">{{ t.bindIp || '127.0.0.1' }}:{{ t.bindPort }}</td>
                <td class="mono">
                  {{ targetLabel(t) }}
                  <div v-if="isSocks(t.type) && !isRemote(t.type)" class="sub">
                    浏览器 SOCKS5 填 {{ socksEndpoint(t) }}
                  </div>
                </td>
                <td>{{ t.autoStart ? '是' : '否' }}</td>
                <td>
                  <span class="state" :class="stateOf(t.id)">{{ stateLabel(t.id) }}</span>
                  <div v-if="statusFor(t.id)?.message" class="sub">{{ statusFor(t.id)?.message }}</div>
                </td>
                <td class="actions">
                  <button
                    v-if="stateOf(t.id) === 'running'"
                    class="mini"
                    :disabled="busyTunnelId === t.id"
                    @click="stop(t)"
                  >
                    停止
                  </button>
                  <button
                    v-else
                    class="mini"
                    :disabled="busyTunnelId === t.id || !sessionId"
                    :title="sessionId ? '在当前会话上启动' : '当前没有可用会话'"
                    @click="start(t)"
                  >
                    启动
                  </button>
                  <button class="mini" @click="openEdit(t)">编辑</button>
                  <button class="mini danger" @click="askDelete(t.id)">删除</button>
                </td>
              </tr>
              <tr v-if="confirmDeleteId === t.id" class="confirm-row">
                <td colspan="6">
                  <div class="confirm">
                    <span>确定删除隧道「{{ t.name || t.id }}」？正在运行的会话不会被自动关闭。</span>
                    <div class="confirm-actions">
                      <button class="btn ghost" @click="confirmDeleteId = ''">取消</button>
                      <button class="btn danger" :disabled="busyTunnelId === t.id" @click="doDelete(t)">
                        {{ busyTunnelId === t.id ? '删除中…' : '确认删除' }}
                      </button>
                    </div>
                  </div>
                </td>
              </tr>
              <tr v-if="isSocks(t.type)" class="hint-row">
                <td colspan="6">
                  SOCKS5 使用提示：把浏览器或插件的代理设置为 SOCKS5
                  <code>{{ socksEndpoint(t) }}</code>（无需用户名密码）。
                  <template v-if="isRemote(t.type)">
                    远程 SOCKS5 在服务器侧监听，需在 sshd_config 中设置
                    <code>AllowTcpForwarding yes</code>。
                  </template>
                </td>
              </tr>
            </template>
          </tbody>
        </table>

        <section v-if="editorOpen && editing" class="editor">
          <h3>{{ editing.id === '' ? '新增隧道' : '编辑隧道' }}</h3>

          <div class="row">
            <label class="field grow">
              <span>名称</span>
              <input v-model="editing.name" placeholder="留空自动使用 绑定IP:端口" />
            </label>
            <label class="field">
              <span>类型</span>
              <select v-model="editing.type">
                <option v-for="t in TUNNEL_TYPES" :key="t.value" :value="t.value">{{ t.label }}</option>
              </select>
            </label>
          </div>

          <div class="row">
            <label class="field grow">
              <span>绑定 IP</span>
              <input v-model="editing.bindIp" placeholder="127.0.0.1" />
            </label>
            <label class="field narrow">
              <span>绑定端口</span>
              <input v-model.number="editing.bindPort" type="number" min="1" max="65535" />
            </label>
          </div>

          <div v-if="!isSocksEditor" class="row">
            <label class="field grow">
              <span>目标 IP</span>
              <input v-model="editing.targetHost" placeholder="10.0.0.5 或 db.internal" />
            </label>
            <label class="field narrow">
              <span>目标端口</span>
              <input v-model.number="editing.targetPort" type="number" min="1" max="65535" />
            </label>
          </div>
          <small v-else class="hint">SOCKS5 类型代理全部 TCP 流量，不需要填写目标地址与端口。</small>

          <div class="checks">
            <label class="check">
              <input v-model="editing.autoStart" type="checkbox" />
              <span>自动启动</span>
            </label>
            <label class="check">
              <input v-model="editing.disabled" type="checkbox" />
              <span>禁用</span>
            </label>
          </div>

          <label class="field">
            <span>备注</span>
            <input v-model="editing.note" placeholder="可选" />
          </label>

          <small class="hint">
            远程转发（-R / 远程 SOCKS5）由服务器侧监听端口，需要在服务器的 sshd_config 中设置
            <code>AllowTcpForwarding yes</code>，否则会启动失败。
          </small>
          <small v-if="isRemoteEditor" class="hint">
            绑定 IP/端口是远端服务器上的监听地址，请确认该端口未被占用且防火墙放行。
          </small>

          <div class="editor-actions">
            <button class="btn ghost" @click="closeEditor">取消</button>
            <button class="btn primary" :disabled="saving" @click="saveEditor">
              {{ saving ? '保存中…' : '保存隧道' }}
            </button>
          </div>
        </section>

        <p v-else-if="currentAsset" class="hint">
          提示：远程转发类型需要在服务器的 sshd_config 中启用
          <code>AllowTcpForwarding yes</code>；SOCKS5 可把浏览器或插件指向
          <code>127.0.0.1:&lt;绑定端口&gt;</code>。
        </p>
      </div>

      <footer class="modal-foot">
        <span class="foot-hint">隧道运行在当前会话 {{ sessionId || '（无）' }} 上</span>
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
  z-index: 42;
}
.modal {
  width: 880px;
  max-width: calc(100vw - 40px);
  height: min(680px, calc(100vh - 40px));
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
  align-items: flex-end;
  gap: 10px;
  padding: 10px 16px;
  border-bottom: 1px solid var(--border);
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
table.tunnels th {
  text-align: left;
  font-weight: 500;
  color: var(--muted);
  font-size: 11px;
  padding: 6px 8px;
  border-bottom: 1px solid var(--border);
  white-space: nowrap;
}
table.tunnels td {
  padding: 8px;
  border-bottom: 1px solid var(--border);
  vertical-align: top;
}
tr.disabled .name,
tr.disabled .mono {
  opacity: 0.55;
}
.name {
  font-size: 12.5px;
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
  font-size: 11px;
  border: 1px solid var(--border);
  border-radius: 5px;
  padding: 1px 6px;
  color: var(--muted);
  white-space: nowrap;
}
.state.running {
  color: var(--ok);
  border-color: var(--success-border);
}
.state.error {
  color: var(--danger);
  border-color: var(--danger-border);
}
.actions {
  white-space: nowrap;
  text-align: right;
}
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
</style>
