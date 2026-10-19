<script lang="ts" setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  FileText,
  LoaderCircle,
  Maximize2,
  Minimize2,
  Package,
  Pause,
  Play,
  RefreshCw,
  Rocket,
  Trash2,
  WrapText,
  XCircle,
} from 'lucide-vue-next'
import { model } from '../../wailsjs/go/models'
import { DeployJar, ProbeJar, SessionCwd, TailRemoteLog } from '../../wailsjs/go/main/App'
import { errorText, formatSize, formatTime, remoteJoin } from '../lib/api'

const props = defineProps<{
  sessionId: string
  host?: string
  initialDir?: string
  initialJar?: string
}>()

const emit = defineEmits<{ (e: 'close'): void }>()

const phase = ref<'loading' | 'ready' | 'deploying' | 'done'>('loading')
const error = ref('')
const probe = ref<model.JarProbe | null>(null)
const dir = ref(props.initialDir ?? '')
const selected = ref('')
const command = ref('')
const javaExecutable = ref('java')
const xms = ref('')
const xmx = ref('')
const extraJvmArgs = ref('')
const applicationArgs = ref('')
const jarUsesAbsolutePath = ref(false)
const advancedCommandOpen = ref(false)
const logPath = ref('')
const commandTouched = ref(false)
const logTouched = ref(false)
const result = ref<model.DeployResult | null>(null)
const runningName = ref('')
const confirmRestart = ref(false)
const configOpen = ref(true)
const logOpen = ref(false)
const liveLog = ref('')
const logOffset = ref(-1)
const logSize = ref(0)
const logReadError = ref('')
const logFetching = ref(false)
const logFollowing = ref(true)
const logExpanded = ref(false)
const logWrap = ref(true)
const logViewport = ref<HTMLElement | null>(null)

const logChunkSize = 512 * 1024
const maxLogDisplay = 2 * 1024 * 1024
let logTimer: ReturnType<typeof setTimeout> | undefined
let disposed = false
let logGeneration = 0

const jars = computed<model.DeployJar[]>(() => probe.value?.jars ?? [])
const processes = computed<model.JarProcess[]>(() => probe.value?.processes ?? [])
const pids = computed<number[]>(() => processes.value.map((proc) => proc.pid))
const otherPids = computed<number[]>(() => probe.value?.otherPids ?? [])
const selectedJar = computed(() => jars.value.find((jar) => jar.name === selected.value) ?? null)
const primaryProcess = computed(() => processes.value[0] ?? null)
const managedService = computed(() => processes.value.find((proc) => proc.service)?.service ?? '')
const busy = computed(() => phase.value === 'deploying')
const commandHasJar = computed(() => /(^|\s)-jar\s+/.test(command.value.trim()))
const commandJarMatchesSelected = computed(() => {
  const match = command.value.trim().match(/(?:^|\s)-jar\s+((?:"[^"]*"|'[^']*'|\S+))/)
  return !!match && basename(unquoteShellArg(match[1] ?? '')) === selected.value
})
const configSummary = computed(() => {
  const parts = [
    xms.value.trim() ? `Xms ${xms.value.trim()}` : '',
    xmx.value.trim() ? `Xmx ${xmx.value.trim()}` : '',
    extraJvmArgs.value.trim() ? '含 JVM 参数' : '',
    applicationArgs.value.trim() ? '含应用参数' : '',
  ].filter(Boolean)
  return parts.join(' · ') || '默认参数'
})
const parameterError = computed(() => {
  const pattern = /^\d+(?:[kKmMgGtT])?$/
  if (xms.value.trim() && !pattern.test(xms.value.trim())) return '初始堆内存格式不正确，请输入如 512m 或 2g'
  if (xmx.value.trim() && !pattern.test(xmx.value.trim())) return '最大堆内存格式不正确，请输入如 1024m 或 4g'
  const min = memoryBytes(xms.value)
  const max = memoryBytes(xmx.value)
  if (min > 0 && max > 0 && min > max) return '初始堆内存不能大于最大堆内存'
  return ''
})
const canDeploy = computed(
  () =>
    phase.value === 'ready' &&
    !managedService.value &&
    !parameterError.value &&
    commandHasJar.value &&
    commandJarMatchesSelected.value &&
    !!selected.value &&
    command.value.trim().length > 0,
)

function basename(path: string): string {
  const at = path.lastIndexOf('/')
  return at >= 0 ? path.slice(at + 1) : path
}

function uptimeText(seconds: number): string {
  if (!seconds || seconds < 0) return '—'
  const days = Math.floor(seconds / 86400)
  if (days >= 1) return `${days} 天 ${Math.floor((seconds % 86400) / 3600)} 小时`
  const hours = Math.floor(seconds / 3600)
  if (hours >= 1) return `${hours} 小时 ${Math.floor((seconds % 3600) / 60)} 分`
  const minutes = Math.floor(seconds / 60)
  return minutes >= 1 ? `${minutes} 分钟` : `${seconds} 秒`
}

function shellArg(value: string): string {
  if (/^[A-Za-z0-9_./:@%+=,-]+$/.test(value)) return value
  return `'${value.replace(/'/g, `'\\''`)}'`
}

function unquoteShellArg(value: string): string {
  const trimmed = value.trim()
  if (trimmed.length >= 2 && ((trimmed.startsWith("'") && trimmed.endsWith("'")) || (trimmed.startsWith('"') && trimmed.endsWith('"')))) {
    return trimmed.slice(1, -1)
  }
  return trimmed
}

function replaceJarArgument(base: string, jar: string): string {
  const jarPattern = /(^|\s)(-jar\s+)((?:"[^"]*"|'[^']*'|\S+))/
  if (!jarPattern.test(base)) return `java -jar ${shellArg(jar)}`
  return base.replace(jarPattern, (_all, lead: string, flag: string, current: string) => {
    const currentPath = unquoteShellArg(current)
    const nextPath = currentPath.includes('/') ? remoteJoin(dir.value, jar) : jar
    return `${lead}${flag}${shellArg(nextPath)}`
  })
}

/** Build the next command while retaining the running process' JVM and app arguments. */
function commandFor(jar: string): string {
  const base = (primaryProcess.value?.cmdline ?? probe.value?.cmdline ?? '').trim()
  return base ? replaceJarArgument(base, jar) : `java -jar ${shellArg(jar)}`
}

function memoryBytes(value: string): number {
  const match = value.trim().match(/^(\d+)([kKmMgGtT])?$/)
  if (!match) return 0
  const amount = Number(match[1])
  const unit = (match[2] ?? '').toLowerCase()
  const multiplier: Record<string, number> = {
    '': 1,
    k: 1024,
    m: 1024 ** 2,
    g: 1024 ** 3,
    t: 1024 ** 4,
  }
  return amount * (multiplier[unit] ?? 1)
}

function readMemoryFlag(params: string, name: 'Xms' | 'Xmx'): string {
  return params.match(new RegExp(`(?:^|\\s)-${name}([^\\s]+)`))?.[1] ?? ''
}

function removeMemoryFlag(params: string, name: 'Xms' | 'Xmx'): string {
  return params.replace(new RegExp(`(^|\\s)-${name}[^\\s]+`, 'g'), ' ').replace(/\s+/g, ' ').trim()
}

function parseStructuredCommand(value: string) {
  const match = value.trim().match(/^(.*?)\s+-jar\s+((?:"[^"]*"|'[^']*'|\S+))(?:\s+(.*))?$/)
  if (!match) return
  const prefix = (match[1] ?? '').trim()
  const prefixParts = prefix.split(/\s+/).filter(Boolean)
  const javaAt = prefixParts.findIndex((part) => /(^|\/)java$/.test(unquoteShellArg(part)))
  const launcherEnd = javaAt >= 0 ? javaAt + 1 : Math.min(1, prefixParts.length)
  javaExecutable.value = prefixParts.slice(0, launcherEnd).join(' ') || 'java'
  const params = prefixParts.slice(launcherEnd).join(' ')
  xms.value = readMemoryFlag(params, 'Xms')
  xmx.value = readMemoryFlag(params, 'Xmx')
  extraJvmArgs.value = removeMemoryFlag(removeMemoryFlag(params, 'Xms'), 'Xmx')
  applicationArgs.value = (match[3] ?? '').trim()
  jarUsesAbsolutePath.value = unquoteShellArg(match[2] ?? '').includes('/')
}

function buildStructuredCommand(): string {
  const jar = jarUsesAbsolutePath.value ? remoteJoin(dir.value, selected.value) : selected.value
  return [
    javaExecutable.value.trim() || 'java',
    xms.value.trim() ? `-Xms${xms.value.trim()}` : '',
    xmx.value.trim() ? `-Xmx${xmx.value.trim()}` : '',
    extraJvmArgs.value.trim(),
    '-jar',
    shellArg(jar),
    applicationArgs.value.trim(),
  ]
    .filter(Boolean)
    .join(' ')
}

function updateStructuredCommand() {
  commandTouched.value = true
  command.value = buildStructuredCommand()
}

function onAdvancedCommandInput() {
  commandTouched.value = true
  parseStructuredCommand(command.value)
}

function autoLogPath(jar: string): string {
  const current = primaryProcess.value?.logPath ?? probe.value?.logPath ?? ''
  // A running process knows its own stdout; only guess when nothing runs.
  if (current && pids.value.length) return current
  return remoteJoin(dir.value, `${jar.replace(/\.jar$/i, '')}.log`)
}

function stopLogPolling() {
  if (logTimer) clearTimeout(logTimer)
  logTimer = undefined
}

function scheduleLogPoll() {
  stopLogPolling()
  if (disposed || !logOpen.value) return
  logTimer = setTimeout(() => void pollLog(), busy.value ? 500 : 1000)
}

async function scrollLogToBottom() {
  if (!logFollowing.value) return
  await nextTick()
  const viewport = logViewport.value
  if (viewport) viewport.scrollTop = viewport.scrollHeight
}

function appendLog(content: string, truncated: boolean) {
  let next = liveLog.value
  if (truncated) {
    next += next ? '\n……输出过快，已跳过部分日志……\n' : '……日志较大，仅显示最新内容……\n'
  }
  next += content
  if (next.length > maxLogDisplay) {
    let retained = next.slice(-maxLogDisplay)
    const firstLine = retained.indexOf('\n')
    if (firstLine >= 0) retained = retained.slice(firstLine + 1)
    next = `……较早日志已从显示区清理……\n${retained}`
  }
  liveLog.value = next
  void scrollLogToBottom()
}

async function pollLog() {
  if (logFetching.value || !logOpen.value || !logPath.value.trim()) {
    scheduleLogPoll()
    return
  }
  const requestedPath = logPath.value.trim()
  const generation = logGeneration
  logFetching.value = true
  try {
    const chunk = await TailRemoteLog(props.sessionId, requestedPath, logOffset.value, logChunkSize)
    if (disposed || generation !== logGeneration || requestedPath !== logPath.value.trim()) return
    if (chunk.reset) liveLog.value = ''
    appendLog(chunk.content || '', chunk.truncated)
    logOffset.value = chunk.nextOffset
    logSize.value = chunk.size
    logReadError.value = ''
  } catch (e) {
    if (disposed || generation !== logGeneration || requestedPath !== logPath.value.trim()) return
    const message = errorText(e)
    logReadError.value = busy.value && /不存在|not exist|no such file/i.test(message)
      ? '正在等待日志文件创建…'
      : message
  } finally {
    logFetching.value = false
    scheduleLogPoll()
  }
}

function resetLogStream(clear = true) {
  stopLogPolling()
  logGeneration += 1
  logOffset.value = -1
  logSize.value = 0
  logReadError.value = ''
  if (clear) liveLog.value = ''
  if (logOpen.value) void pollLog()
}

function toggleLogPanel() {
  logOpen.value = !logOpen.value
  if (logOpen.value) resetLogStream()
  else {
    logExpanded.value = false
    stopLogPolling()
  }
}

function reloadLog() {
  resetLogStream()
}

function clearLogDisplay() {
  liveLog.value = ''
}

function toggleLogFollowing() {
  logFollowing.value = !logFollowing.value
  if (logFollowing.value) void scrollLogToBottom()
}

function onLogScroll() {
  const viewport = logViewport.value
  if (!viewport) return
  logFollowing.value = viewport.scrollHeight - viewport.scrollTop - viewport.clientHeight < 24
}

function onLogPathInput() {
  logTouched.value = true
  if (logOpen.value) resetLogStream()
}

function syncAuto() {
  if (!commandTouched.value) {
    command.value = commandFor(selected.value)
    parseStructuredCommand(command.value)
  } else {
    command.value = replaceJarArgument(command.value, selected.value)
    parseStructuredCommand(command.value)
  }
  if (!logTouched.value) {
    const nextLogPath = autoLogPath(selected.value)
    if (nextLogPath !== logPath.value) {
      logPath.value = nextLogPath
      if (logOpen.value) resetLogStream()
    }
  }
}

function pick(jar: string) {
  selected.value = jar
  syncAuto()
}

async function load(target?: string) {
  stopLogPolling()
  logOpen.value = false
  liveLog.value = ''
  logOffset.value = -1
  phase.value = 'loading'
  error.value = ''
  result.value = null
  try {
    let base = (target ?? dir.value).trim()
    if (!base) base = ((await SessionCwd(props.sessionId)) || '').trim()
    if (!base) throw new Error('无法确定终端当前目录，请先在终端里 cd 到项目目录')
    const next = await ProbeJar(props.sessionId, base)
    probe.value = next
    dir.value = next.dir || base
    runningName.value = basename(next.processes?.[0]?.jarPath ?? next.runningJar ?? '')

    const fresh = next.jars.find((jar) => jar.name !== runningName.value)
    const initial = next.jars.find((jar) => jar.name === props.initialJar)
    selected.value = (initial ?? fresh ?? next.jars[0])?.name ?? ''
    commandTouched.value = false
    logTouched.value = false
    syncAuto()
    phase.value = 'ready'
  } catch (e) {
    error.value = errorText(e)
    phase.value = 'ready'
  }
}

async function refreshRuntimeState(): Promise<model.JarProbe> {
  const next = await ProbeJar(props.sessionId, dir.value)
  probe.value = next
  dir.value = next.dir || dir.value
  runningName.value = basename(next.processes?.[0]?.jarPath ?? next.runningJar ?? '')
  return next
}

function newlyStartedProcess(next: model.JarProbe, previous: model.JarProcess[]): model.JarProcess | undefined {
  const old = new Set(previous.map((proc) => `${proc.pid}:${proc.startTime}`))
  return next.processes.find(
    (proc) => basename(proc.jarPath) === selected.value && !old.has(`${proc.pid}:${proc.startTime}`),
  )
}

async function deploy() {
  if (!canDeploy.value) return
  const previousProcesses = [...processes.value]
  confirmRestart.value = false
  configOpen.value = false
  phase.value = 'deploying'
  error.value = ''
  result.value = null
  logOpen.value = true
  logFollowing.value = true
  resetLogStream()
  try {
    const res = await DeployJar(
      new model.DeployRequest({
        sessionID: props.sessionId,
        dir: dir.value,
        jar: selected.value,
        jarPath: selectedJar.value?.path ?? remoteJoin(dir.value, selected.value),
        processes: processes.value,
        pids: pids.value,
        command: command.value,
        logPath: logPath.value,
      }),
    )
    try {
      const next = await refreshRuntimeState()
      const started = newlyStartedProcess(next, previousProcesses)
      // 部署脚本结束和进程进入 /proc 之间仍可能有极短竞态；界面再按真实进程兜底。
      if (!res.ok && started) {
        res.ok = true
        res.pending = false
        res.pid = started.pid
        res.message = previousProcesses.length
          ? '已停止旧进程，新 Java 进程已启动'
          : 'Java 进程已启动，请继续观察启动日志'
      }
    } catch {
      // 部署结果仍可展示；用户可以通过刷新再次读取运行状态。
    }
    result.value = res
    phase.value = 'done'
    await pollLog()
  } catch (e) {
    error.value = errorText(e)
    phase.value = 'ready'
    await pollLog()
  }
}

function requestDeploy() {
  if (!canDeploy.value) return
  if (processes.value.length > 0) {
    confirmRestart.value = true
    return
  }
  void deploy()
}

onMounted(() => void load())
onBeforeUnmount(() => {
  disposed = true
  stopLogPolling()
})
</script>

<template>
  <div class="deploy-backdrop">
    <section class="deploy-dialog" role="dialog" aria-modal="true" aria-labelledby="deploy-title">
      <header class="deploy-head">
        <span class="deploy-icon" aria-hidden="true"><Package :size="19" /></span>
        <div class="deploy-heading">
          <h2 id="deploy-title">部署 Jar</h2>
          <p>{{ host || '当前会话' }} · {{ dir || '读取中…' }}</p>
        </div>
        <button class="deploy-close" title="关闭" aria-label="关闭" :disabled="busy" @click="emit('close')">✕</button>
      </header>

      <div class="deploy-body">
        <div v-if="phase === 'loading'" class="deploy-loading">
          <LoaderCircle :size="18" class="spin" />
          <span>正在读取目录与进程…</span>
        </div>

        <template v-else>
          <div class="deploy-dir">
            <label for="deploy-dir">项目目录</label>
            <input id="deploy-dir" v-model="dir" :disabled="busy" spellcheck="false" @keydown.enter.prevent="load()" />
            <button class="btn ghost sm" :disabled="busy" title="重新读取" @click="load()">
              <RefreshCw :size="13" /> 刷新
            </button>
          </div>

          <p v-if="error" class="deploy-error" role="alert">{{ error }}</p>

          <div v-if="!jars.length && !error" class="deploy-empty">
            该目录下没有 .jar 文件。先在终端里 <code>cd</code> 到项目目录，或直接把包上传到这里。
          </div>

          <template v-else-if="jars.length">
            <div class="deploy-section-title">选择要部署的包</div>
            <div class="deploy-jars" role="radiogroup" aria-label="选择要部署的包">
              <button
                v-for="jar in jars"
                :key="jar.name"
                type="button"
                role="radio"
                :aria-checked="selected === jar.name"
                :class="['deploy-jar', { on: selected === jar.name }]"
                :disabled="busy"
                @click="pick(jar.name)"
              >
                <span class="deploy-radio" aria-hidden="true"></span>
                <span class="deploy-jar-name" :title="jar.path">{{ jar.name }}</span>
                <span v-if="jar.name === runningName" class="deploy-tag running">运行中</span>
                <span class="deploy-jar-meta">{{ formatSize(jar.size) }}</span>
                <span class="deploy-jar-time">{{ formatTime(jar.modTime) }}</span>
              </button>
            </div>

            <div class="deploy-section-title">运行中的进程</div>
            <div v-if="processes.length" class="deploy-processes">
              <div v-for="proc in processes" :key="`${proc.pid}:${proc.startTime}`" class="deploy-proc">
                <div class="deploy-proc-line">
                  <span class="deploy-dot on" aria-hidden="true"></span>
                  <strong>PID {{ proc.pid }}</strong>
                  <span class="deploy-proc-meta">已运行 {{ uptimeText(proc.uptimeSec) }}</span>
                  <span v-if="proc.service" class="deploy-tag managed">{{ proc.service }}</span>
                </div>
                <code class="deploy-cmdline">{{ proc.cmdline || '—' }}</code>
                <p class="deploy-hint" :title="proc.jarPath">运行包：{{ proc.jarPath }}</p>
                <p v-if="proc.service" class="deploy-warn">
                  <AlertTriangle :size="13" />
                  该进程由 systemd 托管。为避免旧版本被自动拉起，本功能会阻止直接部署。
                </p>
              </div>
            </div>
            <div v-else class="deploy-proc">
              <div class="deploy-proc-line">
                <span class="deploy-dot" aria-hidden="true"></span>
                <strong>没有正在运行的 java 进程</strong>
              </div>
              <p class="deploy-hint">将直接启动选中的包。</p>
            </div>
            <p v-if="otherPids.length" class="deploy-hint">
              这台机器上另有 {{ otherPids.length }} 个 java 进程（PID {{ otherPids.join(', ') }}）不属于本目录，不会被停止。
            </p>

            <section class="deploy-config">
              <button
                type="button"
                class="deploy-config-toggle"
                :aria-expanded="configOpen"
                @click="configOpen = !configOpen"
              >
                <span class="deploy-config-heading">
                  <strong>启动配置</strong>
                  <small>{{ configSummary }}</small>
                </span>
                <ChevronUp v-if="configOpen" :size="15" />
                <ChevronDown v-else :size="15" />
              </button>

              <div v-if="configOpen" class="deploy-config-body">
            <div class="deploy-section-title">启动参数</div>
            <div class="deploy-memory-grid">
              <label class="deploy-memory-field" for="deploy-xms">
                <span>初始堆内存 <code>-Xms</code></span>
                <input
                  id="deploy-xms"
                  v-model="xms"
                  :disabled="busy"
                  inputmode="text"
                  list="deploy-memory-options"
                  spellcheck="false"
                  placeholder="如 512m"
                  @input="updateStructuredCommand"
                />
              </label>
              <label class="deploy-memory-field" for="deploy-xmx">
                <span>最大堆内存 <code>-Xmx</code></span>
                <input
                  id="deploy-xmx"
                  v-model="xmx"
                  :disabled="busy"
                  inputmode="text"
                  list="deploy-memory-options"
                  spellcheck="false"
                  placeholder="如 2g"
                  @input="updateStructuredCommand"
                />
              </label>
            </div>
            <datalist id="deploy-memory-options">
              <option value="256m"></option>
              <option value="512m"></option>
              <option value="1g"></option>
              <option value="2g"></option>
              <option value="4g"></option>
              <option value="8g"></option>
            </datalist>
            <p v-if="parameterError" class="deploy-error" role="alert">{{ parameterError }}</p>

            <div class="deploy-field">
              <label for="deploy-jvm-args">其他 JVM 参数</label>
              <input
                id="deploy-jvm-args"
                v-model="extraJvmArgs"
                :disabled="busy"
                spellcheck="false"
                placeholder="-XX:+UseG1GC -Dfile.encoding=UTF-8"
                @input="updateStructuredCommand"
              />
            </div>

            <div class="deploy-field">
              <label for="deploy-app-args">应用参数</label>
              <input
                id="deploy-app-args"
                v-model="applicationArgs"
                :disabled="busy"
                spellcheck="false"
                placeholder="--spring.profiles.active=prod --server.port=8080"
                @input="updateStructuredCommand"
              />
            </div>

            <div class="deploy-command-field">
              <div class="deploy-command-head">
                <label for="deploy-command">最终启动命令</label>
                <button
                  type="button"
                  class="deploy-command-toggle"
                  :disabled="busy"
                  :aria-expanded="advancedCommandOpen"
                  @click="advancedCommandOpen = !advancedCommandOpen"
                >
                  <ChevronUp v-if="advancedCommandOpen" :size="13" />
                  <ChevronDown v-else :size="13" />
                  {{ advancedCommandOpen ? '收起编辑' : '高级编辑' }}
                </button>
              </div>
              <input
                v-if="advancedCommandOpen"
                id="deploy-command"
                v-model="command"
                :disabled="busy"
                spellcheck="false"
                @input="onAdvancedCommandInput"
              />
              <code v-else class="deploy-command-preview">{{ command || '—' }}</code>
              <p v-if="!commandHasJar" class="deploy-error" role="alert">启动命令必须包含 <code>-jar</code> 和目标文件。</p>
              <p v-else-if="!commandJarMatchesSelected" class="deploy-error" role="alert">
                启动命令中的 Jar 必须是当前选择的 {{ selected }}。
              </p>
            </div>

            <div class="deploy-field">
              <div class="deploy-field-head">
                <label for="deploy-log">日志文件</label>
                <button
                  type="button"
                  class="deploy-command-toggle"
                  :aria-expanded="logOpen"
                  @click="toggleLogPanel"
                >
                  <ChevronUp v-if="logOpen" :size="13" />
                  <ChevronDown v-else :size="13" />
                  {{ logOpen ? '收起日志' : '查看日志' }}
                </button>
              </div>
              <input
                id="deploy-log"
                v-model="logPath"
                :disabled="busy"
                spellcheck="false"
                @input="onLogPathInput"
              />
            </div>
              </div>
            </section>

            <section
              v-if="logOpen"
              :class="['deploy-live-log', { expanded: logExpanded, wrapped: logWrap }]"
              aria-label="启动日志"
            >
              <header class="deploy-live-log-head">
                <div class="deploy-live-log-title">
                  <FileText :size="14" />
                  <strong>启动日志</strong>
                  <span v-if="busy" class="deploy-live-state"><i></i>实时读取</span>
                  <span v-else-if="logSize" class="deploy-log-size">{{ formatSize(logSize) }}</span>
                </div>
                <div class="deploy-live-log-actions">
                  <button
                    type="button"
                    :title="logWrap ? '关闭自动换行' : '开启自动换行'"
                    :aria-label="logWrap ? '关闭自动换行' : '开启自动换行'"
                    :class="{ active: logWrap }"
                    @click="logWrap = !logWrap"
                  >
                    <WrapText :size="13" />
                  </button>
                  <button
                    type="button"
                    :title="logFollowing ? '暂停自动滚动' : '继续自动滚动'"
                    :aria-label="logFollowing ? '暂停自动滚动' : '继续自动滚动'"
                    @click="toggleLogFollowing"
                  >
                    <Pause v-if="logFollowing" :size="13" />
                    <Play v-else :size="13" />
                  </button>
                  <button type="button" title="重新读取日志" aria-label="重新读取日志" @click="reloadLog">
                    <RefreshCw :size="13" :class="{ spin: logFetching }" />
                  </button>
                  <button type="button" title="清空显示" aria-label="清空显示" @click="clearLogDisplay">
                    <Trash2 :size="13" />
                  </button>
                  <button
                    type="button"
                    :title="logExpanded ? '退出全屏日志' : '全屏查看日志'"
                    :aria-label="logExpanded ? '退出全屏日志' : '全屏查看日志'"
                    @click="logExpanded = !logExpanded"
                  >
                    <Minimize2 v-if="logExpanded" :size="13" />
                    <Maximize2 v-else :size="13" />
                  </button>
                </div>
              </header>
              <div
                ref="logViewport"
                class="deploy-live-log-viewport"
                tabindex="0"
                @scroll="onLogScroll"
              >
                <pre v-if="liveLog">{{ liveLog }}</pre>
                <div v-else class="deploy-live-log-empty">
                  <LoaderCircle v-if="busy || logFetching" :size="15" class="spin" />
                  <FileText v-else :size="15" />
                  <span>{{ logReadError || (busy ? '正在等待服务输出…' : '日志暂无内容') }}</span>
                </div>
              </div>
              <footer class="deploy-live-log-foot">
                <span :title="logPath">{{ logPath }}</span>
                <span v-if="logReadError && liveLog" class="deploy-log-read-error">{{ logReadError }}</span>
                <span v-if="!logFollowing">已暂停自动滚动</span>
              </footer>
            </section>

            <div v-if="pids.length && phase === 'ready' && !result" class="deploy-notice warn">
              <AlertTriangle :size="14" />
              <span>继续将先向 {{ pids.length }} 个进程发送 SIGTERM，等待最多 20 秒后强制结束，再启动新进程。</span>
            </div>

            <div v-if="busy" class="deploy-notice working" role="status" aria-live="polite">
              <LoaderCircle :size="14" class="spin" />
              <span>正在重新校验进程、停止旧实例并检查新服务，请勿关闭窗口…</span>
            </div>

            <div v-if="result" :class="['deploy-notice', result.ok ? 'ok' : result.pending ? 'working' : 'bad']">
              <CheckCircle2 v-if="result.ok" :size="14" />
              <LoaderCircle v-else-if="result.pending" :size="14" class="spin" />
              <XCircle v-else :size="14" />
              <span>{{ result.message }}</span>
            </div>

            <div v-if="result?.ok || result?.pending" class="deploy-result-meta">
              <span v-if="result.pid">{{ result.pending ? '启动进程' : '新进程' }} PID：<strong>{{ result.pid }}</strong></span>
              <span>日志：<code>{{ result.logPath || logPath }}</code></span>
            </div>

            <details v-if="result?.log" class="deploy-diagnostics">
              <summary>部署诊断</summary>
              <pre>{{ result.log }}</pre>
            </details>
          </template>
        </template>
      </div>

      <footer class="deploy-foot">
        <button class="btn ghost" :disabled="busy" @click="emit('close')">
          {{ phase === 'done' ? '关闭' : '取消' }}
        </button>
        <span class="deploy-spacer"></span>
        <span v-if="phase !== 'done' && managedService" class="deploy-foot-hint">
          请使用 systemctl 部署 {{ managedService }}
        </span>
        <button
          v-if="phase !== 'done' && !managedService"
          class="btn primary"
          :class="{ danger: pids.length > 0 }"
          :disabled="!canDeploy"
          @click="requestDeploy"
        >
          <LoaderCircle v-if="busy" :size="14" class="spin" />
          <Rocket v-else :size="14" />
          {{ busy ? '部署中…' : pids.length ? '重启并部署' : '启动服务' }}
        </button>
      </footer>
    </section>

    <div v-if="confirmRestart" class="deploy-confirm-layer">
      <section class="deploy-confirm" role="alertdialog" aria-modal="true" aria-labelledby="deploy-confirm-title">
        <span class="deploy-confirm-icon"><AlertTriangle :size="20" /></span>
        <div class="deploy-confirm-content">
          <h3 id="deploy-confirm-title">确认重启服务</h3>
          <p>
            检测到 {{ processes.length }} 个运行实例。继续后将先停止
            <strong>PID {{ pids.join(', ') }}</strong>，再启动 <strong>{{ selected }}</strong>。
          </p>
          <p class="deploy-confirm-note">停止过程最多等待 20 秒，未正常退出的进程将被强制结束。</p>
          <div class="deploy-confirm-actions">
            <button class="btn ghost" @click="confirmRestart = false">取消</button>
            <button class="btn danger" @click="deploy">重启并部署</button>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.deploy-backdrop {
  position: fixed;
  inset: 0;
  z-index: 115;
  display: grid;
  place-items: center;
  padding: 24px;
  background: var(--modal-overlay);
}

.deploy-dialog {
  width: min(640px, calc(100vw - 48px));
  max-height: calc(100vh - 48px);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  color: var(--text);
  background: var(--panel);
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-popover);
}

.deploy-head {
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 14px 16px;
  border-bottom: 1px solid var(--border);
}

.deploy-icon {
  width: 34px;
  height: 34px;
  flex: 0 0 34px;
  display: grid;
  place-items: center;
  color: var(--accent);
  background: var(--accent-soft);
  border-radius: var(--radius-md);
}

.deploy-heading {
  min-width: 0;
  flex: 1;
}

.deploy-heading h2 {
  margin: 0;
  font-size: 14px;
  font-weight: 650;
}

.deploy-heading p {
  margin: 3px 0 0;
  overflow: hidden;
  color: var(--muted);
  font-size: 11.5px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.deploy-close {
  width: 28px;
  height: 28px;
  color: var(--muted);
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  cursor: pointer;
}

.deploy-close:hover:not(:disabled) {
  color: var(--text);
  background: var(--surface-hover);
  border-color: var(--border);
}

.deploy-body {
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 11px;
  padding: 14px 16px;
  overflow-y: auto;
}

.deploy-loading {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 22px 4px;
  color: var(--muted);
  font-size: 12.5px;
}

.deploy-dir {
  display: grid;
  grid-template-columns: auto 1fr auto;
  align-items: center;
  gap: 8px;
}

.deploy-dir label {
  color: var(--muted-strong);
  font-size: 11.5px;
}

.deploy-dir input,
.deploy-field input,
.deploy-memory-field input,
.deploy-command-field input {
  width: 100%;
  height: 32px;
  box-sizing: border-box;
  padding: 0 9px;
  color: var(--text);
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  outline: none;
  font: 12px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}

.deploy-dir input:focus,
.deploy-field input:focus,
.deploy-memory-field input:focus,
.deploy-command-field input:focus {
  border-color: var(--accent);
  box-shadow: 0 0 0 3px var(--accent-soft);
}

.deploy-section-title {
  margin-top: 2px;
  color: var(--muted-strong);
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.04em;
  text-transform: uppercase;
}

.deploy-config {
  min-width: 0;
  overflow: hidden;
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
}

.deploy-config-toggle {
  width: 100%;
  min-width: 0;
  height: 40px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 0 10px;
  color: var(--text);
  text-align: left;
  background: transparent;
  border: 0;
  cursor: pointer;
}

.deploy-config-toggle:hover {
  background: var(--surface-hover);
}

.deploy-config-heading {
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 9px;
}

.deploy-config-heading strong {
  flex: 0 0 auto;
  font-size: 12px;
}

.deploy-config-heading small {
  min-width: 0;
  overflow: hidden;
  color: var(--muted);
  font-size: 10.5px;
  font-weight: 400;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.deploy-config-body {
  display: grid;
  gap: 11px;
  padding: 11px;
  background: var(--panel);
  border-top: 1px solid var(--border);
}

.deploy-config-body .deploy-section-title {
  margin-top: 0;
}

.deploy-jars {
  max-height: 210px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  overflow-y: auto;
}

.deploy-jar {
  display: grid;
  grid-template-columns: 14px minmax(0, 1fr) auto auto;
  align-items: center;
  gap: 8px;
  padding: 7px 10px;
  color: var(--text);
  text-align: left;
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  cursor: pointer;
}

.deploy-jar:hover:not(:disabled) {
  border-color: var(--border-strong);
}

.deploy-jar.on {
  background: var(--accent-soft);
  border-color: var(--accent);
}

.deploy-radio {
  width: 11px;
  height: 11px;
  border: 1.5px solid var(--border-strong);
  border-radius: 50%;
}

.deploy-jar.on .deploy-radio {
  background: var(--accent);
  border-color: var(--accent);
  box-shadow: inset 0 0 0 2px var(--panel);
}

.deploy-jar-name {
  overflow: hidden;
  font: 12.5px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.deploy-tag.running {
  padding: 1px 6px;
  color: var(--ok);
  background: var(--success-bg);
  border: 1px solid var(--success-border);
  border-radius: 999px;
  font-size: 10.5px;
}

.deploy-jar-meta,
.deploy-jar-time {
  color: var(--muted);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.deploy-proc {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 9px 10px;
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
}

.deploy-processes {
  display: grid;
  gap: 7px;
}

.deploy-proc-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px;
  font-size: 12px;
}

.deploy-proc-meta {
  color: var(--muted);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
}

.deploy-dot {
  width: 7px;
  height: 7px;
  flex: 0 0 7px;
  background: var(--muted);
  border-radius: 50%;
}

.deploy-dot.on {
  background: var(--ok);
  box-shadow: 0 0 0 3px var(--success-bg);
}

.deploy-tag.managed {
  padding: 1px 6px;
  color: var(--warning-text);
  background: var(--warning-bg);
  border: 1px solid var(--warning-border);
  border-radius: 999px;
  font-size: 10.5px;
}

.deploy-cmdline {
  display: block;
  padding: 6px 8px;
  overflow-x: auto;
  color: var(--muted-strong);
  background: var(--input);
  border-radius: var(--radius-sm);
  font: 11px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  white-space: pre;
}

.deploy-field {
  display: grid;
  gap: 5px;
}

.deploy-field label,
.deploy-field-head label {
  color: var(--muted-strong);
  font-size: 11.5px;
}

.deploy-field-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.deploy-memory-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 9px;
}

.deploy-memory-field {
  min-width: 0;
  display: grid;
  gap: 5px;
  color: var(--muted-strong);
  font-size: 11.5px;
}

.deploy-memory-field span {
  display: flex;
  align-items: center;
  gap: 5px;
}

.deploy-memory-field code,
.deploy-command-field code,
.deploy-error code {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}

.deploy-command-field {
  min-width: 0;
  display: grid;
  gap: 5px;
}

.deploy-command-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.deploy-command-head label {
  color: var(--muted-strong);
  font-size: 11.5px;
}

.deploy-command-toggle {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 5px;
  color: var(--muted);
  background: transparent;
  border: 0;
  border-radius: var(--radius-sm);
  font-size: 11px;
  cursor: pointer;
}

.deploy-command-toggle:hover:not(:disabled) {
  color: var(--text);
  background: var(--surface-hover);
}

.deploy-command-preview {
  min-height: 34px;
  box-sizing: border-box;
  display: block;
  padding: 8px 9px;
  overflow-x: auto;
  color: var(--muted-strong);
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  font: 11.5px/1.45 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  white-space: nowrap;
}

.deploy-hint {
  margin: 0;
  color: var(--muted);
  font-size: 11px;
  line-height: 1.45;
}

.deploy-warn {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin: 0;
  padding: 7px 8px;
  color: var(--warning-text);
  background: var(--warning-bg);
  border: 1px solid var(--warning-border);
  border-radius: var(--radius-sm);
  font-size: 11px;
  line-height: 1.5;
}

.deploy-notice {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  padding: 8px 9px;
  border-radius: var(--radius-md);
  font-size: 11.5px;
  line-height: 1.5;
}

.deploy-notice.warn {
  color: var(--warning-text);
  background: var(--warning-bg);
  border: 1px solid var(--warning-border);
}

.deploy-notice.ok {
  color: var(--success-text);
  background: var(--success-bg);
  border: 1px solid var(--success-border);
}

.deploy-notice.bad {
  color: var(--danger-text);
  background: var(--danger-bg);
  border: 1px solid var(--danger-border);
}

.deploy-notice.working {
  color: var(--accent);
  background: var(--accent-soft);
  border: 1px solid color-mix(in srgb, var(--accent) 45%, var(--border));
}

.deploy-result-meta {
  display: grid;
  gap: 5px;
  color: var(--muted-strong);
  font-size: 11.5px;
}

.deploy-result-meta code {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}

.deploy-live-log {
  min-width: 0;
  overflow: hidden;
  background: #10151e;
  border: 1px solid color-mix(in srgb, var(--border-strong) 75%, #10151e);
  border-radius: var(--radius-md);
}

.deploy-live-log-head,
.deploy-live-log-foot {
  min-width: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  color: #9eabbc;
  background: #171d27;
}

.deploy-live-log-head {
  height: 34px;
  padding: 0 8px 0 10px;
  border-bottom: 1px solid #29313e;
}

.deploy-live-log-title,
.deploy-live-log-actions {
  display: flex;
  align-items: center;
}

.deploy-live-log-title {
  min-width: 0;
  gap: 6px;
}

.deploy-live-log-title strong {
  color: #e8edf5;
  font-size: 11.5px;
  font-weight: 600;
}

.deploy-live-state,
.deploy-log-size {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  margin-left: 3px;
  font-size: 10.5px;
  font-variant-numeric: tabular-nums;
}

.deploy-live-state i {
  width: 6px;
  height: 6px;
  background: #44d17c;
  border-radius: 50%;
  box-shadow: 0 0 0 3px rgb(68 209 124 / 14%);
}

.deploy-live-log-actions {
  flex: 0 0 auto;
  gap: 2px;
}

.deploy-live-log-actions button {
  width: 26px;
  height: 26px;
  display: grid;
  place-items: center;
  padding: 0;
  color: #9eabbc;
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  cursor: pointer;
}

.deploy-live-log-actions button:hover {
  color: #f4f7fb;
  background: #222a36;
  border-color: #354052;
}

.deploy-live-log-actions button.active {
  color: #c9dcff;
  background: #23324a;
  border-color: #354d70;
}

.deploy-live-log-viewport {
  width: 100%;
  height: clamp(220px, 32vh, 340px);
  box-sizing: border-box;
  overflow: auto;
  outline: none;
  color: #cad2df;
  background: #10151e;
  scrollbar-color: #3d4858 transparent;
}

.deploy-live-log-viewport:focus-visible {
  box-shadow: inset 0 0 0 1px var(--accent);
}

.deploy-live-log-viewport pre {
  min-width: 100%;
  width: max-content;
  box-sizing: border-box;
  margin: 0;
  padding: 10px 12px;
  font: 11px/1.55 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  white-space: pre;
}

.deploy-live-log.wrapped .deploy-live-log-viewport pre {
  width: 100%;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.deploy-live-log.expanded {
  position: fixed;
  inset: 24px;
  z-index: 5;
  display: flex;
  flex-direction: column;
  border-color: #3b4759;
  box-shadow: var(--shadow-popover);
}

.deploy-live-log.expanded .deploy-live-log-viewport {
  min-height: 0;
  height: auto;
  flex: 1;
}

.deploy-live-log-empty {
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  color: #748195;
  font-size: 11.5px;
}

.deploy-live-log-foot {
  height: 28px;
  padding: 0 10px;
  border-top: 1px solid #29313e;
  font-size: 10px;
}

.deploy-live-log-foot span {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.deploy-live-log-foot span:first-child {
  flex: 1;
}

.deploy-log-read-error {
  max-width: 46%;
  color: #ff9c9c;
}

.deploy-diagnostics {
  color: var(--muted-strong);
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  font-size: 11px;
}

.deploy-diagnostics summary {
  padding: 7px 9px;
  cursor: pointer;
  user-select: none;
}

.deploy-diagnostics pre {
  max-height: 150px;
  margin: 0;
  padding: 8px 9px;
  overflow: auto;
  border-top: 1px solid var(--border);
  font: 11px/1.5 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  white-space: pre-wrap;
}

.deploy-empty {
  padding: 16px 12px;
  color: var(--muted);
  background: var(--panel-2);
  border: 1px dashed var(--border-strong);
  border-radius: var(--radius-md);
  font-size: 12px;
  line-height: 1.6;
}

.deploy-empty code {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}

.deploy-error {
  margin: 0;
  color: var(--danger);
  font-size: 11.5px;
}

.deploy-foot {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 16px;
  background: var(--panel-2);
  border-top: 1px solid var(--border);
}

.deploy-spacer {
  flex: 1;
}

.deploy-foot-hint {
  max-width: 260px;
  overflow: hidden;
  color: var(--warning-text);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.deploy-confirm-layer {
  position: absolute;
  inset: 0;
  z-index: 2;
  display: grid;
  place-items: center;
  padding: 24px;
  background: var(--modal-overlay);
}

.deploy-confirm {
  width: min(430px, calc(100vw - 48px));
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 17px;
  color: var(--text);
  background: var(--panel);
  border: 1px solid var(--warning-border);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-popover);
}

.deploy-confirm-icon {
  width: 36px;
  height: 36px;
  flex: 0 0 36px;
  display: grid;
  place-items: center;
  color: var(--warning-text);
  background: var(--warning-bg);
  border-radius: var(--radius-md);
}

.deploy-confirm-content {
  min-width: 0;
  flex: 1;
}

.deploy-confirm h3 {
  margin: 0 0 7px;
  font-size: 14px;
}

.deploy-confirm p {
  margin: 0;
  font-size: 12px;
  line-height: 1.65;
}

.deploy-confirm-note {
  margin-top: 6px !important;
  color: var(--muted);
}

.deploy-confirm-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 15px;
}

.spin {
  animation: deploy-spin 0.9s linear infinite;
}

@keyframes deploy-spin {
  to {
    transform: rotate(360deg);
  }
}

@media (max-width: 560px) {
  .deploy-backdrop {
    padding: 12px;
  }

  .deploy-dialog {
    width: calc(100vw - 24px);
  }

  .deploy-memory-grid {
    grid-template-columns: 1fr;
  }

  .deploy-jar {
    grid-template-columns: 14px minmax(0, 1fr) auto;
  }

  .deploy-jar-time {
    display: none;
  }

  .deploy-live-log.expanded {
    inset: 10px;
  }
}
</style>
