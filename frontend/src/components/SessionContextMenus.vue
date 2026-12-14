<script lang="ts" setup>
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  Clipboard,
  ClipboardPaste,
  Columns2,
  Copy,
  Eraser,
  KeyRound,
  Keyboard,
  Pencil,
  Power,
  RotateCcw,
  Rows2,
  Waypoints,
  X,
} from 'lucide-vue-next'

export interface TabContextDescriptor {
  title: string
  host: string
  paneId?: string
  paneCount: number
  connecting: boolean
  live: boolean
  external: boolean
  canReconnect: boolean
  canDisconnect: boolean
  canSplit: boolean
  x: number
  y: number
}

const props = defineProps<{
  sessionMenuOpen: boolean
  sessionAnchor: HTMLElement | null
  pureTerm: boolean
  rootBusy: boolean
  tabMenu: TabContextDescriptor | null
}>()

const emit = defineEmits<{
  (e: 'close-session-menu'): void
  (e: 'session-action', action: 'batch' | 'root' | 'tunnel' | 'copy' | 'paste' | 'clear'): void
  (e: 'close-tab-menu'): void
  (
    e: 'tab-action',
    action:
      | 'copy-name'
      | 'copy-host'
      | 'edit'
      | 'reconnect'
      | 'disconnect'
      | 'split-h'
      | 'split-v'
      | 'close-others'
      | 'close-pane'
      | 'close-tab',
  ): void
}>()

const sessionMenuRef = ref<HTMLElement | null>(null)
const sessionMenuStyle = ref<Record<string, string>>({})
const tabMenuRef = ref<HTMLElement | null>(null)
const tabMenuStyle = ref<Record<string, string>>({})

function positionSessionMenu() {
  const anchor = props.sessionAnchor
  if (!anchor) return
  const rect = anchor.getBoundingClientRect()
  const margin = 8
  const width = 210
  const left = Math.max(margin, Math.min(rect.right - width, window.innerWidth - width - margin))
  const availableBelow = window.innerHeight - rect.bottom - margin
  sessionMenuStyle.value = {
    left: `${Math.round(left)}px`,
    top: `${Math.round(rect.bottom + 5)}px`,
    width: `${width}px`,
    maxHeight: `${Math.max(180, availableBelow)}px`,
  }
}

function positionTabMenu() {
  const menu = props.tabMenu
  if (!menu) return
  const margin = 8
  const width = 220
  const height = Math.min(tabMenuRef.value?.offsetHeight ?? 360, window.innerHeight - margin * 2)
  const left = Math.max(margin, Math.min(menu.x, window.innerWidth - width - margin))
  const top = Math.max(margin, Math.min(menu.y, window.innerHeight - height - margin))
  tabMenuStyle.value = {
    left: `${Math.round(left)}px`,
    top: `${Math.round(top)}px`,
    width: `${width}px`,
    maxHeight: `${Math.max(180, window.innerHeight - margin * 2)}px`,
  }
}

function navigateButtons(container: HTMLElement | null, event: KeyboardEvent) {
  if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
  const buttons = Array.from(container?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? [])
  if (buttons.length === 0) return
  event.preventDefault()
  const current = buttons.indexOf(document.activeElement as HTMLButtonElement)
  let next = current
  if (event.key === 'Home') next = 0
  else if (event.key === 'End') next = buttons.length - 1
  else if (event.key === 'ArrowDown') next = current < 0 ? 0 : (current + 1) % buttons.length
  else next = current <= 0 ? buttons.length - 1 : current - 1
  buttons[next]?.focus()
}

function onPointerDown(event: PointerEvent) {
  const target = event.target as Node | null
  if (props.sessionMenuOpen && !(target && (props.sessionAnchor?.contains(target) || sessionMenuRef.value?.contains(target)))) {
    emit('close-session-menu')
  }
  if (props.tabMenu && !(target && tabMenuRef.value?.contains(target))) {
    emit('close-tab-menu')
  }
}

function onKeydown(event: KeyboardEvent) {
  if (event.key !== 'Escape') return
  if (props.sessionMenuOpen) emit('close-session-menu')
  if (props.tabMenu) emit('close-tab-menu')
}

function onResize() {
  if (props.sessionMenuOpen) positionSessionMenu()
  if (props.tabMenu) positionTabMenu()
}

watch(
  () => props.sessionMenuOpen,
  async (open) => {
    if (!open) return
    await nextTick()
    positionSessionMenu()
    sessionMenuRef.value?.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus()
  },
  { immediate: true },
)

watch(
  () => props.tabMenu,
  async (menu) => {
    if (!menu) return
    await nextTick()
    positionTabMenu()
    tabMenuRef.value?.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus()
  },
  { immediate: true },
)

onMounted(() => {
  document.addEventListener('pointerdown', onPointerDown, true)
  document.addEventListener('keydown', onKeydown)
  window.addEventListener('resize', onResize)
})

onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onPointerDown, true)
  document.removeEventListener('keydown', onKeydown)
  window.removeEventListener('resize', onResize)
})
</script>

<template>
  <Teleport to="body">
    <Transition name="glass-popover" appear>
      <section
        v-if="sessionMenuOpen"
        ref="sessionMenuRef"
        class="session-actions-menu"
        :style="sessionMenuStyle"
        role="menu"
        aria-label="更多会话操作"
        @keydown="navigateButtons(sessionMenuRef, $event)"
      >
        <button role="menuitem" @click="emit('session-action', 'batch')">
          <Keyboard :size="14" /><span>批量执行</span>
        </button>
        <button v-if="!pureTerm" role="menuitem" :disabled="rootBusy" @click="emit('session-action', 'root')">
          <KeyRound :size="14" /><span>{{ rootBusy ? '正在提权…' : 'Root 文件权限' }}</span>
        </button>
        <button v-if="!pureTerm" role="menuitem" @click="emit('session-action', 'tunnel')">
          <Waypoints :size="14" /><span>端口转发</span>
        </button>
        <div class="menu-separator"></div>
        <button role="menuitem" @click="emit('session-action', 'copy')">
          <Clipboard :size="14" /><span>复制选中内容</span>
        </button>
        <button role="menuitem" @click="emit('session-action', 'paste')">
          <ClipboardPaste :size="14" /><span>粘贴</span>
        </button>
        <button role="menuitem" @click="emit('session-action', 'clear')">
          <Eraser :size="14" /><span>清屏</span>
        </button>
      </section>
    </Transition>
  </Teleport>

  <Teleport to="body">
    <Transition name="glass-popover" appear>
      <section
        v-if="tabMenu"
        ref="tabMenuRef"
        class="tab-context-menu"
        :style="tabMenuStyle"
        role="menu"
        :aria-label="`${tabMenu.title} 会话操作`"
        @contextmenu.prevent
        @keydown="navigateButtons(tabMenuRef, $event)"
      >
        <header class="tab-context-head">
          <span class="tab-state" :class="{ connecting: tabMenu.connecting, closed: !tabMenu.connecting && !tabMenu.live }"></span>
          <span>
            <strong>{{ tabMenu.title }}</strong>
            <small>{{ tabMenu.host }}</small>
          </span>
        </header>
        <div class="tab-context-actions">
          <button role="menuitem" @click="emit('tab-action', 'copy-name')">
            <Copy :size="14" /><span>复制名称</span>
          </button>
          <button role="menuitem" @click="emit('tab-action', 'copy-host')">
            <Clipboard :size="14" /><span>复制 Host</span>
          </button>
          <button role="menuitem" :disabled="tabMenu.external" @click="emit('tab-action', 'edit')">
            <Pencil :size="14" /><span>编辑连接</span>
          </button>
          <div class="menu-separator"></div>
          <button role="menuitem" :disabled="!tabMenu.canReconnect" @click="emit('tab-action', 'reconnect')">
            <RotateCcw :size="14" /><span>{{ tabMenu.paneId ? '重新连接当前窗格' : '重新连接整个标签' }}</span>
          </button>
          <button role="menuitem" :disabled="!tabMenu.canDisconnect" @click="emit('tab-action', 'disconnect')">
            <Power :size="14" /><span>{{ tabMenu.paneId ? '断开当前窗格' : '断开全部会话' }}</span>
          </button>
          <div class="menu-separator"></div>
          <button role="menuitem" :disabled="!tabMenu.canSplit" @click="emit('tab-action', 'split-h')">
            <Columns2 :size="14" /><span>水平分屏</span>
          </button>
          <button role="menuitem" :disabled="!tabMenu.canSplit" @click="emit('tab-action', 'split-v')">
            <Rows2 :size="14" /><span>垂直分屏</span>
          </button>
          <div class="menu-separator"></div>
          <button v-if="tabMenu.paneId" role="menuitem" :disabled="tabMenu.paneCount <= 1" @click="emit('tab-action', 'close-others')">
            <X :size="14" /><span>关闭其他窗格</span>
          </button>
          <button v-if="tabMenu.paneId" class="danger" role="menuitem" @click="emit('tab-action', 'close-pane')">
            <X :size="14" /><span>关闭当前窗格</span>
          </button>
          <button class="danger" role="menuitem" @click="emit('tab-action', 'close-tab')">
            <X :size="14" /><span>关闭标签</span>
          </button>
        </div>
      </section>
    </Transition>
  </Teleport>
</template>

<style scoped>
.session-actions-menu,
.tab-context-menu {
  position: fixed;
  z-index: 90;
  background: var(--glass-fill-strong);
  backdrop-filter: blur(26px) saturate(185%);
  -webkit-backdrop-filter: blur(26px) saturate(185%);
  border: 1px solid var(--glass-stroke);
  border-radius: 14px;
  box-shadow: var(--shadow-popover);
}
.session-actions-menu {
  overflow-y: auto;
  padding: 5px;
}
.tab-context-menu {
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.tab-context-head {
  flex: 0 0 54px;
  height: 54px;
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 8px 11px;
  border-bottom: 1px solid var(--border);
  background: var(--panel-2);
}
.tab-context-head > span:last-child { min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.tab-context-head strong,
.tab-context-head small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tab-context-head strong { color: var(--text); font-size: 12px; font-weight: 600; }
.tab-context-head small { color: var(--muted); font-size: 10.5px; }
.tab-context-actions { flex: 1; min-height: 0; overflow-y: auto; padding: 5px; }
.session-actions-menu button,
.tab-context-actions button {
  width: 100%;
  height: 32px;
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 0 9px;
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--muted-strong);
  font-size: 11.5px;
  text-align: left;
  cursor: pointer;
}
.session-actions-menu button:hover:not(:disabled),
.session-actions-menu button:focus-visible,
.tab-context-actions button:hover:not(:disabled),
.tab-context-actions button:focus-visible {
  color: var(--text);
  background: var(--surface-hover);
  border-color: var(--border);
  outline: none;
}
.session-actions-menu button:active:not(:disabled),
.tab-context-actions button:active:not(:disabled) {
  color: var(--accent);
  background: var(--accent-soft);
}
.session-actions-menu button:disabled,
.tab-context-actions button:disabled { opacity: 0.42; cursor: default; }
.tab-context-actions button.danger { color: var(--danger); }
.tab-context-actions button.danger:hover,
.tab-context-actions button.danger:focus-visible {
  color: var(--danger-text);
  background: var(--danger-soft);
  border-color: var(--danger-border);
}
.menu-separator { height: 1px; margin: 4px 7px; background: var(--border); }
</style>
