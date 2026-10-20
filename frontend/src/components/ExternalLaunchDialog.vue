<script lang="ts" setup>
import { AlertTriangle, ArrowRight, ExternalLink, KeyRound, Server, ShieldCheck, UserRound } from 'lucide-vue-next'
import { computed } from 'vue'
import type { model } from '../../wailsjs/go/models'

const props = defineProps<{
  request: model.ExternalLaunchRequest
  busy?: boolean
  error?: string
}>()

const emit = defineEmits<{
  connect: []
  cancel: []
  diagnostic: []
}>()

const ready = computed(() => props.request.status === 'ready')
const authLabel = computed(() => {
  if (props.request.authType === 'privateKey') return '私钥认证'
  if (props.request.hasCredential) return '已携带一次性凭据'
  return '连接时输入认证信息'
})
</script>

<template>
  <div class="external-backdrop" role="presentation">
    <section
      class="external-dialog"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="ready ? 'external-launch-title' : 'external-unsupported-title'"
      @pointerdown.stop
      @click.stop
    >
      <header class="external-head">
        <span class="external-icon" :class="{ warning: !ready }">
          <ShieldCheck v-if="ready" :size="20" />
          <AlertTriangle v-else :size="20" />
        </span>
        <div>
          <h2 :id="ready ? 'external-launch-title' : 'external-unsupported-title'">
            {{ ready ? '堡垒机连接请求' : '已收到堡垒机请求' }}
          </h2>
          <p>{{ request.source }}</p>
        </div>
      </header>

      <template v-if="ready">
        <p class="external-intro">请核对目标信息。确认后将创建临时会话，不会保存为连接，也不会把凭据写入钥匙串。</p>
        <dl class="external-details">
          <div>
            <dt><Server :size="15" />连接目标</dt>
            <dd>{{ request.host }}:{{ request.port }}</dd>
          </div>
          <div>
            <dt><UserRound :size="15" />登录账号</dt>
            <dd>{{ request.user }}</dd>
          </div>
          <div>
            <dt><KeyRound :size="15" />认证方式</dt>
            <dd>{{ authLabel }}</dd>
          </div>
        </dl>
      </template>

      <template v-else>
        <p class="external-intro">{{ request.message }}</p>
        <div class="diagnostic-note">
          <strong>需要一次真实调用样本</strong>
          <span>诊断文件只记录参数结构和字段名，不记录主机、账号或密码。</span>
          <button
            v-if="request.diagnosticPath"
            type="button"
            class="diagnostic-link"
            @click="emit('diagnostic')"
          ><ExternalLink :size="14" />打开诊断文件</button>
        </div>
      </template>

      <p v-if="error" class="external-error" role="alert">{{ error }}</p>

      <footer class="external-actions">
        <button type="button" class="btn ghost" :disabled="busy" @click="emit('cancel')">
          {{ ready ? '拒绝' : '关闭' }}
        </button>
        <button v-if="ready" type="button" class="btn primary" :disabled="busy" @click="emit('connect')">
          {{ busy ? '正在连接…' : '确认并连接' }}<ArrowRight v-if="!busy" :size="15" />
        </button>
      </footer>
    </section>
  </div>
</template>

<style scoped>
.external-backdrop {
  position: fixed;
  inset: 0;
  z-index: 1320;
  display: grid;
  place-items: center;
  padding: 28px;
  background: var(--modal-overlay);
}

.external-dialog {
  width: min(480px, calc(100vw - 40px));
  min-height: 360px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border: 1px solid var(--border-strong);
  border-radius: 8px;
  background: var(--panel);
  box-shadow: var(--shadow-popover);
}

.external-head {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 22px 24px 18px;
  border-bottom: 1px solid var(--border);
}

.external-head h2 {
  margin: 0;
  color: var(--text);
  font-size: 17px;
  font-weight: 650;
  letter-spacing: 0;
}

.external-head p {
  margin: 4px 0 0;
  color: var(--muted);
  font-size: 12px;
}

.external-icon {
  width: 38px;
  height: 38px;
  flex: 0 0 38px;
  display: grid;
  place-items: center;
  border-radius: 8px;
  color: #19714d;
  background: rgba(25, 113, 77, 0.12);
}

.external-icon.warning {
  color: #a15c00;
  background: rgba(213, 133, 18, 0.14);
}

.external-intro {
  margin: 0;
  padding: 18px 24px 14px;
  color: var(--muted-strong);
  font-size: 13px;
  line-height: 1.65;
}

.external-details {
  margin: 0 24px;
  border: 1px solid var(--border);
  border-radius: 6px;
  background: var(--surface-subtle);
}

.external-details > div {
  min-height: 54px;
  display: grid;
  grid-template-columns: 116px minmax(0, 1fr);
  align-items: center;
  padding: 0 14px;
}

.external-details > div + div {
  border-top: 1px solid var(--border);
}

.external-details dt {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  color: var(--muted);
  font-size: 12px;
}

.external-details dd {
  min-width: 0;
  margin: 0;
  overflow-wrap: anywhere;
  color: var(--text);
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 13px;
}

.diagnostic-note {
  margin: 0 24px;
  padding: 16px;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 7px;
  border: 1px solid var(--border);
  border-radius: 6px;
  background: var(--surface-subtle);
}

.diagnostic-note strong {
  color: var(--text);
  font-size: 13px;
}

.diagnostic-note span {
  color: var(--muted);
  font-size: 12px;
  line-height: 1.55;
}

.diagnostic-link {
  height: 30px;
  margin-top: 4px;
  padding: 0;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border: 0;
  color: var(--accent);
  background: transparent;
  cursor: pointer;
}

.external-error {
  margin: 14px 24px 0;
  padding: 9px 11px;
  border: 1px solid rgba(217, 45, 32, 0.28);
  border-radius: 6px;
  color: var(--danger);
  background: rgba(217, 45, 32, 0.08);
  font-size: 12px;
}

.external-actions {
  min-height: 66px;
  margin-top: auto;
  padding: 14px 24px;
  display: flex;
  justify-content: flex-end;
  align-items: center;
  gap: 10px;
  border-top: 1px solid var(--border);
}

.external-actions .btn {
  min-width: 92px;
}

@media (max-width: 560px) {
  .external-backdrop { padding: 16px; }
  .external-details > div { grid-template-columns: 104px minmax(0, 1fr); }
}
</style>
