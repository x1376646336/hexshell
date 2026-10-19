<script lang="ts" setup>
import { computed, nextTick, ref, watch } from 'vue'
import { Eye, EyeOff, ShieldCheck } from 'lucide-vue-next'
import type { AuthPromptEvent } from '../lib/api'

const props = defineProps<{
  prompt: AuthPromptEvent
  busy?: boolean
  error?: string
}>()

const emit = defineEmits<{
  (e: 'submit', answers: string[]): void
  (e: 'cancel'): void
}>()

const answers = ref<string[]>([])
const showSensitive = ref(false)
const form = ref<HTMLFormElement | null>(null)
const hasSensitive = computed(() => props.prompt.questions.some((question) => !question.echo))

watch(
  () => props.prompt.id,
  async () => {
    answers.value = props.prompt.questions.map(() => '')
    showSensitive.value = false
    await nextTick()
    form.value?.querySelector<HTMLInputElement>('input')?.focus()
  },
  { immediate: true },
)

function inputType(echo: boolean): 'text' | 'password' {
  return echo || showSensitive.value ? 'text' : 'password'
}

function submit() {
  if (!props.busy) emit('submit', [...answers.value])
}
</script>

<template>
  <div class="auth-backdrop">
    <form ref="form" class="auth-dialog" role="dialog" aria-modal="true" aria-labelledby="auth-title" @submit.prevent="submit">
      <header class="auth-head">
        <span class="auth-icon" aria-hidden="true"><ShieldCheck :size="19" /></span>
        <div>
          <h2 id="auth-title">需要额外认证</h2>
          <p>SSH 服务器正在等待一次性验证码或其他认证信息</p>
        </div>
      </header>

      <div class="auth-body">
        <div v-if="prompt.name || prompt.instruction" class="auth-message">
          <strong v-if="prompt.name">{{ prompt.name }}</strong>
          <p v-if="prompt.instruction">{{ prompt.instruction }}</p>
        </div>

        <label v-for="(question, index) in prompt.questions" :key="`${prompt.id}-${index}`" class="auth-field">
          <span>{{ question.prompt || `认证信息 ${index + 1}` }}</span>
          <input
            v-model="answers[index]"
            :type="inputType(question.echo)"
            :autocomplete="question.echo ? 'off' : 'one-time-code'"
            autocapitalize="none"
            autocorrect="off"
            spellcheck="false"
          />
        </label>

        <p v-if="error" class="auth-error" role="alert">{{ error }}</p>
        <p class="auth-timeout">请在 {{ prompt.timeoutSeconds || 60 }} 秒内完成，答案仅用于本次连接。</p>
      </div>

      <footer class="auth-foot">
        <button
          v-if="hasSensitive"
          type="button"
          class="reveal-button"
          :aria-pressed="showSensitive"
          @click="showSensitive = !showSensitive"
        >
          <EyeOff v-if="showSensitive" :size="14" />
          <Eye v-else :size="14" />
          {{ showSensitive ? '隐藏输入' : '显示输入' }}
        </button>
        <span class="auth-spacer"></span>
        <button type="button" class="btn ghost" :disabled="busy" @click="emit('cancel')">取消连接</button>
        <button type="submit" class="btn primary" :disabled="busy">
          {{ busy ? '正在验证…' : '继续连接' }}
        </button>
      </footer>
    </form>
  </div>
</template>

<style scoped>
.auth-backdrop {
  position: fixed;
  inset: 0;
  z-index: 120;
  display: grid;
  place-items: center;
  padding: 24px;
  background: var(--modal-overlay);
}

.auth-dialog {
  width: min(520px, calc(100vw - 48px));
  max-height: calc(100vh - 48px);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  color: var(--text);
  background: var(--panel);
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-popover);
}

.auth-head {
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 15px 17px;
  border-bottom: 1px solid var(--border);
}

.auth-icon {
  width: 34px;
  height: 34px;
  flex: 0 0 34px;
  display: grid;
  place-items: center;
  color: var(--accent);
  background: var(--accent-soft);
  border-radius: var(--radius-md);
}

.auth-head h2 {
  margin: 0;
  font-size: 14px;
  font-weight: 650;
}

.auth-head p,
.auth-message p,
.auth-timeout {
  margin: 3px 0 0;
  color: var(--muted);
  font-size: 11.5px;
  line-height: 1.5;
}

.auth-body {
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px 17px;
  overflow-y: auto;
}

.auth-message {
  padding: 10px 11px;
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
}

.auth-message strong {
  display: block;
  font-size: 12px;
}

.auth-message p {
  white-space: pre-wrap;
}

.auth-field {
  display: grid;
  gap: 6px;
  color: var(--muted-strong);
  font-size: 11.5px;
}

.auth-field input {
  width: 100%;
  height: 36px;
  box-sizing: border-box;
  padding: 0 10px;
  color: var(--text);
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  outline: none;
  font: 12.5px var(--ui-font);
}

.auth-field input:focus {
  border-color: var(--accent);
  box-shadow: 0 0 0 3px var(--accent-soft);
}

.auth-error {
  margin: 0;
  color: var(--danger);
  font-size: 11.5px;
}

.auth-foot {
  min-height: 58px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 17px;
  background: var(--panel-2);
  border-top: 1px solid var(--border);
}

.auth-spacer {
  flex: 1;
}

.reveal-button {
  height: 32px;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 0 8px;
  color: var(--muted-strong);
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  cursor: pointer;
}

.reveal-button:hover,
.reveal-button:focus-visible {
  color: var(--text);
  background: var(--surface-hover);
  border-color: var(--border);
  outline: none;
}

@media (max-width: 520px) {
  .auth-backdrop {
    padding: 14px;
  }

  .auth-dialog {
    width: calc(100vw - 28px);
  }

  .auth-foot {
    flex-wrap: wrap;
  }
}
</style>
