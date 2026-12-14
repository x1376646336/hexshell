<script lang="ts" setup>
import { computed, ref, watch } from 'vue'
import { Shield } from 'lucide-vue-next'
import { SftpChmod } from '../../../wailsjs/go/main/App'
import { errorText } from '../../lib/api'
import { octalFromMode } from '../../lib/sftpFiles'
import './sftpDialogs.css'

type PermissionBit = 4 | 2 | 1

const props = defineProps<{
  sessionId: string
  path: string
  name: string
  mode: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'applied', value: string): void
  (e: 'error', message: string): void
}>()

const PERMISSION_OPTIONS: Array<{ label: string; bit: PermissionBit }> = [
  { label: '读取', bit: 4 },
  { label: '写入', bit: 2 },
  { label: '执行', bit: 1 },
]
const PERMISSION_SCOPES = [0, 1, 2]

const value = ref(octalFromMode(props.mode) || '644')
const busy = ref(false)
const error = ref('')

watch(
  () => [props.path, props.mode],
  () => {
    value.value = octalFromMode(props.mode) || '644'
    error.value = ''
  },
)

const valid = computed(() => /^[0-7]{3,4}$/.test(value.value.trim()))
const preview = computed(() => {
  if (!valid.value) return '请输入 3~4 位八进制权限'
  return value.value
    .trim()
    .slice(-3)
    .split('')
    .map((digit) => {
      const n = Number(digit)
      return `${n & 4 ? 'r' : '-'}${n & 2 ? 'w' : '-'}${n & 1 ? 'x' : '-'}`
    })
    .join('')
})

function checked(scope: number, bit: PermissionBit): boolean {
  if (!valid.value) return false
  const digit = Number(value.value.trim().slice(-3)[scope] ?? 0)
  return (digit & bit) !== 0
}

function setBit(scope: number, bit: PermissionBit, event: Event) {
  const isChecked = (event.target as HTMLInputElement).checked
  const current = valid.value ? value.value.trim() : '000'
  const prefix = current.length === 4 ? current[0] : ''
  const digits = current.slice(-3).split('').map(Number)
  const v = digits[scope] ?? 0
  digits[scope] = isChecked ? v | bit : v & ~bit
  value.value = `${prefix}${digits.join('')}`
  error.value = ''
}

function usePreset(preset: string) {
  value.value = preset
  error.value = ''
}

function close() {
  if (!busy.value) emit('close')
}

async function submit() {
  const next = value.value.trim()
  if (!valid.value) {
    error.value = '请输入 3~4 位八进制权限，例如 644 或 0755。'
    return
  }
  if (!props.sessionId || busy.value) return
  busy.value = true
  error.value = ''
  try {
    await SftpChmod(props.sessionId, props.path, next)
    emit('applied', next)
  } catch (e) {
    const msg = errorText(e)
    error.value = msg
    emit('error', `修改权限：${msg}`)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="sftp-dialog-overlay" @click.self="close">
    <form class="card permission-card" @submit.prevent="submit">
      <div class="permission-heading">
        <span class="permission-icon"><Shield :size="16" /></span>
        <span>
          <strong>修改权限</strong>
          <small :title="path">{{ name }}</small>
        </span>
      </div>

      <div class="permission-presets" aria-label="常用权限">
        <span>常用</span>
        <button v-for="preset in ['644', '755', '600', '700']" :key="preset" type="button" @click="usePreset(preset)">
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
              :checked="checked(scope, permission.bit)"
              :disabled="busy"
              @change="setBit(scope, permission.bit, $event)"
            />
          </label>
        </template>
      </div>

      <div class="permission-value-row">
        <label>
          <span>八进制权限</span>
          <input
            v-model="value"
            class="permission-input"
            inputmode="numeric"
            maxlength="4"
            spellcheck="false"
            :disabled="busy"
            @input="error = ''"
          />
        </label>
        <code :class="{ invalid: !valid }">{{ preview }}</code>
      </div>

      <p v-if="error" class="dialog-error" role="alert">{{ error }}</p>
      <div class="card-actions">
        <button class="btn primary" type="submit" :disabled="busy || !valid">
          {{ busy ? '应用中…' : '应用权限' }}
        </button>
        <button class="btn ghost" type="button" :disabled="busy" @click="close">取消</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.permission-card {
  width: min(480px, 92vw);
  min-height: 350px;
  box-sizing: border-box;
  padding: 18px 20px;
  border-radius: 16px;
  background: var(--glass-fill-strong);
  backdrop-filter: blur(26px) saturate(185%);
  -webkit-backdrop-filter: blur(26px) saturate(185%);
  border: 1px solid var(--glass-stroke);
  box-shadow: var(--shadow-popover);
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
  border-radius: 8px;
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
  border-radius: 6px;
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
  border-radius: 8px;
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
  border-radius: 6px;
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
  border-radius: 6px;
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
.card-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}
</style>
