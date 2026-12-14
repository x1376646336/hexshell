<script lang="ts" setup>
import { computed, ref } from 'vue'
import { Upload, X } from 'lucide-vue-next'
import { model } from '../../wailsjs/go/models'
import { ImportAssets, PickImportFile } from '../../wailsjs/go/main/App'
import { errorText } from '../lib/api'
import WorkbenchHeading from './WorkbenchHeading.vue'

const emit = defineEmits<{ (e: 'close'): void; (e: 'done'): void }>()

const FORMATS: { value: string; label: string }[] = [
  { value: 'auto', label: '自动识别' },
  { value: 'hexshell', label: 'HexShell JSON' },
  { value: 'csv', label: 'CSV' },
  { value: 'sshconfig', label: 'SSH config' },
]

const path = ref('')
const format = ref('auto')
const defaultUser = ref('')
const overwrite = ref(false)

const picking = ref(false)
const importing = ref(false)
const error = ref('')
const result = ref<model.ImportResult | null>(null)

const fileName = computed(() => {
  if (!path.value) return ''
  const parts = path.value.split(/[\\/]/)
  return parts[parts.length - 1] || path.value
})

const formatHint = computed(() => {
  switch (format.value) {
    case 'hexshell':
      return '本应用导出（ExportAssets）生成的 JSON，含 assets 数组。导出的文件不含密码。'
    case 'csv':
      return '每行一条连接，可识别的列名如 name/host/port/user/authType/privateKeyPath/note；未提供用户名时使用下面的默认用户名。'
    case 'sshconfig':
      return 'OpenSSH 客户端配置：解析 Host / HostName / Port / User / IdentityFile 等字段。'
    default:
      return '按文件内容自动判断：JSON 视为 HexShell 导出，出现 Host 段视为 SSH config，其余按 CSV 解析。'
  }
})

async function browse() {
  error.value = ''
  picking.value = true
  try {
    const picked = await PickImportFile()
    if (picked) {
      path.value = picked
      result.value = null
    }
  } catch (e) {
    error.value = errorText(e)
  } finally {
    picking.value = false
  }
}

async function run() {
  error.value = ''
  result.value = null
  if (!path.value.trim()) {
    error.value = '请先选择要导入的文件'
    return
  }
  importing.value = true
  try {
    result.value = await ImportAssets(
      model.ImportOptions.createFrom({
        path: path.value,
        format: format.value,
        overwrite: overwrite.value,
        defaultUser: defaultUser.value.trim(),
      }),
    )
  } catch (e) {
    error.value = errorText(e)
  } finally {
    importing.value = false
  }
}

function reset() {
  path.value = ''
  result.value = null
  error.value = ''
}

function close() {
  if (!importing.value) emit('close')
}
</script>

<template>
  <div class="modal-backdrop">
    <div class="modal" role="dialog" aria-modal="true" aria-label="导入连接">
      <header class="modal-head">
        <WorkbenchHeading
          title="导入连接"
          subtitle="支持 SSH config、HexShell JSON 与 CSV 批量导入。"
          eyebrow="IMPORT ASSETS"
          :icon="Upload"
        />
        <button class="icon-btn" title="关闭" aria-label="关闭" @click="close">
          <X :size="16" />
        </button>
      </header>

      <div class="modal-body">
        <div class="file-row">
          <div class="file-box" :title="path">
            <span v-if="fileName" class="file-name">{{ fileName }}</span>
            <span v-else class="file-empty">尚未选择文件</span>
            <span v-if="path" class="file-path">{{ path }}</span>
          </div>
          <button class="btn" :disabled="picking || importing" @click="browse">
            {{ picking ? '选择中…' : '选择文件…' }}
          </button>
        </div>

        <div class="grid2">
          <label class="field">
            <span class="lbl">格式</span>
            <select v-model="format">
              <option v-for="item in FORMATS" :key="item.value" :value="item.value">
                {{ item.label }}
              </option>
            </select>
          </label>
          <label class="field">
            <span class="lbl">默认用户名</span>
            <input v-model="defaultUser" placeholder="没有用户名的行使用，例如 root" />
          </label>
        </div>

        <p class="note">{{ formatHint }}</p>

        <label class="check">
          <input v-model="overwrite" type="checkbox" />
          <span>
            覆盖同名连接
            <small class="hint">勾选后按 主机+端口+用户名 匹配，已存在的连接会被文件中的内容覆盖；不勾选则跳过。</small>
          </span>
        </label>

        <p class="note warn">密码与私钥口令不会随文件导入，导入后需要为需要的连接重新填写。</p>

        <section v-if="result" class="result">
          <div class="result-head">导入完成</div>
          <div class="counts">
            <span class="count ok">成功 {{ result.imported }}</span>
            <span class="count">跳过 {{ result.skipped }}</span>
            <span class="count" :class="{ bad: result.errors && result.errors.length }">
              错误 {{ result.errors ? result.errors.length : 0 }}
            </span>
          </div>
          <div v-if="result.errors && result.errors.length" class="errors">
            <div v-for="(item, index) in result.errors" :key="index" class="error-line">{{ item }}</div>
          </div>
          <p v-else class="hint">没有错误。</p>
        </section>

        <p v-if="error" class="banner error">{{ error }}</p>
      </div>

      <footer class="modal-foot">
        <span class="foot-hint">导入只写入配置，不会连接服务器</span>
        <template v-if="result">
          <button class="btn ghost" @click="reset">继续导入</button>
          <button class="btn primary" @click="emit('done')">完成</button>
        </template>
        <template v-else>
          <button class="btn ghost" :disabled="importing" @click="close">取消</button>
          <button class="btn primary" :disabled="importing || !path" @click="run">
            {{ importing ? '导入中…' : '开始导入' }}
          </button>
        </template>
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
  width: 620px;
  max-width: calc(100vw - 48px);
  height: min(620px, calc(100vh - 48px));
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

.foot-hint {
  flex: 1;
  font-size: 11px;
  color: var(--muted);
}

.file-row {
  display: flex;
  gap: 10px;
  align-items: stretch;
}

.file-box {
  flex: 1;
  min-width: 0;
  background: var(--input);
  border: 1px dashed var(--border);
  border-radius: 8px;
  padding: 8px 10px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.file-name {
  font-size: 12.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.file-empty {
  font-size: 12.5px;
  color: var(--muted);
}

.file-path {
  font-size: 10.5px;
  color: var(--muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.grid2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}

.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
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

.hint {
  font-size: 11px;
  color: var(--muted);
  line-height: 1.6;
  margin: 0;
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

.note.warn {
  border-color: var(--warning-border);
  background: var(--warning-bg);
  color: var(--warning-text);
}

.result {
  border: 1px solid var(--success-border);
  background: var(--success-bg);
  border-radius: 10px;
  padding: 11px 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.result-head {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--success-text);
}

.counts {
  display: flex;
  gap: 14px;
  font-size: 12px;
}

.count {
  color: var(--muted);
}

.count.ok {
  color: var(--ok);
}

.count.bad {
  color: var(--danger);
}

.errors {
  max-height: 180px;
  overflow: auto;
  display: flex;
  flex-direction: column;
  gap: 4px;
  border-top: 1px solid var(--success-border);
  padding-top: 8px;
}

.error-line {
  font-size: 11.5px;
  line-height: 1.6;
  color: var(--danger-text);
  word-break: break-word;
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
