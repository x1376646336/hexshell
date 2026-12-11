<script lang="ts" setup>
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { prefersReducedMotion } from '../lib/motion'

const props = defineProps<{
  version?: string
  logoSrc?: string
}>()

const phase = ref<'focus' | 'clearing' | 'done'>('done')
const timers: number[] = []

function clearAllTimers() {
  while (timers.length) {
    const id = timers.pop()
    if (id !== undefined) window.clearTimeout(id)
  }
}

function play() {
  clearAllTimers()
  if (prefersReducedMotion() || navigator.webdriver) {
    phase.value = 'done'
    return
  }
  phase.value = 'focus'
  timers.push(window.setTimeout(() => { phase.value = 'clearing' }, 580))
  timers.push(window.setTimeout(() => { phase.value = 'done' }, 1040))
}

onMounted(play)
onBeforeUnmount(clearAllTimers)
</script>

<template>
  <div
    v-if="phase !== 'done'"
    class="lens-intro"
    :class="`is-${phase}`"
    aria-hidden="true"
  >
    <div class="lens-pill">
      <span class="lens-sheen"></span>
      <img v-if="props.logoSrc" class="lens-logo" :src="props.logoSrc" alt="" width="24" height="24" />
      <span class="lens-dot"></span>
      <span class="lens-brand">HexShell</span>
      <span v-if="props.version" class="lens-ver metal-badge">v{{ props.version }}</span>
    </div>
  </div>
</template>

<style scoped>
.lens-intro {
  position: fixed;
  inset: 0;
  z-index: 95;
  display: grid;
  place-items: center;
  pointer-events: none;
  background: color-mix(in srgb, var(--bg) 52%, transparent);
  backdrop-filter: blur(34px) saturate(180%);
  -webkit-backdrop-filter: blur(34px) saturate(180%);
  transition: opacity 440ms var(--ease-out), backdrop-filter 440ms var(--ease-out);
}
.lens-intro.is-clearing {
  opacity: 0;
  backdrop-filter: blur(0px) saturate(100%);
  -webkit-backdrop-filter: blur(0px) saturate(100%);
}
.lens-pill {
  position: relative;
  overflow: hidden;
  display: inline-flex;
  align-items: center;
  gap: 11px;
  padding: 14px 26px;
  border-radius: 999px;
  background: var(--glass-fill);
  border: 1px solid var(--glass-stroke);
  box-shadow: var(--shadow-popover);
  animation: lensFocusIn 480ms var(--ease-out) both;
  transition: opacity 380ms var(--ease-out), filter 420ms var(--ease-out), transform 420ms var(--ease-out);
}
.lens-intro.is-clearing .lens-pill {
  opacity: 0;
  filter: blur(10px);
  transform: scale(1.05);
}
.lens-sheen {
  position: absolute;
  inset: 0;
  pointer-events: none;
  background: linear-gradient(110deg, transparent 20%, rgba(255, 255, 255, 0.55) 50%, transparent 80%);
  animation: lensSweep 680ms var(--ease-out) 80ms both;
}
.lens-logo {
  width: 24px;
  height: 24px;
  object-fit: contain;
}
.lens-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--accent);
  box-shadow: 0 0 12px var(--accent);
}
.lens-brand {
  font-size: 18px;
  font-weight: 700;
  letter-spacing: 0.04em;
  color: var(--text);
}
.lens-ver {
  font-size: 11px;
}
@keyframes lensFocusIn {
  from { opacity: 0; filter: blur(16px); transform: scale(0.91); }
  to { opacity: 1; filter: blur(0); transform: scale(1); }
}
@keyframes lensSweep {
  from { transform: translateX(-130%); }
  to { transform: translateX(130%); }
}
</style>
