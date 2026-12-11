<script lang="ts" setup>
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { prefersReducedMotion } from '../lib/motion'

const props = withDefaults(
  defineProps<{
    size?: number
    active?: boolean
  }>(),
  {
    size: 32,
    active: true,
  },
)

const canvas = ref<HTMLCanvasElement | null>(null)
let rafId: number | null = null

function hash(i: number, seed: number): number {
  const x = Math.sin(i * 127.1 + seed * 311.7) * 43758.5453
  return x - Math.floor(x)
}

const orbits = Array.from({ length: 10 }, (_, idx) => {
  const h1 = hash(idx, 1.7)
  const h2 = hash(idx, 5.2)
  const h3 = hash(idx, 8.9)
  const ro = 0.45 + 0.5 * h1
  const th = h1 * Math.PI * 2
  const phi = Math.acos(2 * h2 - 1)
  const nx = Math.sin(phi) * Math.cos(th)
  const ny = Math.cos(phi)
  const nz = Math.sin(phi) * Math.sin(th)
  let ux = -ny
  let uy = nx
  const uz = 0
  const ul = Math.max(1e-6, Math.hypot(ux, uy))
  ux /= ul
  uy /= ul
  return {
    ro,
    ux,
    uy,
    uz,
    vx: ny * uz - nz * uy,
    vy: nz * ux - nx * uz,
    vz: nx * uy - ny * ux,
    speed: (0.7 + 0.85 * h3) * (h3 > 0.5 ? 1 : -1),
    phase: h2 * 6,
  }
})

function drawFrame(timestamp: number) {
  const el = canvas.value
  if (!el) return
  const ctx = el.getContext('2d')
  if (!ctx) return

  const w = el.width
  const h = el.height
  const cx = w / 2
  const cy = h / 2
  const radius = w * 0.41
  const t = timestamp * 0.001

  ctx.clearRect(0, 0, w, h)
  const rgb = getComputedStyle(document.documentElement).getPropertyValue('--orb-rgb').trim() || '37, 118, 91'

  for (let i = 0; i < orbits.length; i++) {
    const o = orbits[i]
    const angle = o.phase + t * o.speed * 1.45
    const x = o.ro * (o.ux * Math.cos(angle) + o.vx * Math.sin(angle))
    const y = o.ro * (o.uy * Math.cos(angle) + o.vy * Math.sin(angle))
    const z = o.ro * (o.uz * Math.cos(angle) + o.vz * Math.sin(angle))
    const x1 = x * Math.cos(t * 0.65) - z * Math.sin(t * 0.65)
    const z1 = x * Math.sin(t * 0.65) + z * Math.cos(t * 0.65)
    const depth = Math.max(0.24, (z1 + 1.1) / 2.2)

    ctx.fillStyle = `rgba(${rgb}, ${(0.34 + depth * 0.64).toFixed(2)})`
    ctx.beginPath()
    ctx.arc(cx + x1 * radius, cy + y * radius, Math.max(1.3, (w / 28) * depth), 0, Math.PI * 2)
    ctx.fill()
  }
}

function stopLoop() {
  if (rafId !== null) {
    window.cancelAnimationFrame(rafId)
    rafId = null
  }
}

function startLoop() {
  stopLoop()
  if (!props.active || document.hidden) return
  if (prefersReducedMotion()) {
    drawFrame(1200)
    return
  }
  const tick = (ts: number) => {
    if (!props.active || document.hidden || prefersReducedMotion()) {
      rafId = null
      return
    }
    drawFrame(ts)
    rafId = window.requestAnimationFrame(tick)
  }
  rafId = window.requestAnimationFrame(tick)
}

function onVisibilityChange() {
  if (document.hidden) stopLoop()
  else startLoop()
}

watch(() => props.active, startLoop)

onMounted(() => {
  window.addEventListener('visibilitychange', onVisibilityChange)
  startLoop()
})

onBeforeUnmount(() => {
  window.removeEventListener('visibilitychange', onVisibilityChange)
  stopLoop()
})
</script>

<template>
  <canvas
    ref="canvas"
    class="thinking-orb"
    :width="size * 2"
    :height="size * 2"
    :style="{ width: `${size}px`, height: `${size}px` }"
    aria-hidden="true"
  />
</template>

<style scoped>
.thinking-orb {
  display: block;
  flex: 0 0 auto;
}
</style>
