<script lang="ts" setup>
import { computed, onMounted, ref } from 'vue'
import { Plus, X, Zap } from 'lucide-vue-next'
import { model } from '../../wailsjs/go/models'
import { DeleteQuickCmd, QuickCmds, SaveQuickCmd } from '../../wailsjs/go/main/App'
import { errorText } from '../lib/api'
import WorkbenchHeading from './WorkbenchHeading.vue'

const props = withDefaults(defineProps<{ startNew?: boolean }>(), { startNew: false })
const emit = defineEmits<{ (e: 'close'): void; (e: 'saved'): void }>()

/** The editor state is a fresh instance, never aliased into the list. */
const editor = ref<model.QuickCmd | null>(null)
const items = ref<model.QuickCmd[]>([])
const loading = ref(true)
const saving = ref(false)
const deleting = ref(false)
const error = ref('')
const notice = ref('')
/** Two-step delete confirmation: the id awaiting the second click. */
const confirmDeleteId = ref('')

/** Rendered literally so the Vue template compiler never sees a real mustache. */
const paramSyntax = '{{参数名}}'
const params = computed<string[]>(() => {
  const editorParams = editor.value && editor.value.id !== '' ? editor.value.params : null
  return Array.isArray(editorParams) ? editorParams : []
})

function clone(cmd: model.QuickCmd): model.QuickCmd {
  return new model.QuickCmd({
    id: cmd.id,
    name: cmd.name,
    content: cmd.content,
    note: cmd.note,
    params: Array.isArray(cmd.params) ? [...cmd.params] : [],
    paramHistory: { ...(cmd.paramHistory ?? {}) },
    updatedAt: cmd.updatedAt,
  })
}

function emptyCmd(): model.QuickCmd {
  return new model.QuickCmd({ id: '', name: '', content: '', note: '', params: [], paramHistory: {} })
}

async function load(keepSelection = false) {
  loading.value = true
  error.value = ''
  try {
    const list = await QuickCmds()
    items.value = Array.isArray(list) ? list : []
    if (!keepSelection) {
      editor.value = props.startNew || items.value.length === 0 ? emptyCmd() : clone(items.value[0])
    } else if (editor.value) {
      const current = editor.value
      if (current.id === '') {
        // keep the unsaved draft as-is
      } else {
        const found = items.value.find((c) => c.id === current.id)
        editor.value = found ? clone(found) : emptyCmd()
      }
    }
  } catch (e) {
    error.value = `读取快捷命令失败：${errorText(e)}`
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void load()
})

function select(cmd: model.QuickCmd) {
  confirmDeleteId.value = ''
  notice.value = ''
  error.value = ''
  editor.value = clone(cmd)
}

function startNew() {
  confirmDeleteId.value = ''
  notice.value = ''
  error.value = ''
  editor.value = emptyCmd()
}

async function submit() {
  const cmd = editor.value
  if (!cmd) return
  error.value = ''
  notice.value = ''
  if (cmd.content.trim() === '') {
    error.value = '命令内容不能为空。'
    return
  }

  saving.value = true
  try {
    const saved = await SaveQuickCmd(
      new model.QuickCmd({
        id: cmd.id,
        name: cmd.name,
        content: cmd.content,
        note: cmd.note,
        params: [],
        paramHistory: { ...(cmd.paramHistory ?? {}) },
        updatedAt: cmd.updatedAt,
      }),
    )
    await load()
    const found = items.value.find((c) => c.id === saved.id)
    editor.value = clone(found ?? saved)
    notice.value =
      saved.params && saved.params.length > 0
        ? `已保存，检测到 ${saved.params.length} 个参数。`
        : '已保存，未检测到参数。'
    emit('saved')
  } catch (e) {
    error.value = `保存失败：${errorText(e)}`
  } finally {
    saving.value = false
  }
}

function askDelete(id: string) {
  if (id === '') {
    // Unsaved draft: nothing to delete on the backend.
    editor.value = emptyCmd()
    return
  }
  error.value = ''
  notice.value = ''
  confirmDeleteId.value = id
}

function cancelDelete() {
  confirmDeleteId.value = ''
}

async function doDelete(id: string) {
  error.value = ''
  deleting.value = true
  try {
    await DeleteQuickCmd(id)
    confirmDeleteId.value = ''
    if (editor.value && editor.value.id === id) editor.value = emptyCmd()
    await load()
    notice.value = '已删除。'
    emit('saved')
  } catch (e) {
    error.value = `删除失败：${errorText(e)}`
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <div class="modal-backdrop">
    <div class="modal" role="dialog" aria-modal="true" aria-label="快捷命令">
      <header class="modal-head">
        <WorkbenchHeading
          title="快捷命令"
          subtitle="沉淀高频运维脚本与参数模板，在会话中一键触发。"
          eyebrow="COMMAND TEMPLATES"
          :icon="Zap"
        />
        <button class="icon-btn" title="关闭" aria-label="关闭" @click="emit('close')">
          <X :size="16" />
        </button>
      </header>

      <div class="modal-body split">
        <aside class="side">
          <button class="btn primary block" @click="startNew"><Plus :size="14" />新建命令</button>
          <div class="side-list">
            <p v-if="loading" class="empty">读取中…</p>
            <template v-else>
              <p v-if="items.length === 0" class="empty">还没有快捷命令。</p>
              <button
                v-for="cmd in items"
                :key="cmd.id"
                class="side-item"
                :class="{ active: editor && editor.id === cmd.id }"
                @click="select(cmd)"
              >
                <span class="side-name">{{ cmd.name || '(未命名)' }}</span>
                <span class="side-note">{{ cmd.note || cmd.content.split('\n')[0] }}</span>
                <span v-if="cmd.params.length > 0" class="badge">{{ cmd.params.length }} 参数</span>
              </button>
            </template>
          </div>
        </aside>

        <section class="editor">
          <p v-if="!editor" class="empty">选择左侧命令，或新建一条。</p>

          <template v-else>
            <label class="field">
              <span>名称</span>
              <input v-model="editor.name" placeholder="例如：查看磁盘占用" />
            </label>

            <label class="field">
              <span>备注</span>
              <input v-model="editor.note" placeholder="可选，说明这条命令的用途" />
            </label>

            <label class="field">
              <span>命令内容</span>
              <textarea
                v-model="editor.content"
                rows="7"
                spellcheck="false"
                placeholder="df -h {{路径}}"
              ></textarea>
              <small class="hint">
                点击快捷命令后会直接执行；使用 <code>{{ paramSyntax }}</code> 声明参数，执行前会先填写参数。
              </small>
            </label>

            <label class="field">
              <span>后端检测到的参数</span>
              <input class="readonly" readonly :value="params.length > 0 ? params.join('  ') : '（尚未检测到参数）'" />
              <small class="hint">保存后由后端从命令内容中解析，只读展示。</small>
            </label>

            <div v-if="confirmDeleteId === editor.id && editor.id !== ''" class="confirm">
              <span>确定删除「{{ editor.name || '(未命名)' }}」？此操作不可撤销。</span>
              <div class="confirm-actions">
                <button class="btn ghost" @click="cancelDelete">取消</button>
                <button class="btn danger" :disabled="deleting" @click="doDelete(editor.id)">
                  {{ deleting ? '删除中…' : '确认删除' }}
                </button>
              </div>
            </div>

            <p v-if="notice" class="notice">{{ notice }}</p>
            <p v-if="error" class="error">{{ error }}</p>

            <div class="editor-actions">
              <button class="btn danger ghost" @click="askDelete(editor.id)">
                {{ editor.id === '' ? '放弃草稿' : '删除' }}
              </button>
              <span class="spacer"></span>
              <button class="btn primary" :disabled="saving" @click="submit">
                {{ saving ? '保存中…' : '保存' }}
              </button>
            </div>
          </template>
        </section>
      </div>

      <footer class="modal-foot">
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
  z-index: 40;
}
.modal {
  width: 840px;
  max-width: calc(100vw - 40px);
  height: min(650px, calc(100vh - 40px));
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
.modal-body.split {
  flex: 1;
  min-height: 0;
  display: flex;
}
.modal-foot {
  flex: 0 0 auto;
  display: flex;
  justify-content: flex-end;
  padding: 12px 20px;
  background: var(--surface-subtle);
  border-top: 1px solid var(--border);
}
.side {
  width: 248px;
  flex: 0 0 248px;
  border-right: 1px solid var(--border);
  background: var(--surface-subtle);
  padding: 14px 12px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 0;
}
.side-list {
  flex: 1;
  min-height: 0;
  overflow: auto;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.side-item {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 3px;
  text-align: left;
  background: transparent;
  border: 1px solid transparent;
  border-radius: 10px;
  padding: 9px 10px;
  color: var(--text);
  cursor: pointer;
  transition: background 140ms ease, border-color 140ms ease;
}
.side-item:hover {
  background: var(--surface-hover);
}
.side-item.active {
  background: var(--accent-soft);
  border-color: color-mix(in srgb, var(--accent) 36%, transparent);
}
.side-name {
  font-size: 12.5px;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.side-note {
  font-size: 11px;
  color: var(--muted);
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.editor {
  flex: 1;
  min-width: 0;
  min-height: 0;
  overflow: auto;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.field > span {
  font-size: 12px;
  color: var(--muted);
}
input,
textarea {
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 7px;
  color: var(--text);
  padding: 8px 10px;
  font-size: 13px;
  outline: none;
}
input {
  height: 34px;
  box-sizing: border-box;
}
textarea {
  font-family: Menlo, Monaco, monospace;
  font-size: 12px;
  line-height: 1.6;
  resize: vertical;
}
input:focus,
textarea:focus {
  border-color: var(--accent);
  box-shadow: 0 0 0 3px var(--accent-soft);
}
.readonly {
  background: var(--code-bg);
  color: var(--muted);
  font-family: Menlo, Monaco, monospace;
  font-size: 12px;
  cursor: default;
}
.hint {
  font-size: 11px;
  color: var(--muted);
  line-height: 1.6;
}
.hint code {
  font-size: 11px;
}
.confirm {
  display: flex;
  flex-direction: column;
  gap: 8px;
  border: 1px solid var(--danger-border);
  background: var(--danger-bg);
  border-radius: 8px;
  padding: 10px 12px;
  font-size: 12px;
  color: var(--danger-text);
}
.confirm-actions {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
}
.editor-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: auto;
  padding-top: 4px;
}
.spacer {
  flex: 1;
}
.btn.danger {
  background: var(--danger);
  border-color: var(--danger);
  color: #fff;
}
.btn.danger.ghost {
  background: transparent;
  color: var(--danger);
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
