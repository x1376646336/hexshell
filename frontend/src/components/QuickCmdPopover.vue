<script lang="ts" setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Plus, Search, Settings as SettingsIcon, X, Zap } from 'lucide-vue-next'
import type { model } from '../../wailsjs/go/models'

const props = defineProps<{
  anchor: HTMLElement | null
  commands: model.QuickCmd[]
  loading: boolean
  error: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'run', cmd: model.QuickCmd): void
  (e: 'manage', startNew: boolean): void
  (e: 'retry'): void
}>()

const search = ref('')
const menuRef = ref<HTMLElement | null>(null)
const searchRef = ref<HTMLInputElement | null>(null)
const menuStyle = ref<Record<string, string>>({})

const filteredCommands = computed(() => {
  const needle = search.value.trim().toLowerCase()
  if (!needle) return props.commands
  return props.commands.filter((cmd) => `${cmd.name} ${cmd.note} ${cmd.content}`.toLowerCase().includes(needle))
})

function positionMenu() {
  const anchor = props.anchor
  if (!anchor) return
  const rect = anchor.getBoundingClientRect()
  const width = Math.min(336, window.innerWidth - 16)
  const left = Math.max(8, Math.min(rect.left, window.innerWidth - width - 8))
  menuStyle.value = {
    left: `${Math.round(left)}px`,
    top: `${Math.round(rect.bottom + 6)}px`,
    width: `${Math.round(width)}px`,
    maxHeight: `${Math.max(180, Math.round(window.innerHeight - rect.bottom - 14))}px`,
  }
}

function focusInitial() {
  void nextTick(() => {
    if (props.commands.length > 0 && searchRef.value) {
      searchRef.value.focus()
    } else {
      menuRef.value?.querySelector<HTMLElement>('.quick-menu-item, .empty-state .btn, .quick-menu-foot button')?.focus()
    }
  })
}

function onPointerDown(event: PointerEvent) {
  const target = event.target as Node | null
  if (target && (props.anchor?.contains(target) || menuRef.value?.contains(target))) return
  emit('close')
}

function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') emit('close')
}

function navigateMenu(event: KeyboardEvent) {
  if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
  if (event.target === searchRef.value && (event.key === 'Home' || event.key === 'End')) return
  const buttons = Array.from(menuRef.value?.querySelectorAll<HTMLElement>('.quick-menu-item:not(:disabled)') ?? [])
  if (buttons.length === 0) return
  event.preventDefault()
  const current = buttons.indexOf(document.activeElement as HTMLElement)
  let next = current
  if (event.key === 'Home') next = 0
  else if (event.key === 'End') next = buttons.length - 1
  else if (event.key === 'ArrowDown') next = current < 0 ? 0 : (current + 1) % buttons.length
  else next = current <= 0 ? buttons.length - 1 : current - 1
  buttons[next]?.focus()
}

watch(
  () => props.loading,
  (isLoading) => {
    if (!isLoading) focusInitial()
  },
)

onMounted(() => {
  positionMenu()
  document.addEventListener('pointerdown', onPointerDown, true)
  document.addEventListener('keydown', onKeydown)
  window.addEventListener('resize', positionMenu)
  if (!props.loading) focusInitial()
})

onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onPointerDown, true)
  document.removeEventListener('keydown', onKeydown)
  window.removeEventListener('resize', positionMenu)
})
</script>

<template>
  <Teleport to="body">
    <Transition name="glass-popover" appear>
      <section
        ref="menuRef"
        class="quick-menu"
        :style="menuStyle"
        role="menu"
        aria-label="快捷命令"
        @keydown="navigateMenu"
      >
      <header class="quick-menu-head">
        <div>
          <strong>快捷命令</strong>
          <span>选择后发送到当前终端</span>
        </div>
        <button class="quick-icon-btn" title="新建快捷命令" aria-label="新建快捷命令" @click="emit('manage', true)">
          <Plus :size="15" />
        </button>
      </header>
      <div v-if="!loading && !error && commands.length" class="quick-menu-search">
        <Search :size="13" />
        <input
          ref="searchRef"
          v-model="search"
          type="text"
          placeholder="过滤快捷命令…"
          aria-label="过滤快捷命令"
          spellcheck="false"
        />
        <button v-if="search" type="button" class="quick-search-clear" title="清除过滤" @click="search = ''">
          <X :size="12" />
        </button>
      </div>
      <div class="quick-menu-list">
        <div v-if="loading" class="quick-menu-state" role="status">
          <span class="quick-spinner"></span>正在读取快捷命令…
        </div>
        <div v-else-if="error" class="quick-menu-state error-state">
          <span>{{ error }}</span>
          <button @click="emit('retry')">重试</button>
        </div>
        <div v-else-if="!commands.length" class="quick-menu-state empty-state">
          <strong>还没有快捷命令</strong>
          <span>新建后可在这里一键执行。</span>
          <button class="btn primary" @click="emit('manage', true)"><Plus :size="13" />新建快捷命令</button>
        </div>
        <div v-else-if="!filteredCommands.length" class="quick-menu-state empty-state">
          <strong>没有匹配的命令</strong>
          <span>换个关键词，或直接新建一条快捷命令。</span>
        </div>
        <button
          v-for="cmd in filteredCommands"
          v-else
          :key="cmd.id"
          class="quick-menu-item"
          role="menuitem"
          @click="emit('run', cmd)"
        >
          <span class="quick-command-main">
            <strong>{{ cmd.name || '未命名命令' }}</strong>
            <code>{{ cmd.content.split('\n')[0] }}</code>
          </span>
          <span v-if="cmd.params?.length" class="quick-menu-tag">{{ cmd.params.length }} 参数</span>
          <Zap v-else :size="14" class="quick-run-icon" />
        </button>
      </div>
      <footer class="quick-menu-foot">
        <span>{{ search ? `${filteredCommands.length} / ${commands.length} 条` : `${commands.length} 条命令` }}</span>
        <button @click="emit('manage', false)"><SettingsIcon :size="13" />管理快捷命令</button>
      </footer>
      </section>
    </Transition>
  </Teleport>
</template>

<style scoped>
.quick-menu {
  position: fixed;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background: var(--glass-fill-strong);
  backdrop-filter: blur(28px) saturate(190%);
  -webkit-backdrop-filter: blur(28px) saturate(190%);
  border: 1px solid var(--glass-stroke);
  border-radius: 14px;
  z-index: 80;
  box-shadow:
    0 20px 54px rgba(15, 23, 42, 0.24),
    0 0 0 1px var(--border),
    inset 0 1px 0 rgba(255, 255, 255, 0.35);
}
.quick-menu-head,
.quick-menu-foot {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: 44px;
  padding: 8px 10px;
}
.quick-menu-head { border-bottom: 1px solid var(--border); }
.quick-menu-head > div:first-child { min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.quick-menu-head strong { display: flex; align-items: center; gap: 5px; font-size: 12.5px; }
.quick-menu-head span,
.quick-menu-foot > span { font-size: 10.5px; color: var(--muted); }
.quick-icon-btn,
.quick-menu-foot button,
.quick-menu-state button:not(.btn) {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  min-height: 28px;
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  color: var(--muted-strong);
  cursor: pointer;
}
.quick-icon-btn { width: 28px; padding: 0; }
.quick-icon-btn:hover,
.quick-menu-foot button:hover,
.quick-menu-state button:not(.btn):hover {
  color: var(--text);
  background: var(--surface-hover);
  border-color: var(--border);
}
.quick-menu-search {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: 7px;
  margin: 8px 10px 4px;
  padding: 0 9px;
  height: 32px;
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 9px;
  color: var(--muted);
}
.quick-menu-search:focus-within {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft);
}
.quick-menu-search input {
  flex: 1;
  min-width: 0;
  border: 0;
  background: transparent;
  color: var(--text);
  font-size: 12px;
  outline: none;
}
.quick-search-clear {
  width: 20px;
  height: 20px;
  display: grid;
  place-items: center;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--muted);
  cursor: pointer;
}
.quick-search-clear:hover { color: var(--text); background: var(--surface-hover); }
.quick-menu-list { flex: 1; min-height: 0; overflow-y: auto; padding: 5px; }
.quick-menu-item {
  width: 100%;
  min-height: 52px;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 7px 9px;
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--radius-md);
  font-size: 12px;
  color: var(--text);
  cursor: pointer;
  text-align: left;
}
.quick-menu-item:hover,
.quick-menu-item:focus-visible { background: var(--surface-hover); border-color: var(--border); }
.quick-command-main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 4px; }
.quick-command-main strong,
.quick-command-main code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.quick-command-main strong { font-size: 12px; font-weight: 500; }
.quick-command-main code { padding: 0; border: 0; background: transparent; color: var(--muted); font-size: 10.5px; }
.quick-menu-tag { flex: 0 0 auto; font-size: 10px; color: var(--accent); background: var(--accent-soft); border-radius: 4px; padding: 2px 5px; }
.quick-run-icon { flex: 0 0 auto; color: var(--muted); }
.quick-menu-state {
  min-height: 112px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 16px;
  text-align: center;
  font-size: 11.5px;
  color: var(--muted);
}
.quick-menu-state.empty-state,
.quick-menu-state.error-state { flex-direction: column; }
.quick-menu-state strong { color: var(--text); font-size: 12px; }
.quick-menu-state .btn { display: inline-flex; align-items: center; gap: 5px; margin-top: 4px; }
.quick-spinner {
  width: 14px;
  height: 14px;
  border: 2px solid var(--border-strong);
  border-top-color: var(--accent);
  border-radius: 50%;
  animation: quickSpin 0.7s linear infinite;
}
@keyframes quickSpin { to { transform: rotate(360deg); } }
.quick-menu-foot { border-top: 1px solid var(--border); }
.quick-menu-foot button { padding: 3px 7px; font-size: 11px; }
</style>
