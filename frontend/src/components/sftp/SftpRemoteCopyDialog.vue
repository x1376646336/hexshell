<script lang="ts" setup>
import { onMounted, ref } from 'vue'
import { ArrowRight, LoaderCircle, X } from 'lucide-vue-next'
import type { model } from '../../../wailsjs/go/models'
import { Sessions, SftpCopyRemote, SftpHome } from '../../../wailsjs/go/main/App'
import { errorText } from '../../lib/api'
import './sftpDialogs.css'

const props = defineProps<{
  sessionId: string
  sourcePath: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'copied'): void
  (e: 'error', message: string): void
}>()

const busy = ref(false)
const sessions = ref<model.SessionInfo[]>([])
const destinationSession = ref('')
const destinationDir = ref('')
const overwrite = ref(false)
const error = ref('')

async function loadSessions() {
  error.value = ''
  try {
    const list = await Sessions()
    sessions.value = (list ?? []).filter((item) => item.id !== props.sessionId)
    destinationSession.value = sessions.value[0]?.id ?? ''
    if (destinationSession.value) {
      try {
        destinationDir.value = await SftpHome(destinationSession.value)
      } catch {
        destinationDir.value = '.'
      }
    }
  } catch (e) {
    const msg = errorText(e)
    error.value = msg
    emit('error', `读取目标服务器：${msg}`)
  }
}

async function changeDestination(id: string) {
  destinationSession.value = id
  if (!id) return
  try {
    destinationDir.value = await SftpHome(id)
  } catch {
    destinationDir.value = '.'
  }
}

function close() {
  if (!busy.value) emit('close')
}

async function submit() {
  if (!props.sourcePath || !destinationSession.value || busy.value) return
  const targetDir = destinationDir.value.trim() || '.'
  busy.value = true
  error.value = ''
  try {
    await SftpCopyRemote(props.sessionId, destinationSession.value, props.sourcePath, targetDir, overwrite.value)
    emit('copied')
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}

onMounted(() => void loadSessions())
</script>

<template>
  <div class="sftp-dialog-overlay" @click.self="close">
    <form class="card remote-copy-dialog" role="dialog" aria-modal="true" aria-labelledby="remote-copy-title" @submit.prevent="submit">
      <header class="remote-copy-head">
        <span class="remote-copy-icon"><ArrowRight :size="17" /></span>
        <span>
          <strong id="remote-copy-title">复制到服务器</strong>
          <small>通过本地安全中转，不在源服务器执行 scp</small>
        </span>
        <button class="mini icon-only" type="button" title="关闭" aria-label="关闭" :disabled="busy" @click="close">
          <X :size="14" />
        </button>
      </header>
      <div class="remote-copy-body">
        <label class="field-label">源文件</label>
        <div class="remote-copy-source" :title="sourcePath">{{ sourcePath }}</div>
        <label class="field-label" for="remote-copy-session">目标服务器</label>
        <select
          id="remote-copy-session"
          class="text-input"
          :value="destinationSession"
          :disabled="busy || sessions.length === 0"
          @change="changeDestination(($event.target as HTMLSelectElement).value)"
        >
          <option value="" disabled>{{ sessions.length ? '选择已打开的服务器' : '没有其他已打开的服务器' }}</option>
          <option v-for="item in sessions" :key="item.id" :value="item.id">{{ item.title || item.host }} · {{ item.host }}</option>
        </select>
        <label class="field-label" for="remote-copy-dir">目标目录</label>
        <input id="remote-copy-dir" v-model="destinationDir" class="text-input" placeholder="/var/backup" :disabled="busy || !destinationSession" />
        <label class="check-row">
          <input v-model="overwrite" type="checkbox" :disabled="busy || !destinationSession" />
          <span>覆盖同名文件</span>
        </label>
        <p v-if="sessions.length === 0" class="dialog-error">请先打开另一个 SSH 服务器会话。</p>
        <p v-if="error" class="dialog-error" role="alert">{{ error }}</p>
      </div>
      <footer class="card-actions">
        <button class="btn ghost" type="button" :disabled="busy" @click="close">取消</button>
        <button class="btn primary" type="submit" :disabled="busy || !destinationSession || !sourcePath">
          <LoaderCircle v-if="busy" class="sftp-spin" :size="13" />
          <ArrowRight v-else :size="13" />
          <span>{{ busy ? '正在复制…' : '开始复制' }}</span>
        </button>
      </footer>
    </form>
  </div>
</template>

<style scoped>
.remote-copy-dialog {
  width: min(500px, 92vw);
  padding: 0;
  overflow: hidden;
  border-radius: 16px;
  background: var(--glass-fill-strong);
  backdrop-filter: blur(26px) saturate(185%);
  -webkit-backdrop-filter: blur(26px) saturate(185%);
  border: 1px solid var(--glass-stroke);
  box-shadow: var(--shadow-popover);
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
  border-radius: 8px;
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
.dialog-error {
  min-height: 18px;
  margin: 0;
  color: var(--danger-text);
  font-size: 11px;
}
.card-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  padding: 12px 18px 16px;
}
</style>
