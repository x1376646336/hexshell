<script lang="ts" setup>
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ArrowDownToLine, CircleAlert, FileImage, LoaderCircle, X } from 'lucide-vue-next'
import { errorText } from '../../lib/api'
import { formatBytes, IMAGE_PREVIEW_LIMIT, imageMimeType } from '../../lib/sftpFiles'
import './sftpDialogs.css'

const props = defineProps<{
  sessionId: string
  path: string
  name: string
  bytes: number
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'download'): void
}>()

const src = ref('')
const width = ref(0)
const height = ref(0)
const zoom = ref<number | 'fit'>('fit')
const loading = ref(false)
const error = ref('')
let seq = 0

async function readRemoteFileBase64(sessionID: string, path: string, limit: number): Promise<string> {
  const fn = (window as unknown as {
    go?: { main?: { App?: { SftpReadFileBase64?: (s: string, p: string, l: number) => Promise<string> } } }
  }).go?.main?.App?.SftpReadFileBase64
  if (typeof fn !== 'function') {
    throw new Error('当前运行环境不支持二进制预览，请下载后查看')
  }
  return fn(sessionID, path, limit)
}

async function load() {
  const mime = imageMimeType(props.name)
  if (!props.path || !mime) return
  const current = ++seq
  src.value = ''
  width.value = 0
  height.value = 0
  zoom.value = 'fit'
  loading.value = true
  error.value = ''
  try {
    const b64 = await readRemoteFileBase64(props.sessionId, props.path, IMAGE_PREVIEW_LIMIT)
    if (current !== seq) return
    src.value = `data:${mime};base64,${b64}`
  } catch (e) {
    if (current !== seq) return
    error.value = errorText(e)
  } finally {
    if (current === seq) loading.value = false
  }
}

function onImageLoad(event: Event) {
  const img = event.target as HTMLImageElement | null
  if (!img) return
  width.value = img.naturalWidth || 0
  height.value = img.naturalHeight || 0
}

function adjustZoom(delta: number) {
  const current = zoom.value === 'fit' ? 1 : zoom.value
  zoom.value = Math.min(4, Math.max(0.25, Math.round((current + delta) * 100) / 100))
}

function onStageWheel(event: WheelEvent) {
  if (!event.ctrlKey && !event.metaKey) return
  event.preventDefault()
  adjustZoom(event.deltaY < 0 ? 0.2 : -0.2)
}

watch(() => [props.sessionId, props.path], () => void load())
onMounted(() => void load())
onBeforeUnmount(() => { seq += 1 })
</script>

<template>
  <div class="sftp-dialog-overlay" @click.self="emit('close')">
    <section class="card sftp-glass-dialog image-preview-dialog" role="dialog" aria-modal="true" aria-labelledby="image-preview-title">
      <header class="sftp-dialog-head">
        <span class="sftp-dialog-icon"><FileImage :size="18" /></span>
        <span class="sftp-dialog-titles">
          <span class="sftp-dialog-title-row">
            <strong id="image-preview-title">{{ name }}</strong>
          </span>
          <small :title="path">{{ path }}</small>
        </span>
        <span v-if="loading" class="sftp-status-pill">
          <LoaderCircle class="sftp-spin" :size="12" />
          <span>正在加载图片…</span>
        </span>
        <span v-else-if="width > 0" class="sftp-status-pill success">
          <span>{{ width }} × {{ height }}</span>
        </span>
        <button class="mini icon-only sftp-dialog-close" title="关闭" aria-label="关闭图片预览" @click="emit('close')">
          <X :size="14" />
        </button>
      </header>

      <div class="image-preview-stage" @wheel="onStageWheel">
        <div v-if="loading" class="image-preview-placeholder">
          <LoaderCircle class="sftp-spin" :size="24" />
          <span>正在读取远端图片…</span>
        </div>
        <div v-else-if="error" class="image-preview-placeholder error">
          <CircleAlert :size="24" />
          <span>{{ error }}</span>
          <button class="btn sftp-btn-glass" @click="load">重试</button>
        </div>
        <img
          v-else-if="src"
          :src="src"
          :alt="name"
          class="image-preview-img"
          :class="{ 'is-fit': zoom === 'fit' }"
          :style="zoom === 'fit' || width <= 0 ? undefined : { width: `${Math.round(width * zoom)}px`, height: 'auto' }"
          @load="onImageLoad"
        />
      </div>

      <footer class="sftp-dialog-foot">
        <span class="sftp-foot-meta">
          <span>{{ formatBytes(bytes) }}</span>
          <template v-if="width > 0">
            <span class="sftp-foot-dot" aria-hidden="true">·</span>
            <span>{{ zoom === 'fit' ? '适应窗口' : `${Math.round(zoom * 100)}%` }}</span>
          </template>
        </span>
        <span class="sftp-foot-spacer"></span>
        <button class="btn sftp-btn-glass" type="button" :disabled="!src" @click="adjustZoom(-0.25)">缩小</button>
        <button class="btn sftp-btn-glass" type="button" :disabled="!src" @click="zoom = 'fit'">适应</button>
        <button class="btn sftp-btn-glass" type="button" :disabled="!src" @click="zoom = 1">100%</button>
        <button class="btn sftp-btn-glass" type="button" :disabled="!src" @click="adjustZoom(0.25)">放大</button>
        <button class="btn sftp-btn-save" type="button" @click="emit('download')">
          <ArrowDownToLine :size="13" />下载
        </button>
      </footer>
    </section>
  </div>
</template>

<style scoped>
.image-preview-dialog {
  width: min(920px, 94vw);
  height: min(680px, 88vh);
}
.image-preview-stage {
  flex: 1;
  min-height: 0;
  margin: 14px 18px;
  border-radius: 12px;
  border: 1px solid rgba(15, 23, 42, 0.09);
  background-color: rgba(240, 245, 250, 0.72);
  background-image:
    linear-gradient(45deg, rgba(15, 23, 42, 0.05) 25%, transparent 25%),
    linear-gradient(-45deg, rgba(15, 23, 42, 0.05) 25%, transparent 25%),
    linear-gradient(45deg, transparent 75%, rgba(15, 23, 42, 0.05) 75%),
    linear-gradient(-45deg, transparent 75%, rgba(15, 23, 42, 0.05) 75%);
  background-size: 16px 16px;
  background-position: 0 0, 0 8px, 8px -8px, -8px 0;
  display: grid;
  place-items: center;
  overflow: auto;
  padding: 16px;
  box-sizing: border-box;
}
:global(:root[data-theme='dark'] .image-preview-stage) {
  border-color: rgba(255, 255, 255, 0.1);
  background-color: rgba(11, 15, 22, 0.74);
  background-image:
    linear-gradient(45deg, rgba(255, 255, 255, 0.045) 25%, transparent 25%),
    linear-gradient(-45deg, rgba(255, 255, 255, 0.045) 25%, transparent 25%),
    linear-gradient(45deg, transparent 75%, rgba(255, 255, 255, 0.045) 75%),
    linear-gradient(-45deg, transparent 75%, rgba(255, 255, 255, 0.045) 75%);
}
.image-preview-img {
  display: block;
  margin: auto;
  border-radius: 6px;
  box-shadow: 0 10px 30px rgba(0, 0, 0, 0.16);
}
.image-preview-img.is-fit {
  max-width: 100%;
  max-height: 100%;
  object-fit: contain;
}
.image-preview-placeholder {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  color: var(--muted);
  font-size: 12.5px;
}
.image-preview-placeholder.error {
  color: var(--danger);
}
</style>
