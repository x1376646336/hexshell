<script lang="ts" setup>
import { computed, ref, watch } from 'vue'
import { ShieldAlert } from 'lucide-vue-next'
import type { model } from '../../wailsjs/go/models'
import { detectDangerousCommand } from '../lib/commandGuard'

const props = defineProps<{
  categoryOpen: boolean
  categorySaving: boolean
  categoryError: string
  batchCmdOpen: boolean
  broadcastCount: number
  batchTargetsNeedGuard: boolean
  batchDeleteOpen: boolean
  batchDeleteAssets: model.Asset[]
  batchDeleting: boolean
  batchDeleteError: string
  closeConfirmTitle: string
}>()

const emit = defineEmits<{
  (e: 'close-category'): void
  (e: 'create-category', name: string): void
  (e: 'close-batch-cmd'): void
  (e: 'send-batch-cmd', command: string): void
  (e: 'close-batch-delete'): void
  (e: 'confirm-batch-delete'): void
  (e: 'cancel-close-tab'): void
  (e: 'confirm-close-tab'): void
}>()

const categoryName = ref('')
const batchCmd = ref('')
const batchDangerArmed = ref(false)
const batchCmdDangers = computed(() => detectDangerousCommand(batchCmd.value))

watch(
  () => props.categoryOpen,
  (open) => {
    if (open) categoryName.value = ''
  },
)

watch([batchCmd, () => props.batchCmdOpen], () => {
  batchDangerArmed.value = false
})

function submitCategory() {
  emit('create-category', categoryName.value)
}

function submitBatchCmd() {
  const command = batchCmd.value.trim()
  if (!command || props.broadcastCount <= 0) return
  if (props.batchTargetsNeedGuard && batchCmdDangers.value.length > 0 && !batchDangerArmed.value) {
    batchDangerArmed.value = true
    return
  }
  emit('send-batch-cmd', command)
  batchCmd.value = ''
  batchDangerArmed.value = false
}
</script>

<template>
  <div v-if="categoryOpen" class="modal-backdrop">
    <form class="small-modal category-modal" @submit.prevent="submitCategory">
      <h2>新建分类</h2>
      <p class="hint">分类会保存在本机，可在新建或编辑连接时选择。</p>
      <label class="category-field">
        <span>分类名称</span>
        <input v-model="categoryName" autofocus maxlength="40" placeholder="例如：客户服务器" />
      </label>
      <p v-if="categoryError" class="category-error">{{ categoryError }}</p>
      <div class="small-foot">
        <button class="btn ghost" type="button" @click="emit('close-category')">取消</button>
        <button class="btn primary" type="submit" :disabled="categorySaving">
          {{ categorySaving ? '创建中…' : '创建分类' }}
        </button>
      </div>
    </form>
  </div>

  <div v-if="batchCmdOpen" class="modal-backdrop">
    <div class="small-modal" :class="{ 'batch-delete-modal': batchTargetsNeedGuard && batchCmdDangers.length > 0 }">
      <h2>批量执行命令</h2>
      <p class="hint">
        将向 {{ broadcastCount }} 个广播目标发送同一条命令。请先从顶部「输入广播」选择目标会话。
      </p>
      <textarea v-model="batchCmd" rows="4" placeholder="例如：df -h"></textarea>
      <div v-if="batchTargetsNeedGuard && batchCmdDangers.length > 0" class="batch-danger-box">
        <div class="batch-danger-title">
          <ShieldAlert :size="14" />
          <span>检测到高危命令（{{ batchCmdDangers.map((d) => d.label).join('、') }}）</span>
        </div>
        <p class="batch-danger-note">
          {{ batchDangerArmed ? '请再次点击下方红色按钮以确认向所有选中目标广播执行。' : '目标包含生产主机或多台会话，发送前将要求二次确认。' }}
        </p>
      </div>
      <div class="small-foot">
        <button class="btn ghost" @click="emit('close-batch-cmd')">取消</button>
        <button
          class="btn"
          :class="batchDangerArmed ? 'danger' : 'primary'"
          :disabled="!broadcastCount"
          @click="submitBatchCmd"
        >{{ batchDangerArmed ? '确认广播高危命令' : '发送' }}</button>
      </div>
    </div>
  </div>

  <div v-if="batchDeleteOpen" class="modal-backdrop">
    <div class="small-modal batch-delete-modal" role="alertdialog" aria-modal="true" aria-labelledby="batch-delete-title">
      <h2 id="batch-delete-title">批量删除连接</h2>
      <p class="hint">
        确定删除选中的 <strong>{{ batchDeleteAssets.length }}</strong> 个连接吗？连接配置、隧道和已保存的凭据会一并删除，此操作无法撤销。
      </p>
      <div class="batch-delete-names">
        <span v-for="asset in batchDeleteAssets" :key="asset.id">{{ asset.name }}</span>
      </div>
      <p v-if="batchDeleteError" class="category-error" role="alert">{{ batchDeleteError }}</p>
      <div class="small-foot">
        <button class="btn ghost" type="button" :disabled="batchDeleting" @click="emit('close-batch-delete')">取消</button>
        <button class="btn danger" type="button" :disabled="batchDeleting" @click="emit('confirm-batch-delete')">
          {{ batchDeleting ? '正在删除…' : '确认删除' }}
        </button>
      </div>
    </div>
  </div>

  <div v-if="closeConfirmTitle" class="modal-backdrop">
    <div class="small-modal close-confirm-modal">
      <h2>关闭会话</h2>
      <p class="hint">
        「{{ closeConfirmTitle }}」仍有活动会话。关闭后会断开远端连接，未保存的终端状态也无法恢复。
      </p>
      <div class="small-foot">
        <button class="btn ghost" @click="emit('cancel-close-tab')">取消</button>
        <button class="btn danger" @click="emit('confirm-close-tab')">关闭会话</button>
      </div>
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
.small-modal {
  width: 520px;
  max-width: calc(100vw - 28px);
  background: var(--glass-fill-strong);
  backdrop-filter: blur(28px) saturate(185%);
  -webkit-backdrop-filter: blur(28px) saturate(185%);
  border: 1px solid var(--glass-stroke);
  border-radius: 20px;
  padding: 18px 20px;
  box-shadow: var(--shadow-popover);
}
.close-confirm-modal { border-color: rgba(224, 108, 117, 0.48); }
.batch-delete-modal { border-color: var(--danger-border); }
.batch-danger-box {
  margin-top: 10px;
  padding: 9px 11px;
  border-radius: 10px;
  border: 1px solid var(--danger-border);
  background: var(--danger-bg);
  color: var(--danger-text);
}
.batch-danger-title { display: flex; align-items: center; gap: 6px; font-size: 12px; font-weight: 600; }
.batch-danger-note { margin: 4px 0 0; font-size: 11px; line-height: 1.5; opacity: 0.92; }
.batch-delete-names {
  max-height: 150px;
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  overflow: auto;
  padding: 9px;
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
}
.batch-delete-names span {
  max-width: 100%;
  overflow: hidden;
  padding: 3px 7px;
  color: var(--muted-strong);
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  font-size: 10.5px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.small-modal h2 { margin: 0 0 6px; font-size: 14px; }
.hint { color: var(--muted); font-size: 11.5px; line-height: 1.7; margin: 0 0 10px; }
.small-modal textarea {
  width: 100%;
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 8px;
  color: var(--text);
  padding: 8px 10px;
  font-family: Menlo, Monaco, monospace;
  font-size: 12px;
  resize: vertical;
  outline: none;
}
.small-foot { display: flex; justify-content: flex-end; gap: 8px; margin-top: 12px; }
.category-field { display: flex; flex-direction: column; gap: 6px; margin-top: 14px; color: var(--muted-strong); font-size: 12px; }
.category-field input {
  width: 100%;
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  color: var(--text);
  padding: 8px 10px;
  outline: none;
}
.category-field input:focus { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
.category-error { margin: 7px 0 0; color: var(--danger); font-size: 11.5px; }
</style>
