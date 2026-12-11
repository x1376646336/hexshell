import { nextTick, onBeforeUnmount, onMounted, ref, watch, type CSSProperties, type Ref } from 'vue'

export function prefersReducedMotion(): boolean {
  if (typeof window === 'undefined') return true
  if (document.documentElement.dataset.motion === 'reduced') return true
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

/**
 * Tracks the active item inside a segmented pill track and drives a sliding
 * Liquid Glass droplet indicator with an elastic morph pulse on switches.
 */
export function useDropletIndicator(
  trackRef: Ref<HTMLElement | null>,
  getActiveKey: () => unknown,
  itemSelector = '.active',
): {
  indicatorStyle: Ref<CSSProperties>
  flowing: Ref<boolean>
  sync: (animate?: boolean) => Promise<void>
} {
  const indicatorStyle = ref<CSSProperties>({ opacity: '0' })
  const flowing = ref(false)
  let flowTimer: number | null = null
  let flowRaf: number | null = null
  let resizeObserver: ResizeObserver | null = null

  const clearTimers = () => {
    if (flowTimer !== null) {
      window.clearTimeout(flowTimer)
      flowTimer = null
    }
    if (flowRaf !== null) {
      window.cancelAnimationFrame(flowRaf)
      flowRaf = null
    }
  }

  const measure = (animate = false) => {
    const track = trackRef.value
    if (!track) return
    const active = track.querySelector<HTMLElement>(itemSelector)
    if (!active || active.offsetWidth <= 0) {
      indicatorStyle.value = { opacity: '0' }
      return
    }
    indicatorStyle.value = {
      transform: `translate3d(${active.offsetLeft}px, 0, 0)`,
      width: `${active.offsetWidth}px`,
      opacity: '1',
    }
    if (animate && !prefersReducedMotion()) {
      clearTimers()
      flowing.value = false
      flowRaf = window.requestAnimationFrame(() => {
        flowRaf = null
        flowing.value = true
        flowTimer = window.setTimeout(() => {
          flowing.value = false
          flowTimer = null
        }, 440)
      })
    }
  }

  const sync = async (animate = false) => {
    await nextTick()
    measure(animate)
  }

  const attachObserver = (el: HTMLElement | null) => {
    resizeObserver?.disconnect()
    resizeObserver = null
    if (!el) return
    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(() => measure(false))
      resizeObserver.observe(el)
    }
    void sync(false)
  }

  onMounted(() => {
    attachObserver(trackRef.value)
  })

  watch(trackRef, (el) => {
    attachObserver(el)
  })

  watch(getActiveKey, () => {
    void sync(true)
  })

  onBeforeUnmount(() => {
    clearTimers()
    resizeObserver?.disconnect()
    resizeObserver = null
  })

  return { indicatorStyle, flowing, sync }
}

export interface ThemeTransitionOrigin {
  x: number
  y: number
}

interface ViewTransitionLike {
  ready: Promise<void>
  finished: Promise<void>
}

interface DocumentWithViewTransition {
  startViewTransition?: (cb: () => void | Promise<void>) => ViewTransitionLike
}

let themeSwitchTimer: number | null = null

export function resolvePointerOrigin(event?: MouseEvent | null, fallbackEl?: HTMLElement | null): ThemeTransitionOrigin {
  if (event && (event.clientX > 0 || event.clientY > 0)) {
    return { x: event.clientX, y: event.clientY }
  }
  const rect = fallbackEl?.getBoundingClientRect()
  if (rect && rect.width > 0 && rect.height > 0) {
    return { x: rect.left + rect.width / 2, y: rect.top + rect.height / 2 }
  }
  if (typeof window !== 'undefined') {
    return { x: Math.round(window.innerWidth * 0.5), y: Math.round(window.innerHeight * 0.5) }
  }
  return { x: 0, y: 0 }
}

export function triggerThemeCrossfade(durationMs = 400): void {
  if (typeof document === 'undefined' || prefersReducedMotion()) return
  const root = document.documentElement
  root.classList.add('theme-switching')
  if (themeSwitchTimer !== null) window.clearTimeout(themeSwitchTimer)
  themeSwitchTimer = window.setTimeout(() => {
    root.classList.remove('theme-switching')
    themeSwitchTimer = null
  }, durationMs)
}

/**
 * Runs a Light/Dark theme switch with an Apple radial View Transition wave from `origin`
 * when supported, and falls back smoothly to a multi-surface CSS crossfade otherwise.
 */
export function runThemeTransition(
  origin: ThemeTransitionOrigin,
  apply: () => void | Promise<void>,
): void {
  if (typeof document === 'undefined' || prefersReducedMotion()) {
    void apply()
    return
  }

  triggerThemeCrossfade(440)
  const doc = document as Document & DocumentWithViewTransition
  if (typeof doc.startViewTransition !== 'function') {
    void apply()
    return
  }

  const root = document.documentElement
  root.classList.add('theme-view-transition')
  try {
    const transition = doc.startViewTransition(async () => {
      await apply()
      await nextTick()
    })
    const maxX = Math.max(origin.x, window.innerWidth - origin.x)
    const maxY = Math.max(origin.y, window.innerHeight - origin.y)
    const radius = Math.hypot(maxX, maxY)
    void transition.ready
      .then(() => {
        root.animate(
          {
            clipPath: [
              `circle(0px at ${origin.x}px ${origin.y}px)`,
              `circle(${radius.toFixed(1)}px at ${origin.x}px ${origin.y}px)`,
            ],
          },
          {
            duration: 460,
            easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
            pseudoElement: '::view-transition-new(root)',
          },
        )
      })
      .catch(() => {})
    void transition.finished.finally(() => {
      root.classList.remove('theme-view-transition')
    })
  } catch {
    root.classList.remove('theme-view-transition')
    void apply()
  }
}

/**
 * Attaches a single passive pointermove listener on the shell root to drive
 * `.glass-specular` cursor refraction and `.metal-badge` brushed titanium reflections.
 */
export function setupPointerEffects(root: HTMLElement | null): () => void {
  if (!root) return () => {}

  const onPointerMove = (event: PointerEvent) => {
    if (event.pointerType === 'touch' || prefersReducedMotion()) return
    const target = event.target as Element | null
    if (!target) return

    const specular = target.closest<HTMLElement>('.glass-specular')
    if (specular) {
      const rect = specular.getBoundingClientRect()
      specular.style.setProperty('--gx', `${Math.round(event.clientX - rect.left)}px`)
      specular.style.setProperty('--gy', `${Math.round(event.clientY - rect.top)}px`)
    }

    const metal = target.closest<HTMLElement>('.metal-badge')
    if (metal) {
      const rect = metal.getBoundingClientRect()
      const x = event.clientX - rect.left
      const y = event.clientY - rect.top
      const deg = (Math.atan2(y - rect.height / 2, x - rect.width / 2) * 180) / Math.PI + 90
      metal.style.setProperty('--metal-deg', `${deg.toFixed(1)}deg`)
      metal.style.setProperty('--mx', `${Math.round(x)}px`)
      metal.style.setProperty('--my', `${Math.round(y)}px`)
    }
  }

  root.addEventListener('pointermove', onPointerMove, { passive: true })
  return () => root.removeEventListener('pointermove', onPointerMove)
}

interface RippleWave {
  x: number
  y: number
  r: number
  a: number
}

const activeRipples = new WeakMap<HTMLCanvasElement, { waves: RippleWave[]; raf: number | null }>()

/**
 * Emits a subtle Liquid Glass ripple wave on a 2D overlay canvas and stops its rAF loop automatically.
 */
export function emitCanvasRipple(
  canvas: HTMLCanvasElement | null,
  clientX?: number,
  clientY?: number,
): void {
  if (!canvas || prefersReducedMotion()) return
  const ctx = canvas.getContext('2d')
  if (!ctx) return

  const rect = canvas.getBoundingClientRect()
  if (rect.width <= 0 || rect.height <= 0) return
  if (canvas.width !== Math.round(rect.width) || canvas.height !== Math.round(rect.height)) {
    canvas.width = Math.round(rect.width)
    canvas.height = Math.round(rect.height)
  }

  const x = clientX !== undefined ? clientX - rect.left : rect.width * 0.78
  const y = clientY !== undefined ? clientY - rect.top : 54

  let state = activeRipples.get(canvas)
  if (!state) {
    state = { waves: [], raf: null }
    activeRipples.set(canvas, state)
  }
  state.waves.push({ x, y, r: 8, a: 0.45 })

  if (state.raf !== null) return

  const step = () => {
    if (!state || prefersReducedMotion()) {
      if (state) {
        state.waves.length = 0
        state.raf = null
      }
      ctx.clearRect(0, 0, canvas.width, canvas.height)
      return
    }
    ctx.clearRect(0, 0, canvas.width, canvas.height)
    const rgb = getComputedStyle(document.documentElement).getPropertyValue('--orb-rgb').trim() || '37, 118, 91'

    for (let i = state.waves.length - 1; i >= 0; i--) {
      const wave = state.waves[i]
      wave.r += 7.5
      wave.a *= 0.91
      if (wave.a < 0.02) {
        state.waves.splice(i, 1)
        continue
      }
      ctx.strokeStyle = `rgba(${rgb}, ${wave.a.toFixed(3)})`
      ctx.lineWidth = 1.8
      ctx.beginPath()
      ctx.arc(wave.x, wave.y, wave.r, 0, Math.PI * 2)
      ctx.stroke()
    }

    if (state.waves.length > 0) {
      state.raf = window.requestAnimationFrame(step)
    } else {
      ctx.clearRect(0, 0, canvas.width, canvas.height)
      state.raf = null
    }
  }

  state.raf = window.requestAnimationFrame(step)
}
