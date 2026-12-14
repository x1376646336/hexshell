/**
 * Zero-snapshot Fullscreen WebGL Pond Water-Ripple Overlay Engine.
 *
 * Renders a 3D condensing water droplet and concentric damped pond waves
 * (bright directional specular crests, trough shadows, and center rebound
 * ripple) on a pre-warmed Top-Layer WebGL canvas synchronized with native
 * CSS View Transitions — zero screenshot latency, zero WKWebView side effects.
 */

export interface PondOverlayConfig {
  targetTheme: 'light' | 'dark'
  centerX?: number
  centerY?: number
  gatherMs?: number
  expandMs?: number
}

export interface PondOverlayHandle {
  /** Re-promotes the popover canvas above ::view-transition in the browser Top Layer. */
  promoteToTopLayer: () => void
  /** Starts the wave-expansion phase in lockstep with ::view-transition-new(root). */
  startExpansion: () => void
  cancel: () => void
}

const VERTEX_SHADER = `
attribute vec2 aPos;
varying vec2 vUv;
void main() {
  vUv = aPos * 0.5 + 0.5;
  gl_Position = vec4(aPos, 0.0, 1.0);
}
`

const FRAGMENT_SHADER = `
precision mediump float;

uniform vec2 uResolution;
uniform vec2 uCenter;
uniform float uTime;
uniform float uGatherDur;
uniform float uExpandDur;
uniform float uToDark;

varying vec2 vUv;

float easeOutCubic(float x) {
  float inv = 1.0 - clamp(x, 0.0, 1.0);
  return 1.0 - inv * inv * inv;
}

// Matches CSS cubic-bezier(0.22, 0.61, 0.36, 1) closely so wave crests stay locked to clip-path.
float easePondFront(float x) {
  float inv = 1.0 - clamp(x, 0.0, 1.0);
  return 1.0 - pow(inv, 2.35);
}

void main() {
  float aspect = uResolution.x / max(uResolution.y, 1.0);
  vec2 delta = (vUv - uCenter) * vec2(aspect, 1.0);
  float dist = length(delta);
  float baseDropR = 0.028;

  // -------------------------------------------------------------------------
  // Phase 1: Translucent 3D water droplet condenses at the center.
  // -------------------------------------------------------------------------
  if (uTime < uGatherDur) {
    if (dist > baseDropR * 2.6) {
      gl_FragColor = vec4(0.0);
      return;
    }

    float gp = clamp(uTime / max(uGatherDur, 0.001), 0.0, 1.0);
    float swell = gp < 0.72
      ? easeOutCubic(gp / 0.72) * 1.08
      : mix(1.08, 0.94, (gp - 0.72) / 0.28);
    float dropR = max(0.001, baseDropR * swell);

    // Soft outer contact shadow & ambient water halo.
    float haloRing = exp(-pow((dist - dropR * 1.32) / max(dropR * 0.78, 0.004), 2.0)) * gp;
    vec3 haloCol = uToDark > 0.5 ? vec3(0.06, 0.16, 0.30) : vec3(0.76, 0.90, 1.0);
    float haloA = haloRing * (uToDark > 0.5 ? 0.28 : 0.32);

    float outA = haloA;
    vec3 outPremul = haloCol * haloA;

    if (dist < dropR * 1.14) {
      float edgeMask = 1.0 - smoothstep(dropR * 0.88, dropR * 1.04, dist);
      float rNorm = clamp(dist / max(dropR, 0.0001), 0.0, 1.0);
      float h = sqrt(max(0.0, 1.0 - rNorm * rNorm));

      vec2 localP = delta / max(dropR, 0.0001);
      float spec = exp(-dot(localP - vec2(-0.34, 0.36), localP - vec2(-0.34, 0.36)) * 11.5);
      float caustic = exp(-dot(localP - vec2(0.18, -0.42), localP - vec2(0.18, -0.42)) * 7.5) * 0.52;
      float fresnel = pow(1.0 - h, 2.5);

      vec3 bodyCol = uToDark > 0.5
        ? mix(vec3(0.07, 0.14, 0.24), vec3(0.24, 0.52, 0.84), fresnel * 0.8)
        : mix(vec3(0.84, 0.93, 1.00), vec3(1.00, 1.00, 1.00), fresnel * 0.9);
      vec3 specCol = uToDark > 0.5 ? vec3(0.82, 0.94, 1.0) : vec3(1.0, 1.0, 1.0);
      vec3 dropRgb = bodyCol + specCol * (spec * 0.95 + caustic * 0.5 + fresnel * 0.45);
      float dropA = edgeMask * smoothstep(0.0, 0.18, gp) * (0.62 + fresnel * 0.34 + spec * 0.35);
      dropA = clamp(dropA, 0.0, 0.96);

      outPremul = dropRgb * dropA + outPremul * (1.0 - dropA);
      outA = dropA + outA * (1.0 - dropA);
    }

    gl_FragColor = vec4(outPremul, clamp(outA, 0.0, 1.0));
    return;
  }

  // -------------------------------------------------------------------------
  // Phase 2: Concentric pond waves rippling across the viewport.
  // -------------------------------------------------------------------------
  float maxX = max(uCenter.x, 1.0 - uCenter.x) * aspect;
  float maxY = max(uCenter.y, 1.0 - uCenter.y);
  float maxR = length(vec2(maxX, maxY)) + 0.08;

  float waveTime = uTime - uGatherDur;
  float wp = clamp(waveTime / max(uExpandDur, 0.001), 0.0, 1.0);
  float frontR = mix(baseDropR * 0.82, maxR, easePondFront(wp));
  float d = dist - frontR;

  if (d > 0.09) {
    gl_FragColor = vec4(0.0);
    return;
  }

  float reboundP = clamp((waveTime - 0.12) / (uExpandDur * 0.72), 0.0, 1.0);
  float reboundSlope = 0.0;
  bool inReboundBand = false;
  if (reboundP > 0.0 && reboundP < 1.0) {
    float reboundR = mix(0.006, maxR * 0.44, easePondFront(reboundP));
    float rd = dist - reboundR;
    if (abs(rd) < 0.14) {
      inReboundBand = true;
      float rEnv = exp(-abs(rd) * 25.0) * sin(reboundP * 3.14159265) * pow(1.0 - reboundP, 0.62);
      reboundSlope = cos(rd * 76.0) * rEnv * 0.56;
    }
  }

  if (d < -0.52 && !inReboundBand && waveTime > 0.20) {
    gl_FragColor = vec4(0.0);
    return;
  }

  vec2 dir = dist > 0.0001 ? delta / dist : vec2(0.0);
  float leadEnv = exp(-max(d, 0.0) * 42.0);
  float trailEnv = exp(-max(-d, 0.0) * 7.6);
  float packetEnv = d >= 0.0 ? leadEnv : trailEnv;
  float atten = smoothstep(0.0, 0.045, wp) * pow(1.0 - wp, 0.56);

  float rawSlope = (cos(d * 54.0) + 0.38 * cos(d * 92.0 + 1.15)) * packetEnv * atten;
  float totalSlope = rawSlope + reboundSlope;

  // Crisp meniscus hairline right along the leading reveal front.
  float meniscus = exp(-pow(d / 0.007, 2.0)) * atten;

  float impactFade = 1.0 - smoothstep(0.0, 0.18, waveTime);
  float impactGlow = impactFade > 0.001
    ? exp(-pow(dist / max(baseDropR * (1.25 + waveTime * 6.5), 0.01), 2.0)) * impactFade
    : 0.0;

  float crest = max(totalSlope, 0.0);
  float trough = max(-totalSlope, 0.0);
  float lightBias = 0.74 + 0.26 * dot(dir, vec2(-0.552, 0.834));
  float specBoost = pow(clamp(crest * lightBias, 0.0, 1.4), 1.3);

  vec3 crestColor = uToDark > 0.5
    ? vec3(0.58, 0.84, 1.00)
    : vec3(1.00, 1.00, 1.00);
  vec3 troughColor = uToDark > 0.5
    ? vec3(0.01, 0.04, 0.10)
    : vec3(0.16, 0.34, 0.56);

  float crestA = clamp(specBoost * (uToDark > 0.5 ? 0.44 : 0.56) + meniscus * 0.48 + impactGlow * 0.38, 0.0, 0.86);
  float troughA = clamp(trough * (uToDark > 0.5 ? 0.28 : 0.22), 0.0, 0.55);

  float outAlpha = clamp(crestA + troughA * (1.0 - crestA), 0.0, 0.88);
  vec3 outPremul = crestColor * crestA + troughColor * (troughA * (1.0 - crestA));

  gl_FragColor = vec4(outPremul, outAlpha);
}
`

interface PooledWebGL {
  canvas: HTMLCanvasElement
  gl: WebGLRenderingContext
  program: WebGLProgram
  buffer: WebGLBuffer
  uResolution: WebGLUniformLocation | null
  uCenter: WebGLUniformLocation | null
  uTime: WebGLUniformLocation | null
  uGatherDur: WebGLUniformLocation | null
  uExpandDur: WebGLUniformLocation | null
  uToDark: WebGLUniformLocation | null
}

let pooled: PooledWebGL | null = null
let activePondCancel: (() => void) | null = null

function compileShader(gl: WebGLRenderingContext, type: number, source: string): WebGLShader | null {
  const shader = gl.createShader(type)
  if (!shader) return null
  gl.shaderSource(shader, source)
  gl.compileShader(shader)
  if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
    gl.deleteShader(shader)
    return null
  }
  return shader
}

function createProgram(gl: WebGLRenderingContext): WebGLProgram | null {
  const vs = compileShader(gl, gl.VERTEX_SHADER, VERTEX_SHADER)
  const fs = compileShader(gl, gl.FRAGMENT_SHADER, FRAGMENT_SHADER)
  if (!vs || !fs) {
    if (vs) gl.deleteShader(vs)
    if (fs) gl.deleteShader(fs)
    return null
  }
  const program = gl.createProgram()
  if (!program) {
    gl.deleteShader(vs)
    gl.deleteShader(fs)
    return null
  }
  gl.attachShader(program, vs)
  gl.attachShader(program, fs)
  gl.linkProgram(program)
  gl.deleteShader(vs)
  gl.deleteShader(fs)
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
    gl.deleteProgram(program)
    return null
  }
  return program
}

function showPopoverSafe(el: HTMLElement): void {
  try {
    const pop = el as HTMLElement & { showPopover?: () => void; hidePopover?: () => void }
    if (typeof pop.showPopover === 'function') {
      try {
        pop.hidePopover?.()
      } catch {
        // Not currently open.
      }
      pop.showPopover()
    }
  } catch {
    // Fallback to fixed z-index when Popover API is unsupported.
  }
}

function hidePopoverSafe(el: HTMLElement): void {
  try {
    const pop = el as HTMLElement & { hidePopover?: () => void }
    pop.hidePopover?.()
  } catch {
    // Ignore.
  }
}

function acquirePool(): PooledWebGL | null {
  if (typeof window === 'undefined' || typeof document === 'undefined') return null
  if (pooled && !pooled.gl.isContextLost()) {
    if (!pooled.canvas.isConnected) {
      document.body.appendChild(pooled.canvas)
    }
    return pooled
  }

  pooled?.canvas.remove()
  pooled = null

  const canvas = document.createElement('canvas')
  canvas.className = 'theme-pond-canvas'
  canvas.setAttribute('aria-hidden', 'true')
  canvas.setAttribute('popover', 'manual')
  canvas.style.display = 'none'
  canvas.width = 2
  canvas.height = 2

  const gl = canvas.getContext('webgl', {
    alpha: true,
    premultipliedAlpha: true,
    antialias: false,
    depth: false,
    stencil: false,
    preserveDrawingBuffer: false,
    powerPreference: 'high-performance',
  })
  if (!gl) return null

  const program = createProgram(gl)
  if (!program) return null

  const buffer = gl.createBuffer()
  if (!buffer) {
    gl.deleteProgram(program)
    return null
  }

  gl.bindBuffer(gl.ARRAY_BUFFER, buffer)
  gl.bufferData(
    gl.ARRAY_BUFFER,
    new Float32Array([-1, -1, 1, -1, -1, 1, -1, 1, 1, -1, 1, 1]),
    gl.STATIC_DRAW,
  )

  gl.useProgram(program)
  const aPos = gl.getAttribLocation(program, 'aPos')
  gl.enableVertexAttribArray(aPos)
  gl.vertexAttribPointer(aPos, 2, gl.FLOAT, false, 0, 0)

  const instance: PooledWebGL = {
    canvas,
    gl,
    program,
    buffer,
    uResolution: gl.getUniformLocation(program, 'uResolution'),
    uCenter: gl.getUniformLocation(program, 'uCenter'),
    uTime: gl.getUniformLocation(program, 'uTime'),
    uGatherDur: gl.getUniformLocation(program, 'uGatherDur'),
    uExpandDur: gl.getUniformLocation(program, 'uExpandDur'),
    uToDark: gl.getUniformLocation(program, 'uToDark'),
  }

  canvas.addEventListener('webglcontextlost', (e) => {
    e.preventDefault()
    if (pooled === instance) pooled = null
  })

  document.body.appendChild(canvas)
  pooled = instance
  return instance
}

/**
 * Pre-compiles the WebGL pond-ripple shader during idle time so the first
 * theme toggle has zero WebGL cold-start stall.
 */
export function warmupPondRipple(): void {
  if (typeof window === 'undefined') return
  const run = () => {
    try {
      acquirePool()
    } catch {
      // Ignore environments without WebGL.
    }
  }
  const idle = (window as unknown as { requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => void })
    .requestIdleCallback
  if (typeof idle === 'function') {
    idle(run, { timeout: 1500 })
  } else {
    window.setTimeout(run, 600)
  }
}

export function cancelActivePondRipple(): void {
  activePondCancel?.()
  activePondCancel = null
}

/**
 * Starts the zero-snapshot Top-Layer WebGL pond ripple overlay immediately.
 */
export function startPondWaterOverlay(config: PondOverlayConfig): PondOverlayHandle | null {
  const pool = acquirePool()
  if (!pool) return null

  cancelActivePondRipple()

  const { canvas, gl } = pool
  const width = Math.max(1, window.innerWidth)
  const height = Math.max(1, window.innerHeight)

  if (canvas.width !== width || canvas.height !== height) {
    canvas.width = width
    canvas.height = height
  }

  const gatherDurSec = (config.gatherMs ?? 180) / 1000
  const expandDurSec = (config.expandMs ?? 960) / 1000
  const totalDurSec = gatherDurSec + expandDurSec + 0.08

  const cx = (config.centerX ?? width * 0.5) / width
  const cy = 1.0 - (config.centerY ?? height * 0.5) / height

  gl.viewport(0, 0, canvas.width, canvas.height)
  gl.uniform2f(pool.uResolution, canvas.width, canvas.height)
  gl.uniform2f(pool.uCenter, cx, cy)
  gl.uniform1f(pool.uGatherDur, gatherDurSec)
  gl.uniform1f(pool.uExpandDur, expandDurSec)
  gl.uniform1f(pool.uToDark, config.targetTheme === 'dark' ? 1.0 : 0.0)

  gl.clearColor(0, 0, 0, 0)
  gl.clear(gl.COLOR_BUFFER_BIT)
  gl.uniform1f(pool.uTime, 0.02)
  gl.drawArrays(gl.TRIANGLES, 0, 6)

  canvas.style.display = 'block'
  showPopoverSafe(canvas)

  let rafId: number | null = null
  let disposed = false
  let expansionStarted = false
  let expansionStartMs = 0

  const finish = () => {
    if (disposed) return
    disposed = true
    if (rafId !== null) {
      window.cancelAnimationFrame(rafId)
      rafId = null
    }
    hidePopoverSafe(canvas)
    canvas.style.display = 'none'
    gl.clear(gl.COLOR_BUFFER_BIT)
    if (activePondCancel === finish) {
      activePondCancel = null
    }
  }
  activePondCancel = finish

  const gatherStartMs = performance.now() - 20

  const tick = (now: number) => {
    if (disposed) return
    let elapsedSec: number
    if (!expansionStarted) {
      elapsedSec = Math.min(gatherDurSec - 0.002, (now - gatherStartMs) / 1000)
    } else {
      elapsedSec = gatherDurSec + (now - expansionStartMs) / 1000
    }

    gl.clear(gl.COLOR_BUFFER_BIT)
    gl.uniform1f(pool.uTime, elapsedSec)
    gl.drawArrays(gl.TRIANGLES, 0, 6)

    if (elapsedSec < totalDurSec) {
      rafId = window.requestAnimationFrame(tick)
    } else {
      finish()
    }
  }

  rafId = window.requestAnimationFrame(tick)

  return {
    promoteToTopLayer: () => {
      if (!disposed) showPopoverSafe(canvas)
    },
    startExpansion: () => {
      if (disposed || expansionStarted) return
      expansionStarted = true
      expansionStartMs = performance.now()
    },
    cancel: finish,
  }
}
