import { model } from '../../wailsjs/go/models'

export type Asset = model.Asset

/**
 * Event payload shapes. Wails only generates models for types reachable from
 * bound method signatures, so event payloads are declared here and must keep
 * matching the Go structs in internal/model.
 */
export interface SessionDataEvent {
  sessionID: string
  dataB64: string
}

export interface SessionClosedEvent {
  reconnect?: boolean
  tunnelIDs?: string[]
  sessionID: string
  reason: string
}

export interface HostKeyEvent {
  sessionID: string
  host: string
  fingerprint: string
  status: string
  message: string
}

export interface AuthQuestion {
  prompt: string
  echo: boolean
}

export interface AuthPromptEvent {
  id: string
  assetID: string
  name: string
  instruction: string
  questions: AuthQuestion[]
  timeoutSeconds: number
}

export interface CwdEvent {
  sessionID: string
  path: string
}

export interface RecordingEvent {
  sessionID: string
  active: boolean
  path: string
  message: string
}

export interface TransferProgressEvent {
  id: string
  sessionID: string
  name: string
  direction: string
  current: number
  total: number
  srcPath: string
  dstPath: string
  done: boolean
  error: string
}

export interface TunnelStatusEvent {
  sessionID: string
  tunnelID: string
  assetID: string
  name: string
  state: string
  message: string
  bindIp: string
  bindPort: number
}

/** Terminal input is sent as base64 so arbitrary bytes survive JSON. */
export function b64Encode(text: string): string {
  const bytes = new TextEncoder().encode(text)
  let binary = ''
  for (const b of bytes) binary += String.fromCharCode(b)
  return btoa(binary)
}

export function b64Decode(b64: string): Uint8Array {
  const binary = atob(b64)
  const out = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i)
  return out
}

const AUTH_LABELS: Record<string, string> = {
  password: '密码',
  privateKey: '私钥',
  agent: 'ssh-agent',
  none: '不验证',
}

export function authLabel(authType: string): string {
  return AUTH_LABELS[authType] ?? authType
}

const ENV_LABELS: Record<string, string> = {
  none: '无',
  auto: '自动',
  dev: '开发',
  test: '测试',
  prod: '生产',
}

export function envLabel(env: string): string {
  return ENV_LABELS[env] ?? '无'
}

export const ENV_COLORS: Record<string, string> = {
  none: '#3f4653',
  auto: '#61afef',
  dev: '#98c379',
  test: '#e5c07b',
  prod: '#e06c75',
}

const PROXY_LABELS: Record<string, string> = {
  none: '无',
  http: 'HTTP',
  https: 'HTTPS',
  socks5: 'SOCKS5',
  ssh: 'SSH 跳板',
}

export function proxyLabel(method: string): string {
  return PROXY_LABELS[method] ?? method
}

const TUNNEL_LABELS: Record<string, string> = {
  local: '本地转发',
  remote: '远程转发',
  localSocks5: '本地 SOCKS5',
  remoteSocks5: '远程 SOCKS5',
}

export function tunnelLabel(type: string): string {
  return TUNNEL_LABELS[type] ?? type
}

export function errorText(err: unknown): string {
  if (typeof err === 'string') return err
  let message: string
  if (err instanceof Error) {
    message = err.message
  } else if (err && typeof err === 'object' && 'message' in err) {
    message = String((err as { message: unknown }).message)
  } else {
    message = String(err)
  }
  if (
    message.includes("reading 'main'") ||
    message.includes("reading 'go'") ||
    message.includes('window.go') ||
    message.includes('window.runtime')
  ) {
    return '当前页面未连接到 HexShell 桌面宿主，请启动桌面应用后重试。'
  }
  return message
}

/** Wails injects both globals before the bundled frontend starts. */
export function hasWailsRuntime(): boolean {
  const globals = globalThis as typeof globalThis & {
    go?: { main?: { App?: unknown } }
    runtime?: unknown
  }
  return Boolean(globals.go?.main?.App && globals.runtime)
}

export function emptyAsset(): model.Asset {
  return model.Asset.createFrom({
    id: '',
    name: '',
    host: '',
    port: 22,
    user: '',
    authType: 'password',
    enableInteractiveAuth: false,
    proxy: { method: 'none', host: '', port: 0, user: '', timeout: 0, sshId: '', hasSecret: false },
    privateKeyPath: '',
    jumpPrivateKeyPath: '',
    agentSocket: '',
    terminalType: 'xterm-256color',
    charset: 'auto',
    heartbeat: 30,
    timeout: 12,
    initialCommand: '',
    workDir: '',
    envVars: [],
    enabledEnhanced: false,
    enabledPureTerm: false,
    enableSftp: true,
    enableLog: false,
    enableZmodem: false,
    enableTrzsz: false,
    enableX11: false,
    sftpRoot: false,
    initPath: '',
    sftpCommand: '',
    verifyHostKey: true,
    environment: 'none',
    color: '',
    note: '',
    expiry: '',
    tunnels: [],
    hasSecret: false,
    createdAt: '',
    updatedAt: '',
    lastUsedAt: '',
  })
}

export function emptyAssetInput(): model.AssetInput {
  return new model.AssetInput({
    asset: emptyAsset(),
    secret: '',
    proxySecret: '',
    jumpSecret: '',
    clearSecret: false,
  })
}

export function inputFromAsset(asset: Asset): model.AssetInput {
  return new model.AssetInput({
    asset: model.Asset.createFrom(asset),
    secret: '',
    proxySecret: '',
    jumpSecret: '',
    clearSecret: false,
  })
}

export function formatSize(bytes: number): string {
  if (!bytes || bytes < 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit++
  }
  return `${value >= 100 || unit === 0 ? Math.round(value) : value.toFixed(1)} ${units[unit]}`
}

export function formatTime(value: string): string {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

export function escapeRegExp(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

export interface HighlightRuleLike {
  pattern: string
  color: string
  regex: boolean
  caseSensitive: boolean
  enabled: boolean
}

function ansiColor(hex: string): string {
  const clean = (hex || '').replace('#', '')
  if (clean.length !== 6) return '\x1b[38;2;229;192;123m'
  const r = parseInt(clean.slice(0, 2), 16)
  const g = parseInt(clean.slice(2, 4), 16)
  const b = parseInt(clean.slice(4, 6), 16)
  return `\x1b[38;2;${r};${g};${b}m`
}

/** Length of the escape sequence starting at index, never zero. */
function escapeEnd(text: string, start: number): number {
  const next = text[start + 1]
  if (next === '[') {
    let i = start + 2
    while (i < text.length) {
      const code = text.charCodeAt(i)
      if (code >= 0x40 && code <= 0x7e) return i + 1
      i++
    }
    return text.length
  }
  if (next === ']') {
    let i = start + 2
    while (i < text.length) {
      if (text[i] === '\x07') return i + 1
      if (text[i] === '\x1b' && text[i + 1] === '\\') return i + 2
      i++
    }
    return text.length
  }
  return Math.min(start + 2, text.length)
}

/**
 * Colour matches inside terminal output by injecting SGR sequences.
 * Escape sequences are copied verbatim so a rule can never corrupt the stream,
 * and each coloured run closes with a foreground-only reset.
 */
export function highlightChunk(text: string, rules: HighlightRuleLike[]): string {
  const active = (rules ?? []).filter((r) => r.enabled && r.pattern.trim() !== '')
  if (active.length === 0 || text.indexOf('\x1b') === -1) {
    return active.length === 0 ? text : applyRules(text, active)
  }
  let out = ''
  let i = 0
  while (i < text.length) {
    const esc = text.indexOf('\x1b', i)
    if (esc < 0) {
      out += applyRules(text.slice(i), active)
      break
    }
    out += applyRules(text.slice(i, esc), active)
    const end = escapeEnd(text, esc)
    out += text.slice(esc, end)
    i = end
  }
  return out
}

// 编译过的正则按模式缓存：内置高亮是几条大交替正则，每个输出块都重新编译
// 一遍在高速输出时是纯浪费。规则的 g/gi 标志会带 lastIndex 状态，复用前清零。
const regexCache = new Map<string, RegExp>()

function cachedRegExp(body: string, flags: string): RegExp | null {
  const key = flags + '\u0000' + body
  let re = regexCache.get(key)
  if (!re) {
    try {
      re = new RegExp(body, flags)
    } catch {
      return null // an invalid user regex must never break the terminal
    }
    if (regexCache.size > 200) regexCache.clear()
    regexCache.set(key, re)
  }
  re.lastIndex = 0
  return re
}

function applyRules(plain: string, rules: HighlightRuleLike[]): string {
  if (!plain) return plain
  type Mark = { start: number; end: number; color: string }
  const marks: Mark[] = []

  for (const rule of rules) {
    const body = rule.regex ? rule.pattern : escapeRegExp(rule.pattern)
    const re = cachedRegExp(body, rule.caseSensitive ? 'g' : 'gi')
    if (!re) continue
    let match: RegExpExecArray | null
    let guard = 0
    while ((match = re.exec(plain)) !== null) {
      if (guard++ > 500) break
      if (match[0] === '') {
        re.lastIndex++
        continue
      }
      marks.push({ start: match.index, end: match.index + match[0].length, color: rule.color })
    }
  }
  if (marks.length === 0) return plain

  marks.sort((a, b) => a.start - b.start || b.end - a.end)
  let out = ''
  let cursor = 0
  for (const mark of marks) {
    if (mark.start < cursor) continue
    out += plain.slice(cursor, mark.start)
    out += ansiColor(mark.color) + plain.slice(mark.start, mark.end) + '\x1b[39m'
    cursor = mark.end
  }
  out += plain.slice(cursor)
  return out
}

/** Substitute {{name}} placeholders with user supplied values. */
export function applyParams(content: string, values: Record<string, string>): string {
  return content.replace(/\{\{\s*([^}]+?)\s*\}\}/g, (whole, name: string) => {
    const value = values[name.trim()]
    return value === undefined || value === '' ? whole : value
  })
}

/** Best-effort path join for remote (POSIX) paths. */
export function remoteJoin(dir: string, name: string): string {
  if (!dir) return name
  if (dir.endsWith('/')) return dir + name
  return dir + '/' + name
}

/** Parent directory of a POSIX path. */
export function remoteParent(dir: string): string {
  if (!dir || dir === '/') return '/'
  const trimmed = dir.endsWith('/') && dir.length > 1 ? dir.slice(0, -1) : dir
  const idx = trimmed.lastIndexOf('/')
  if (idx <= 0) return '/'
  return trimmed.slice(0, idx)
}
