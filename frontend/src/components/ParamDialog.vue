<script lang="ts" setup>
import { computed, nextTick, onMounted, ref } from 'vue'
import { model } from '../../wailsjs/go/models'

const props = defineProps<{ cmd: model.QuickCmd }>()
const emit = defineEmits<{ (e: 'submit', values: Record<string, string>): void; (e: 'cancel'): void }>()

const values = ref<Record<string, string>>({})
const touched = ref(false)
const firstInput = ref<HTMLInputElement | null>(null)
/** Unique datalist id prefix so several dialogs never share an option list. */
const historyPrefix = `param-history-${Math.random().toString(36).slice(2, 9)}`

const params = computed<string[]>(() => (Array.isArray(props.cmd.params) ? props.cmd.params : []))

const historyFor = computed<Record<string, string[]>>(() => {
  const src = props.cmd.paramHistory ?? {}
  const out: Record<string, string[]> = {}
  for (const name of params.value) {
    const list = src[name]
    out[name] = Array.isArray(list) ? list : []
  }
  return out
})

const emptyParams = computed<string[]>(() =>
  params.value.filter((name) => (values.value[name] ?? '').trim() === ''),
)

/** Live preview with the currently typed values substituted. */
const preview = computed(() => {
  let out = props.cmd.content ?? ''
  for (const name of params.value) {
    const value = values.value[name] ?? ''
    out = out.split(`{{${name}}}`).join(value === '' ? `{{${name}}}` : value)
  }
  return out
})

onMounted(() => {
  const initial: Record<string, string> = {}
  for (const name of params.value) initial[name] = ''
  values.value = initial
  void nextTick(() => firstInput.value?.focus())
})

function submit() {
  touched.value = true
  if (emptyParams.value.length > 0) return
  const payload: Record<string, string> = {}
  for (const name of params.value) payload[name] = (values.value[name] ?? '').trim()
  emit('submit', payload)
}
</script>

<template>
  <div class="modal-backdrop">
    <div class="modal" @keydown.enter.prevent="submit" @keydown.esc.prevent="emit('cancel')">
      <header class="modal-head">
        <h2>{{ cmd.name || '填充参数' }}</h2>
        <button class="mini" title="关闭" @click="emit('cancel')">✕</button>
      </header>

      <div class="modal-body">
        <p v-if="cmd.note" class="note">{{ cmd.note }}</p>

        <p v-if="params.length === 0" class="empty">这条命令没有参数，直接确认即可执行。</p>

        <label v-for="(name, i) in params" :key="name" class="field">
          <span>{{ name }}</span>
          <input
            :ref="i === 0 ? 'firstInput' : undefined"
            v-model="values[name]"
            :list="`${historyPrefix}-${i}`"
            :placeholder="`输入 ${name}`"
            autocomplete="off"
            spellcheck="false"
          />
          <datalist :id="`${historyPrefix}-${i}`">
            <option v-for="h in historyFor[name]" :key="h" :value="h"></option>
          </datalist>
          <small class="hint">历史参数：{{ historyFor[name].length }} 条（下拉或直接输入新值）</small>
        </label>

        <div class="field">
          <span>最终命令预览</span>
          <pre class="preview">{{ preview }}</pre>
        </div>

        <p v-if="touched && emptyParams.length > 0" class="error">
          以下参数不能为空：{{ emptyParams.join('、') }}
        </p>
      </div>

      <footer class="modal-foot">
        <span class="foot-hint">Enter 确认 · Esc 取消</span>
        <button class="btn ghost" @click="emit('cancel')">取消</button>
        <button class="btn primary" @click="submit">执行</button>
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
  z-index: 45;
}
.modal {
  width: 520px;
  max-width: calc(100vw - 40px);
  height: min(520px, calc(100vh - 40px));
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
  gap: 8px;
  padding: 12px 16px;
  border-top: 1px solid var(--border);
}
.foot-hint {
  flex: 1;
  font-size: 11px;
  color: var(--muted);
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
input {
  width: 100%;
  height: 34px;
  box-sizing: border-box;
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 7px;
  color: var(--text);
  padding: 8px 10px;
  font-size: 13px;
  outline: none;
}
input:focus {
  border-color: var(--accent);
}
.preview {
  margin: 0;
  background: var(--code-bg);
  border: 1px solid var(--border);
  border-radius: 7px;
  padding: 10px 12px;
  font-family: Menlo, Monaco, monospace;
  font-size: 12px;
  line-height: 1.6;
  color: var(--text);
  white-space: pre-wrap;
  word-break: break-all;
  max-height: 160px;
  overflow: auto;
}
.note {
  margin: 0;
  font-size: 12px;
  color: var(--muted);
  line-height: 1.6;
}
.hint {
  font-size: 11px;
  color: var(--muted);
}
.error {
  margin: 0;
  color: var(--danger);
  font-size: 12px;
}
.empty {
  margin: 0;
}
</style>
