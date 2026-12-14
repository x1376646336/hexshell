import { nextTick, onBeforeUnmount, onMounted, ref, watch, type CSSProperties, type Ref } from 'vue'
import { cancelActivePondRipple, startPondWaterOverlay, warmupPondRipple } from './pondRipple'

export { warmupPondRipple }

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
  axis: 'x' | 'y' | 'both' = 'x',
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
    if (!active || active.offsetWidth <= 0 || active.offsetHeight <= 0) {
      indicatorStyle.value = { opacity: '0' }
      return
    }
    if (axis === 'both') {
      indicatorStyle.value = {
        transform: `translate3d(${active.offsetLeft}px, ${active.offsetTop}px, 0)`,
        width: `${active.offsetWidth}px`,
        height: `${active.offsetHeight}px`,
        opacity: '1',
      }
    } else if (axis === 'y') {
      indicatorStyle.value = {
        transform: `translate3d(0, ${active.offsetTop}px, 0)`,
        height: `${active.offsetHeight}px`,
        opacity: '1',
      }
    } else {
      indicatorStyle.value = {
        transform: `translate3d(${active.offsetLeft}px, 0, 0)`,
        width: `${active.offsetWidth}px`,
        opacity: '1',
      }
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

export interface ThemeTransitionOptions {
  targetTheme?: 'light' | 'dark'
  origin?: ThemeTransitionOrigin
}

interface ViewTransitionLike {
  ready: Promise<void>
  finished: Promise<void>
}

interface DocumentWithViewTransition {
  startViewTransition?: (cb: () => void | Promise<void>) => ViewTransitionLike
}

let themeSwitchTimer: number | null = null
let activeWaterCleanup: (() => void) | null = null
let activeWaterToken = 0

const WATER_DROPLET_GATHER_MS = 280
const WATER_RIPPLE_EXPAND_MS = 920
const WATER_RIPPLE_TAIL_MS = 240
const WATER_DROPLET_START_RADIUS = 14

/**
 * Evaluates cubic-bezier(0.22, 0.61, 0.36, 1) so the Canvas wave ring stays
 * locked to the exact front edge of the CSS View Transition clip-path circle.
 */
function easeWaterWave(t: number): number {
  const clamped = Math.max(0, Math.min(1, t))
  if (clamped === 0 || clamped === 1) return clamped
  const x1 = 0.22
  const y1 = 0.61
  const x2 = 0.36
  const y2 = 1.0
  const sampleX = (u: number) => 3 * (1 - u) * (1 - u) * u * x1 + 3 * (1 - u) * u * u * x2 + u * u * u
  const sampleDX = (u: number) => 3 * (1 - u) * (1 - u) * x1 + 6 * (1 - u) * u * (x2 - x1) + 3 * u * u * (1 - x2)
  const sampleY = (u: number) => 3 * (1 - u) * (1 - u) * u * y1 + 3 * (1 - u) * u * u * y2 + u * u * u

  let u = clamped
  for (let i = 0; i < 6; i++) {
    const err = sampleX(u) - clamped
    const dx = sampleDX(u)
    if (Math.abs(err) < 1e-4 || Math.abs(dx) < 1e-5) break
    u = Math.max(0, Math.min(1, u - err / dx))
  }
  return sampleY(u)
}

export function resolveViewportCenterOrigin(): ThemeTransitionOrigin {
  if (typeof window !== 'undefined') {
    return {
      x: Math.round(window.innerWidth * 0.5),
      y: Math.round(window.innerHeight * 0.5),
    }
  }
  return { x: 0, y: 0 }
}

export function resolvePointerOrigin(event?: MouseEvent | null, fallbackEl?: HTMLElement | null): ThemeTransitionOrigin {
  if (event && (event.clientX > 0 || event.clientY > 0)) {
    return { x: event.clientX, y: event.clientY }
  }
  const rect = fallbackEl?.getBoundingClientRect()
  if (rect && rect.width > 0 && rect.height > 0) {
    return { x: rect.left + rect.width / 2, y: rect.top + rect.height / 2 }
  }
  return resolveViewportCenterOrigin()
}

export function triggerThemeCrossfade(durationMs = 420): void {
  if (typeof document === 'undefined' || prefersReducedMotion()) return
  const root = document.documentElement
  root.classList.add('theme-switching')
  if (themeSwitchTimer !== null) window.clearTimeout(themeSwitchTimer)
  themeSwitchTimer = window.setTimeout(() => {
    root.classList.remove('theme-switching')
    themeSwitchTimer = null
  }, durationMs)
}

function createWaterStage(
  origin: ThemeTransitionOrigin,
  targetTheme: 'light' | 'dark',
): {
  stage: HTMLDivElement
  canvas: HTMLCanvasElement
  droplet: HTMLDivElement
  halo: HTMLDivElement
} {
  const stage = document.createElement('div')
  stage.className = `theme-water-stage theme-water-to-${targetTheme}`
  stage.setAttribute('aria-hidden', 'true')
  stage.style.setProperty('--water-x', `${origin.x}px`)
  stage.style.setProperty('--water-y', `${origin.y}px`)

  const canvas = document.createElement('canvas')
  canvas.className = 'theme-water-canvas'
  const dpr = Math.min(window.devicePixelRatio || 1, 2)
  const width = Math.max(1, window.innerWidth)
  const height = Math.max(1, window.innerHeight)
  canvas.width = Math.round(width * dpr)
  canvas.height = Math.round(height * dpr)
  canvas.style.width = `${width}px`
  canvas.style.height = `${height}px`

  const halo = document.createElement('div')
  halo.className = 'theme-water-halo'

  const droplet = document.createElement('div')
  droplet.className = 'theme-water-droplet'

  stage.appendChild(canvas)
  stage.appendChild(halo)
  stage.appendChild(droplet)
  document.body.appendChild(stage)

  return { stage, canvas, droplet, halo }
}

function startWaterRippleCanvas(
  canvas: HTMLCanvasElement,
  origin: ThemeTransitionOrigin,
  startRadius: number,
  maxRadius: number,
  targetTheme: 'light' | 'dark',
  onComplete: () => void,
): () => void {
  const ctx = canvas.getContext('2d')
  if (!ctx) {
    onComplete()
    return () => {}
  }

  const dpr = Math.min(window.devicePixelRatio || 1, 2)
  const width = canvas.width / dpr
  const height = canvas.height / dpr
  const startedAt = performance.now()
  const totalDuration = WATER_RIPPLE_EXPAND_MS + WATER_RIPPLE_TAIL_MS
  let rafId: number | null = null
  let cancelled = false

  // Palette tuned for crisp liquid refraction against both light->dark and dark->light transitions.
  const isToDark = targetTheme === 'dark'
  const crestCore = isToDark ? '148, 210, 255' : '255, 255, 255'
  const crestEdge = isToDark ? '52, 118, 198' : '116, 178, 245'
  const echoColor = isToDark ? '130, 196, 255' : '240, 248, 255'

  const drawRing = (radius: number, bandWidth: number, alpha: number, coreRgb: string, edgeRgb: string) => {
    if (alpha <= 0.004 || radius <= 1) return
    const inner = Math.max(0, radius - bandWidth * 0.82)
    const outer = radius + bandWidth * 0.48
    const grad = ctx.createRadialGradient(origin.x, origin.y, inner, origin.x, origin.y, outer)
    grad.addColorStop(0, `rgba(${edgeRgb}, 0)`)
    grad.addColorStop(0.54, `rgba(${edgeRgb}, ${(alpha * 0.36).toFixed(3)})`)
    grad.addColorStop(0.74, `rgba(${coreRgb}, ${(alpha * 0.88).toFixed(3)})`)
    grad.addColorStop(0.88, `rgba(${edgeRgb}, ${(alpha * 0.24).toFixed(3)})`)
    grad.addColorStop(1, `rgba(${edgeRgb}, 0)`)

    ctx.beginPath()
    ctx.arc(origin.x, origin.y, outer, 0, Math.PI * 2)
    ctx.fillStyle = grad
    ctx.fill()

    // Crisp specular meniscus hairline right along the leading wave front.
    ctx.beginPath()
    ctx.arc(origin.x, origin.y, radius, 0, Math.PI * 2)
    ctx.strokeStyle = `rgba(${coreRgb}, ${(alpha * 0.72).toFixed(3)})`
    ctx.lineWidth = Math.max(1, 1.75 - (radius / maxRadius) * 0.8)
    ctx.stroke()
  }

  const drawEcho = (radius: number, alpha: number, lineWidth: number) => {
    if (alpha <= 0.004 || radius <= 2) return
    ctx.beginPath()
    ctx.arc(origin.x, origin.y, radius, 0, Math.PI * 2)
    ctx.strokeStyle = `rgba(${echoColor}, ${alpha.toFixed(3)})`
    ctx.lineWidth = lineWidth
    ctx.stroke()
  }

  const frame = (now: number) => {
    if (cancelled) return
    const elapsed = now - startedAt
    ctx.save()
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
    ctx.clearRect(0, 0, width, height)

    // Primary wave crest locked to the clip-path radius.
    if (elapsed <= WATER_RIPPLE_EXPAND_MS + 80) {
      const p = Math.min(1, elapsed / WATER_RIPPLE_EXPAND_MS)
      const eased = easeWaterWave(p)
      const radius = startRadius + (maxRadius - startRadius) * eased
      const fadeIn = Math.min(1, elapsed / 75)
      const fadeOut = Math.pow(1 - p, 0.72)
      const alpha = fadeIn * fadeOut * (isToDark ? 0.56 : 0.64)
      const bandWidth = 22 + eased * 28
      drawRing(radius, bandWidth, alpha, crestCore, crestEdge)
    }

    // Secondary & tertiary gentle surface ripples trailing behind the main wave.
    const echoes = [
      { delay: 115, duration: WATER_RIPPLE_EXPAND_MS * 0.92, scale: 0.74, peak: isToDark ? 0.26 : 0.32, width: 1.35 },
      { delay: 235, duration: WATER_RIPPLE_EXPAND_MS * 0.86, scale: 0.52, peak: isToDark ? 0.16 : 0.2, width: 1.05 },
    ]
    for (const echo of echoes) {
      const local = elapsed - echo.delay
      if (local <= 0 || local >= echo.duration) continue
      const ep = local / echo.duration
      const eased = easeWaterWave(ep)
      const r = startRadius * 0.65 + (maxRadius * echo.scale - startRadius * 0.65) * eased
      const a = Math.sin(Math.min(1, ep * 4.5) * (Math.PI / 2)) * Math.pow(1 - ep, 1.35) * echo.peak
      drawEcho(r, a, echo.width)
    }

    ctx.restore()

    if (elapsed < totalDuration) {
      rafId = window.requestAnimationFrame(frame)
    } else {
      rafId = null
      onComplete()
    }
  }

  rafId = window.requestAnimationFrame(frame)
  return () => {
    cancelled = true
    if (rafId !== null) {
      window.cancelAnimationFrame(rafId)
      rafId = null
    }
  }
}

/**
 * Runs a Light/Dark theme switch where a translucent water droplet condenses at
 * the center of the viewport and gently ripples outward to reveal the new theme.
 */
export function runThemeTransition(
  originOrOptions: ThemeTransitionOrigin | ThemeTransitionOptions | undefined,
  apply: () => void | Promise<void>,
): void {
  if (typeof document === 'undefined' || prefersReducedMotion()) {
    void apply()
    return
  }

  // Cancel any in-flight water stage cleanly so rapid toggles never leave stale overlays.
  activeWaterCleanup?.()
  activeWaterCleanup = null
  cancelActivePondRipple()
  const token = ++activeWaterToken

  const opts: ThemeTransitionOptions =
    originOrOptions && 'x' in originOrOptions
      ? { origin: originOrOptions }
      : (originOrOptions ?? {})

  const origin = opts.origin ?? resolveViewportCenterOrigin()
  const currentTheme = document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light'
  const targetTheme: 'light' | 'dark' = opts.targetTheme ?? (currentTheme === 'dark' ? 'light' : 'dark')

  const doc = document as Document & DocumentWithViewTransition
  const supportsViewTransition = typeof doc.startViewTransition === 'function'

  const maxX = Math.max(origin.x, window.innerWidth - origin.x)
  const maxY = Math.max(origin.y, window.innerHeight - origin.y)
  const maxRadius = Math.hypot(maxX, maxY) + 4

  // Preferred path: Zero-snapshot Top-Layer WebGL pond ripple paired with native View Transition.
  const gatherMs = 180
  const expandMs = 960
  const pond = startPondWaterOverlay({
    targetTheme,
    centerX: origin.x,
    centerY: origin.y,
    gatherMs,
    expandMs,
  })
  if (pond) {
    let gatherTimer: number | null = null
    const cleanup = () => {
      if (gatherTimer !== null) {
        window.clearTimeout(gatherTimer)
        gatherTimer = null
      }
      pond.cancel()
      document.documentElement.classList.remove('theme-view-transition')
      if (activeWaterCleanup === cleanup) {
        activeWaterCleanup = null
      }
    }
    activeWaterCleanup = cleanup

    gatherTimer = window.setTimeout(() => {
      gatherTimer = null
      if (token !== activeWaterToken) return
      if (!supportsViewTransition) {
        triggerThemeCrossfade(680)
        pond.startExpansion()
        void apply()
        return
      }
      const root = document.documentElement
      root.classList.remove('theme-switching')
      if (themeSwitchTimer !== null) {
        window.clearTimeout(themeSwitchTimer)
        themeSwitchTimer = null
      }
      root.classList.add('theme-view-transition')
      try {
        const transition = doc.startViewTransition!(async () => {
          await apply()
          await nextTick()
        })
        void transition.ready
          .then(() => {
            if (token !== activeWaterToken) return
            pond.promoteToTopLayer()
            pond.startExpansion()
            root.animate(
              {
                clipPath: [
                  `circle(${WATER_DROPLET_START_RADIUS}px at ${origin.x}px ${origin.y}px)`,
                  `circle(${maxRadius.toFixed(1)}px at ${origin.x}px ${origin.y}px)`,
                ],
              },
              {
                duration: expandMs,
                easing: 'cubic-bezier(0.22, 0.61, 0.36, 1)',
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
        triggerThemeCrossfade(560)
        pond.startExpansion()
        void apply()
      }
    }, gatherMs)
    return
  }

  const { stage, canvas, droplet, halo } = createWaterStage(origin, targetTheme)
  let gatherTimer: number | null = null
  let stopCanvas: (() => void) | null = null
  let cleaned = false

  const cleanup = () => {
    if (cleaned) return
    cleaned = true
    if (gatherTimer !== null) {
      window.clearTimeout(gatherTimer)
      gatherTimer = null
    }
    stopCanvas?.()
    stopCanvas = null
    document.documentElement.classList.remove('theme-view-transition')
    stage.remove()
    if (activeWaterCleanup === cleanup) {
      activeWaterCleanup = null
    }
  }
  activeWaterCleanup = cleanup

  // Phase 1: Condense and well up a water droplet at the center before revealing the new theme.
  droplet.animate(
    [
      { transform: 'translate(-50%, -50%) scale(0.16)', opacity: 0, filter: 'blur(6px)' },
      { transform: 'translate(-50%, -50%) scale(1.08)', opacity: 1, filter: 'blur(0px)', offset: 0.74 },
      { transform: 'translate(-50%, -50%) scale(0.92)', opacity: 0.98, filter: 'blur(0px)' },
    ],
    {
      duration: WATER_DROPLET_GATHER_MS,
      easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
      fill: 'forwards',
    },
  )

  halo.animate(
    [
      { transform: 'translate(-50%, -50%) scale(0.35)', opacity: 0 },
      { transform: 'translate(-50%, -50%) scale(1.15)', opacity: 0.68, offset: 0.78 },
      { transform: 'translate(-50%, -50%) scale(1.0)', opacity: 0.52 },
    ],
    {
      duration: WATER_DROPLET_GATHER_MS,
      easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
      fill: 'forwards',
    },
  )

  const dissolveDroplet = () => {
    droplet.animate(
      [
        { transform: 'translate(-50%, -50%) scale(0.92)', opacity: 0.96, filter: 'blur(0px)' },
        { transform: 'translate(-50%, -50%) scale(1.85)', opacity: 0, filter: 'blur(5px)' },
      ],
      {
        duration: 240,
        easing: 'cubic-bezier(0.22, 0.61, 0.36, 1)',
        fill: 'forwards',
      },
    )
    halo.animate(
      [
        { transform: 'translate(-50%, -50%) scale(1.0)', opacity: 0.52 },
        { transform: 'translate(-50%, -50%) scale(2.4)', opacity: 0 },
      ],
      {
        duration: 280,
        easing: 'cubic-bezier(0.22, 0.61, 0.36, 1)',
        fill: 'forwards',
      },
    )
  }

  // Phase 2: Once the droplet reaches full tension, break into a smooth radial wave.
  gatherTimer = window.setTimeout(() => {
    gatherTimer = null
    if (token !== activeWaterToken) return

    if (!supportsViewTransition) {
      triggerThemeCrossfade(680)
      dissolveDroplet()
      void apply()
      stopCanvas = startWaterRippleCanvas(
        canvas,
        origin,
        WATER_DROPLET_START_RADIUS,
        maxRadius,
        targetTheme,
        () => cleanup(),
      )
      return
    }

    const root = document.documentElement
    // Ensure fallback crossfade class is not active while View Transition snapshots the new theme.
    root.classList.remove('theme-switching')
    if (themeSwitchTimer !== null) {
      window.clearTimeout(themeSwitchTimer)
      themeSwitchTimer = null
    }
    root.classList.add('theme-view-transition')

    let viewTransitionDone = false
    let canvasDone = false
    const tryFinish = () => {
      if (viewTransitionDone && canvasDone) cleanup()
    }

    try {
      const transition = doc.startViewTransition!(async () => {
        await apply()
        await nextTick()
      })

      void transition.ready
        .then(() => {
          if (token !== activeWaterToken) return
          dissolveDroplet()
          stopCanvas = startWaterRippleCanvas(
            canvas,
            origin,
            WATER_DROPLET_START_RADIUS,
            maxRadius,
            targetTheme,
            () => {
              canvasDone = true
              tryFinish()
            },
          )
          root.animate(
            {
              clipPath: [
                `circle(${WATER_DROPLET_START_RADIUS}px at ${origin.x}px ${origin.y}px)`,
                `circle(${maxRadius.toFixed(1)}px at ${origin.x}px ${origin.y}px)`,
              ],
            },
            {
              duration: WATER_RIPPLE_EXPAND_MS,
              easing: 'cubic-bezier(0.22, 0.61, 0.36, 1)',
              pseudoElement: '::view-transition-new(root)',
            },
          )
        })
        .catch(() => {
          canvasDone = true
          tryFinish()
        })

      void transition.finished.finally(() => {
        root.classList.remove('theme-view-transition')
        viewTransitionDone = true
        tryFinish()
      })
    } catch {
      root.classList.remove('theme-view-transition')
      triggerThemeCrossfade(560)
      dissolveDroplet()
      void apply()
      stopCanvas = startWaterRippleCanvas(
        canvas,
        origin,
        WATER_DROPLET_START_RADIUS,
        maxRadius,
        targetTheme,
        () => cleanup(),
      )
    }
  }, WATER_DROPLET_GATHER_MS)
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
