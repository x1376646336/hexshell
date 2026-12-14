<script lang="ts" setup>
import { computed, reactive, ref } from 'vue'
import { SlidersHorizontal, X } from 'lucide-vue-next'
import { model } from '../../wailsjs/go/models'
import { BatchUpdateAssets } from '../../wailsjs/go/main/App'
import { errorText } from '../lib/api'
import WorkbenchHeading from './WorkbenchHeading.vue'

const props = defineProps<{ ids: string[] }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'done', changed: number): void }>()

const AUTH_TYPES: { value: string; label: string }[] = [
  { value: '', label: '不修改' },
  { value: 'password', label: '密码' },
  { value: 'privateKey', label: '私钥' },
  { value: 'agent', label: 'ssh-agent' },
  { value: 'none', label: '不验证' },
]

const CHARSETS: { value: string; label: string }[] = [
  { value: '', label: '不修改' },
  { value: 'auto', label: '自动' },
  { value: 'UTF-8', label: 'UTF-8' },
  { value: 'GB18030', label: 'GB18030（中文）' },
  { value: 'GBK', label: 'GBK' },
  { value: 'BIG5', label: 'BIG5（繁体）' },
  { value: 'ISO-8859-1', label: 'ISO-8859-1' },
]

const ENVIRONMENTS: { value: string; label: string }[] = [
  { value: '', label: '不修改' },
  { value: 'none', label: '无' },
  { value: 'auto', label: '自动' },
  { value: 'dev', label: '开发' },
  { value: 'test', label: '测试' },
  { value: 'prod', label: '生产' },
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

interface FormState {
  authType: string
  privateKeyPath: string
  agentSocket: string
  terminalType: string
  charset: string
  timeout: string
  environment: string
  applyColor: boolean
  color: string
  secret: string
}

const form = reactive<FormState>({
  authType: '',
  privateKeyPath: '',
  agentSocket: '',
  terminalType: '',
  charset: '',
  timeout: '',
  environment: '',
  applyColor: false,
  color: '#4c9aff',
  secret: '',
})

const error = ref('')
const running = ref(false)

const count = computed(() => props.ids.length)

function num(value: unknown, fallback = 0): number {
  if (typeof value === 'number') return Number.isFinite(value) ? value : fallback
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    if (Number.isFinite(parsed)) return parsed
  }
  return fallback
}

/** Returns the first reason the patch would not do anything, or "". */
function skipReason(): string {
  if (!count.value) return '没有选中任何连接'
  if (form.authType) return ''
  if (form.privateKeyPath.trim()) return ''
  if (form.agentSocket.trim()) return ''
  if (form.terminalType.trim()) return ''
  if (form.charset) return ''
  if (num(form.timeout) > 0) return ''
  if (form.environment) return ''
  if (form.applyColor) return ''
  if (form.secret) return ''
  return '请至少填写一项要修改的内容'
}

function buildPatch(): model.AssetInput {
  const timeout = num(form.timeout)
  if (timeout < 0 || timeout > 3600) throw new Error('连接超时必须在 1-3600 秒之间')
  return model.AssetInput.createFrom({
    asset: model.Asset.createFrom({
      id: '',
      authType: form.authType,
      privateKeyPath: form.privateKeyPath.trim(),
      agentSocket: form.agentSocket.trim(),
      terminalType: form.terminalType.trim(),
      charset: form.charset,
      timeout,
      environment: form.environment,
      color: form.applyColor ? form.color : '',
    }),
    secret: form.secret,
    proxySecret: '',
    jumpSecret: '',
    clearSecret: false,
  })
}

async function apply() {
  error.value = ''
  const timeout = num(form.timeout)
  if (timeout < 0 || timeout > 3600) {
    error.value = '连接超时必须在 1-3600 秒之间（留空表示不修改）'
    return
  }
  const reason = skipReason()
  if (reason) {
    error.value = reason
    return
  }
  running.value = true
  try {
    const patch = buildPatch()
    const changed = await BatchUpdateAssets([...props.ids], patch)
    emit('done', changed)
  } catch (e) {
    error.value = errorText(e)
  } finally {
    running.value = false
  }
}

function close() {
  if (!running.value) emit('close')
}
</script>

<template>
  <div class="modal-backdrop">
    <div class="modal" role="dialog" aria-modal="true" aria-label="批量修改连接">
      <header class="modal-head">
        <WorkbenchHeading
          title="批量修改连接"
          :subtitle="`已选中 ${count} 个连接，留空项将保持各自原值。`"
          eyebrow="BATCH UPDATE"
          :icon="SlidersHorizontal"
        />
        <button class="icon-btn" title="关闭" aria-label="关闭" @click="close">
          <X :size="16" />
        </button>
      </header>

      <div class="modal-body">
        <p class="note">
          已选中 <strong>{{ count }}</strong> 个连接。只有填写或勾选的项目会被写入，
          <strong>留空表示不修改</strong>；未涉及的字段保持原值。
        </p>

        <div class="grid2">
          <label class="field">
            <span class="lbl">认证方式</span>
            <select v-model="form.authType">
              <option v-for="item in AUTH_TYPES" :key="item.value" :value="item.value">
                {{ item.label }}
              </option>
            </select>
          </label>
          <label class="field">
            <span class="lbl">环境</span>
            <select v-model="form.environment">
              <option v-for="item in ENVIRONMENTS" :key="item.value" :value="item.value">
                {{ item.label }}
              </option>
            </select>
          </label>
        </div>

        <label class="field">
          <span class="lbl">私钥路径</span>
          <input v-model="form.privateKeyPath" placeholder="留空不修改，例如 ~/.ssh/id_ed25519" />
        </label>

        <label class="field">
          <span class="lbl">ssh-agent 路径</span>
          <input v-model="form.agentSocket" placeholder="留空不修改（连接时默认使用 SSH_AUTH_SOCK）" />
        </label>

        <div class="grid2">
          <label class="field">
            <span class="lbl">终端类型</span>
            <input v-model="form.terminalType" list="batch-terminal-types" placeholder="留空不修改" />
            <datalist id="batch-terminal-types">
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
          <label class="field port">
            <span class="lbl">连接超时(秒)</span>
            <input v-model="form.timeout" type="number" min="1" max="3600" placeholder="留空不修改" />
            <small class="hint">留空或 0 表示不修改</small>
          </label>
          <label class="field color">
            <span class="lbl">标签颜色</span>
            <input v-model="form.color" type="color" :disabled="!form.applyColor" />
          </label>
          <label class="check color-check">
            <input v-model="form.applyColor" type="checkbox" />
            <span>
              覆盖标签颜色
              <small class="hint">勾选后才写入上面的颜色</small>
            </span>
          </label>
        </div>

        <label class="field">
          <span class="lbl">统一密码</span>
          <input
            v-model="form.secret"
            type="password"
            autocomplete="new-password"
            placeholder="留空不修改；填写后写入所有选中连接的钥匙串"
          />
          <small class="hint">会覆盖这些连接在 macOS 钥匙串中已保存的口令</small>
        </label>

        <p v-if="error" class="banner error">{{ error }}</p>
      </div>

      <footer class="modal-foot">
        <button class="btn ghost" :disabled="running" @click="close">取消</button>
        <button class="btn primary" :disabled="running" @click="apply">
          {{ running ? '保存中…' : '保存修改' }}
        </button>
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
  width: 640px;
  max-width: calc(100vw - 48px);
  height: min(660px, calc(100vh - 48px));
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

.modal-body {
  flex: 1;
  min-height: 0;
  overflow-x: hidden;
  overflow-y: auto;
  scrollbar-gutter: stable;
  padding: 18px 20px;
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
  padding: 12px 20px;
  border-top: 1px solid var(--border);
  background: var(--surface-subtle);
}

.grid2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
  align-items: start;
}

.row {
  display: flex;
  gap: 12px;
  align-items: flex-end;
  flex-wrap: wrap;
}

.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.field.port {
  max-width: 160px;
}

.field.color {
  max-width: 90px;
}

.lbl {
  font-size: 12px;
  color: var(--muted);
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
  box-shadow: 0 0 0 3px var(--accent-soft);
}

input:disabled {
  opacity: 0.5;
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

.check {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  font-size: 12.5px;
  cursor: pointer;
}

.check > span {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.color-check {
  flex: 1;
  min-width: 180px;
  padding-bottom: 6px;
}

.hint {
  font-size: 11px;
  color: var(--muted);
  line-height: 1.5;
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

.note strong {
  color: var(--text);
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

.banner.ok {
  border: 1px solid var(--success-border);
  background: var(--success-bg);
  color: var(--success-text);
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
</style>
