<script lang="ts" setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { Monitor, Moon, Sun, Terminal, MousePointer2, FolderSync, Highlighter, Settings2, X, ShieldCheck } from 'lucide-vue-next'
import WorkbenchHeading from './WorkbenchHeading.vue'
import { model } from '../../wailsjs/go/models'
import { PickLocalDir, SaveSettings, Settings } from '../../wailsjs/go/main/App'
import { errorText } from '../lib/api'
import { useDropletIndicator } from '../lib/motion'

const emit = defineEmits<{ (e: 'close'): void; (e: 'saved', settings: model.Settings): void }>()

type TabKey = 'appearance' | 'terminal' | 'interaction' | 'transfer' | 'highlight'
type ThemeMode = 'system' | 'light' | 'dark'

const TABS: Array<{ key: TabKey; label: string; description: string; icon: typeof Monitor }> = [
  { key: 'appearance', label: '样式', description: '主题与界面', icon: Monitor },
  { key: 'terminal', label: '终端', description: '字体与输入', icon: Terminal },
  { key: 'interaction', label: '交互', description: '操作与确认', icon: MousePointer2 },
  { key: 'transfer', label: '传输与日志', description: '目录与连接默认值', icon: FolderSync },
  { key: 'highlight', label: '高亮规则', description: '终端文本识别', icon: Highlighter },
]

const THEME_OPTIONS: Array<{ value: ThemeMode; label: string; description: string; icon: typeof Monitor }> = [
  { value: 'system', label: '跟随系统', description: '自动匹配 macOS 外观', icon: Monitor },
  { value: 'light', label: '浅色', description: '始终使用浅色界面', icon: Sun },
  { value: 'dark', label: '深色', description: '始终使用深色界面', icon: Moon },
]

const UI_FONT_OPTIONS = [
  {
    value: "-apple-system, BlinkMacSystemFont, 'SF Pro Text', 'PingFang SC', 'Hiragino Sans GB', 'Helvetica Neue', sans-serif",
    label: '系统默认（Apple 推荐）',
  },
  {
    value: "'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', sans-serif",
    label: '苹方 / 中文无衬线',
  },
  {
    value: '"Noto Sans SC", "Source Han Sans SC", -apple-system, BlinkMacSystemFont, "PingFang SC", sans-serif',
    label: '思源无衬线',
  },
  {
    value: "'SF Mono', Menlo, Monaco, 'Courier New', monospace",
    label: '等宽界面',
  },
]

const LEGACY_FONT_ALIASES: Record<string, string> = {
  '"Noto Sans SC", "Source Han Sans SC", sans-serif': UI_FONT_OPTIONS[0].value,
  "-apple-system, BlinkMacSystemFont, 'Helvetica Neue', 'PingFang SC', 'Microsoft YaHei', sans-serif": UI_FONT_OPTIONS[0].value,
  "'PingFang SC', 'Microsoft YaHei', 'Noto Sans CJK SC', sans-serif": UI_FONT_OPTIONS[1].value,
  "Menlo, Monaco, 'SFMono-Regular', 'Courier New', monospace": UI_FONT_OPTIONS[3].value,
}

const CURSOR_STYLES: Array<{ value: string; label: string }> = [
  { value: 'block', label: '方块 block' },
  { value: 'bar', label: '竖线 bar' },
  { value: 'underline', label: '下划线 underline' },
]

const CHARSETS: Array<{ value: string; label: string }> = [
  { value: 'auto', label: '自动（跟随服务器）' },
  { value: 'UTF-8', label: 'UTF-8' },
  { value: 'GB18030', label: 'GB18030（中文）' },
  { value: 'GBK', label: 'GBK' },
  { value: 'BIG5', label: 'BIG5（繁体）' },
  { value: 'ISO-8859-1', label: 'ISO-8859-1' },
]

const tab = ref<TabKey>('appearance')
const settingsNavTrackRef = ref<HTMLElement | null>(null)
const { indicatorStyle: settingsNavIndicatorStyle, flowing: settingsNavFlowing } = useDropletIndicator(
  settingsNavTrackRef,
  () => tab.value,
  '.studio-nav-button.active',
  'both',
)
const loading = ref(true)
const saving = ref(false)
const error = ref('')
const logDirPicking = ref(false)
const sftpDirPicking = ref(false)
const themeTrackRef = ref<HTMLElement | null>(null)

const form = reactive<model.Settings>(
  new model.Settings({
    theme: 'system',
    uiFontFamily: UI_FONT_OPTIONS[0].value,
    enableAnimations: true,
    showRemoteStats: true,
  }),
)
const { indicatorStyle: themeDropletStyle, flowing: themeFlowing } = useDropletIndicator(
  themeTrackRef,
  () => form.theme,
)

/** Local editable copy of the highlight rules so cancel really discards. */
const rules = ref<model.HighlightRule[]>([])

const fontPreviewStyle = computed(() => ({
  fontFamily: form.fontFamily || 'Menlo, Monaco, monospace',
  fontSize: `${Math.min(Math.max(Number(form.fontSize) || 13, 8), 32)}px`,
  lineHeight: String(Number(form.lineHeight) || 1.25),
}))

const enabledRuleCount = computed(() => rules.value.filter((r) => r.enabled).length)

function newRuleId(): string {
  const bytes = new Uint8Array(8)
  crypto.getRandomValues(bytes)
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
}

function applySettings(src: model.Settings) {
  form.theme = src.theme === 'light' || src.theme === 'dark' ? src.theme : 'system'
  const rawUiFont = src.uiFontFamily || ''
  form.uiFontFamily = LEGACY_FONT_ALIASES[rawUiFont] ?? (rawUiFont || UI_FONT_OPTIONS[0].value)
  form.enableAnimations = src.enableAnimations !== false
  form.fontFamily = src.fontFamily || ''
  form.fontSize = Number(src.fontSize) || 13
  form.lineHeight = Number(src.lineHeight) || 1.25
  form.scrollback = Number(src.scrollback) || 10000
  form.cursorBlink = Boolean(src.cursorBlink)
  form.cursorStyle = src.cursorStyle || 'block'
  form.copyOnSelect = Boolean(src.copyOnSelect)
  form.showRemoteStats = src.showRemoteStats !== false
  form.confirmMultiLinePaste = Boolean(src.confirmMultiLinePaste)
  form.confirmCloseTab = Boolean(src.confirmCloseTab)
  form.logDir = src.logDir || ''
  form.sftpLocalDir = src.sftpLocalDir || ''
  form.heartbeat = Number(src.heartbeat) || 30
  form.timeout = Number(src.timeout) || 12
  form.terminalType = src.terminalType || 'xterm-256color'
  const rawCharset = (src.charset || 'auto').trim()
  const matchedCharset = CHARSETS.find((item) => item.value.toLowerCase() === rawCharset.toLowerCase())
  form.charset = matchedCharset ? matchedCharset.value : rawCharset
  form.sftpPanelWidth = Number(src.sftpPanelWidth) || 440
  form.categories = Array.isArray(src.categories) ? [...src.categories] : []

  const list = Array.isArray(src.highlightRules) ? src.highlightRules : []
  rules.value = list.map((r) => {
    const rule = new model.HighlightRule(r)
    if (!rule.id) rule.id = newRuleId()
    if (!rule.color) rule.color = '#e06c75'
    return rule
  })
  form.highlightRules = rules.value
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const loaded = await Settings()
    applySettings(loaded)
  } catch (e) {
    error.value = `读取设置失败：${errorText(e)}`
  } finally {
    loading.value = false
  }
}

onMounted(load)

async function pickDir(title: string, target: 'logDir' | 'sftpLocalDir') {
  error.value = ''
  const busy = target === 'logDir' ? logDirPicking : sftpDirPicking
  if (busy.value) return
  busy.value = true
  try {
    const dir = await PickLocalDir(title)
    if (dir) form[target] = dir
  } catch (e) {
    error.value = `选择目录失败：${errorText(e)}`
  } finally {
    busy.value = false
  }
}

function addRule() {
  rules.value = [
    ...rules.value,
    new model.HighlightRule({
      id: newRuleId(),
      pattern: '',
      color: '#e06c75',
      regex: false,
      caseSensitive: false,
      enabled: true,
    }),
  ]
}

function removeRule(index: number) {
  rules.value = rules.value.filter((_, i) => i !== index)
}

async function submit() {
  error.value = ''

  const cleaned = rules.value
    .filter((r) => r.pattern.trim() !== '')
    .map(
      (r) =>
        new model.HighlightRule({
          id: r.id || newRuleId(),
          pattern: r.pattern,
          color: r.color || '#e06c75',
          regex: r.regex,
          caseSensitive: r.caseSensitive,
          enabled: r.enabled,
        }),
    )

  const payload = new model.Settings({
    theme: form.theme || 'system',
    uiFontFamily: form.uiFontFamily || UI_FONT_OPTIONS[0].value,
    enableAnimations: form.enableAnimations,
    fontFamily: form.fontFamily || 'Menlo, Monaco, monospace',
    fontSize: Math.min(Math.max(Number(form.fontSize) || 13, 8), 32),
    lineHeight: Number(form.lineHeight) || 1.25,
    scrollback: Math.max(Number(form.scrollback) || 10000, 100),
    cursorBlink: form.cursorBlink,
    cursorStyle: form.cursorStyle || 'block',
    copyOnSelect: form.copyOnSelect,
    showRemoteStats: form.showRemoteStats,
    confirmMultiLinePaste: form.confirmMultiLinePaste,
    confirmCloseTab: form.confirmCloseTab,
    logDir: form.logDir,
    sftpLocalDir: form.sftpLocalDir,
    sftpPanelWidth: form.sftpPanelWidth,
    heartbeat: Math.max(Number(form.heartbeat) || 0, 0),
    timeout: Math.max(Number(form.timeout) || 0, 0),
    terminalType: form.terminalType || 'xterm-256color',
    charset: form.charset || 'auto',
    categories: form.categories,
    highlightRules: cleaned,
  })

  saving.value = true
  try {
    await SaveSettings(payload)
    emit('saved', payload)
  } catch (e) {
    error.value = `保存设置失败：${errorText(e)}`
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="modal-backdrop">
    <div class="modal studio-dialog settings-dialog" role="dialog" aria-modal="true" aria-label="设置">
      <header class="modal-head">
        <WorkbenchHeading title="设置" subtitle="让每一次连接，都符合你的工作习惯。" eyebrow="WORKSPACE PREFERENCES" :icon="Settings2" />
        <button class="mini icon-only" title="关闭" aria-label="关闭设置" @click="emit('close')"><X :size="18" /></button>
      </header>

      <aside class="studio-sidebar"><div class="studio-nav-label">偏好设置</div><nav ref="settingsNavTrackRef" class="tabs has-nav-indicator" :class="{ 'is-flowing': settingsNavFlowing }" aria-label="设置分类">
        <span class="studio-nav-indicator" :style="settingsNavIndicatorStyle" aria-hidden="true">
          <span class="studio-nav-lens"></span>
        </span>
        <button
          v-for="t in TABS"
          :key="t.key"
          class="tab studio-nav-button"
          :aria-current="tab === t.key ? 'page' : undefined"
          :class="{ active: tab === t.key }"
          @click="tab = t.key"
        >
          <component :is="t.icon" :size="17" /><span><strong>{{ t.label }}</strong><small>{{ t.description }}</small></span>
        </button>
      </nav><div class="studio-sidebar-note"><ShieldCheck :size="16" /><strong>本机偏好</strong><p>保存后应用到工作空间。关闭窗口可放弃本次修改。</p></div></aside>

      <div class="modal-body"><div class="studio-page-title"><span>{{ TABS.find(item => item.key === tab)?.description }}</span><small>个人工作空间</small></div>
        <Transition name="studio-panel" mode="out-in">
        <div :key="loading ? 'loading' : tab" class="settings-tab-stage">
        <p v-if="loading" class="empty">正在读取设置…</p>

        <template v-else-if="tab === 'appearance'">
          <div class="appearance-section">
            <div class="appearance-preview" :class="`preview-${form.theme}`" aria-label="外观示意图">
              <div class="appearance-preview-nav"><span></span><i></i><i></i><i></i></div>
              <div class="appearance-preview-main"><div class="appearance-preview-bar"></div><div class="appearance-preview-cards"><div><span></span><i></i><i></i><i></i></div><div><Terminal :size="24" /></div></div></div>
              <span class="appearance-preview-caption">{{ THEME_OPTIONS.find(option => option.value === form.theme)?.label }}外观</span>
            </div>
            <div class="section-heading">
              <strong>界面样式</strong>
              <span>调整后保存即可应用到当前窗口。</span>
            </div>

            <div class="style-settings">
              <div class="setting-row">
                <span class="setting-label">
                  <strong>主题</strong>
                  <small>{{ THEME_OPTIONS.find((option) => option.value === form.theme)?.description }}</small>
                </span>
                <div ref="themeTrackRef" class="theme-segmented droplet-track" :class="{ 'is-flowing': themeFlowing }" role="radiogroup" aria-label="界面主题">
                  <span class="droplet-indicator" :style="themeDropletStyle" aria-hidden="true">
                    <span class="droplet-lens"></span>
                  </span>
                  <button
                    v-for="option in THEME_OPTIONS"
                    :key="option.value"
                    :class="{ active: form.theme === option.value }"
                    type="button"
                    role="radio"
                    :title="option.description"
                    :aria-checked="form.theme === option.value"
                    @click="form.theme = option.value"
                  >
                    <component :is="option.icon" :size="14" />
                    <span>{{ option.label }}</span>
                  </button>
                </div>
              </div>

              <label class="setting-row">
                <span class="setting-label">
                  <strong>界面字体</strong>
                  <small>窗口、菜单与操作面板</small>
                </span>
                <select v-model="form.uiFontFamily" class="setting-control">
                  <option v-for="font in UI_FONT_OPTIONS" :key="font.value" :value="font.value">{{ font.label }}</option>
                </select>
              </label>

              <div class="setting-row">
                <span class="setting-label">
                  <strong>界面动画</strong>
                  <small>过渡、加载与状态反馈</small>
                </span>
                <label class="switch" title="启用界面动画">
                  <input v-model="form.enableAnimations" type="checkbox" aria-label="启用界面动画" />
                  <span aria-hidden="true"></span>
                </label>
              </div>

              <div class="setting-row">
                <span class="setting-label">
                  <strong>远程状态栏</strong>
                  <small>CPU、网络、内存与磁盘状态</small>
                </span>
                <label class="switch" title="显示远程状态栏">
                  <input v-model="form.showRemoteStats" type="checkbox" aria-label="显示远程状态栏" />
                  <span aria-hidden="true"></span>
                </label>
              </div>
            </div>
          </div>
        </template>

        <template v-else-if="tab === 'terminal'">
          <label class="field">
            <span>字体</span>
            <input v-model="form.fontFamily" placeholder="Menlo, Monaco, monospace" />
            <small class="hint">逗号分隔的字体族列表，按顺序回退。</small>
          </label>

          <div class="row">
            <label class="field">
              <span>字号（8–32）</span>
              <input v-model.number="form.fontSize" type="number" min="8" max="32" step="1" />
            </label>
            <label class="field">
              <span>行高</span>
              <input v-model.number="form.lineHeight" type="number" min="0.8" max="3" step="0.05" />
            </label>
            <label class="field">
              <span>回滚行数</span>
              <input v-model.number="form.scrollback" type="number" min="100" max="200000" step="100" />
            </label>
          </div>

          <div class="preview" :style="fontPreviewStyle">
            hexshell — 终端预览 $ echo "字体与行高"
          </div>

          <div class="row">
            <label class="field">
              <span>光标样式</span>
              <select v-model="form.cursorStyle">
                <option v-for="c in CURSOR_STYLES" :key="c.value" :value="c.value">{{ c.label }}</option>
              </select>
            </label>
            <label class="field check-field">
              <span>光标闪烁</span>
              <label class="check">
                <input v-model="form.cursorBlink" type="checkbox" />
                <span>启用闪烁</span>
              </label>
            </label>
          </div>

          <label class="check">
            <input v-model="form.copyOnSelect" type="checkbox" />
            <span>选中即复制</span>
          </label>

        </template>

        <template v-else-if="tab === 'interaction'">
          <label class="check">
            <input v-model="form.confirmMultiLinePaste" type="checkbox" />
            <span>粘贴多行内容前弹出确认</span>
          </label>
          <small class="hint">多行粘贴常常被远端 shell 立刻逐行执行，建议保持开启。</small>

          <label class="check">
            <input v-model="form.confirmCloseTab" type="checkbox" />
            <span>关闭标签前弹出确认</span>
          </label>
          <small class="hint">连接仍然存活时关闭标签会提示，避免误操作断开正在运行的命令。</small>
        </template>

        <template v-else-if="tab === 'transfer'">
          <label class="field">
            <span>日志目录</span>
            <div class="row">
              <input v-model="form.logDir" class="grow" placeholder="~/Documents/hexshell-logs" />
              <button class="btn" :disabled="logDirPicking" @click="pickDir('选择日志目录', 'logDir')">
                {{ logDirPicking ? '选择中…' : '选择…' }}
              </button>
            </div>
            <small class="hint">会话录制与终端日志写入该目录。</small>
          </label>

          <label class="field">
            <span>SFTP 本地目录</span>
            <div class="row">
              <input v-model="form.sftpLocalDir" class="grow" placeholder="~/Downloads" />
              <button
                class="btn"
                :disabled="sftpDirPicking"
                @click="pickDir('选择 SFTP 本地目录', 'sftpLocalDir')"
              >
                {{ sftpDirPicking ? '选择中…' : '选择…' }}
              </button>
            </div>
            <small class="hint">上传、下载的默认落地目录。</small>
          </label>

          <div class="row">
            <label class="field">
              <span>默认心跳（秒）</span>
              <input v-model.number="form.heartbeat" type="number" min="0" max="600" step="5" />
            </label>
            <label class="field">
              <span>默认连接超时（秒）</span>
              <input v-model.number="form.timeout" type="number" min="1" max="600" step="1" />
            </label>
          </div>

          <div class="row">
            <label class="field">
              <span>默认终端类型</span>
              <input v-model="form.terminalType" placeholder="xterm-256color" />
            </label>
            <label class="field">
              <span>默认编码</span>
              <select v-model="form.charset">
                <option v-for="c in CHARSETS" :key="c.value" :value="c.value">{{ c.label }}</option>
              </select>
            </label>
          </div>
        </template>

        <template v-else>
          <p class="hint block-hint">
            高亮规则用于给终端输出中的匹配文本上色，例如把 <code>ERROR</code> 标红、<code>WARN</code> 标黄。
            匹配文本默认按大小写不敏感的子串处理；勾选“正则”后按正则表达式解析（可选，语法错误的正则不会生效）。
          </p>

          <div class="rules-head">
            <span class="muted">共 {{ rules.length }} 条，启用 {{ enabledRuleCount }} 条</span>
            <button class="btn" @click="addRule">新增规则</button>
          </div>

          <p v-if="rules.length === 0" class="empty">
            当前使用内置高亮规则；新增自定义规则后将替代内置规则。
          </p>

          <div v-for="(rule, i) in rules" :key="rule.id || i" class="rule" :class="{ off: !rule.enabled }">
            <input v-model="rule.pattern" class="rule-pattern" placeholder="匹配文本，如 ERROR 或 ^WARN" />

            <input v-model="rule.color" class="rule-color" type="color" title="文本颜色" />

            <label class="check tiny" title="按正则表达式解析">
              <input v-model="rule.regex" type="checkbox" />
              <span>正则</span>
            </label>

            <label class="check tiny" title="区分大小写">
              <input v-model="rule.caseSensitive" type="checkbox" />
              <span>区分大小写</span>
            </label>

            <label class="check tiny" title="启用该规则">
              <input v-model="rule.enabled" type="checkbox" />
              <span>启用</span>
            </label>

            <button class="mini danger" title="删除规则" @click="removeRule(i)">删除</button>
          </div>
        </template>

        <p v-if="error" class="error">{{ error }}</p>
        </div>
        </Transition>
      </div>

      <footer class="modal-foot"><span class="studio-foot-note">更改在保存后生效</span>
        <button class="btn ghost" @click="emit('close')">取消</button>
        <button class="btn primary" :disabled="loading || saving" @click="submit">
          {{ saving ? '保存中…' : '保存' }}
        </button>
      </footer>
    </div>
  </div>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: var(--modal-overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 40;
}
.modal {
  width: 620px;
  max-width: calc(100vw - 40px);
  height: min(640px, calc(100vh - 40px));
  display: flex;
  flex-direction: column;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 12px;
  box-shadow: var(--shadow-popover);
  overflow: hidden;
}
.modal-head {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 16px;
  border-bottom: 1px solid var(--border);
}
.modal-head h2 {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
}
.tabs {
  flex: 0 0 42px;
  display: flex;
  align-items: stretch;
  gap: 4px;
  padding: 8px 12px 0;
  border-bottom: 1px solid var(--border);
  overflow: hidden;
}
.tab {
  flex: 1 1 0;
  min-width: 0;
  max-width: none;
  justify-content: center;
  background: transparent;
  border: 1px solid transparent;
  border-bottom: none;
  border-radius: 8px 8px 0 0;
  color: var(--muted);
  font-size: 12.5px;
  padding: 7px 12px;
  cursor: pointer;
  white-space: nowrap;
}
.tab:hover {
  color: var(--text);
  background: var(--surface-hover);
}
.tab.active {
  color: var(--text);
  background: var(--surface-subtle);
  border-color: var(--border-strong);
}
.modal-body {
  flex: 1;
  min-height: 0;
  overflow-x: hidden;
  overflow-y: auto;
  scrollbar-gutter: stable;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.appearance-section {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.section-heading {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.section-heading strong {
  font-size: 13px;
  font-weight: 600;
}
.section-heading span {
  color: var(--muted);
  font-size: 11.5px;
}
.style-settings {
  overflow: hidden;
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
}
.setting-row {
  display: flex;
  min-height: 58px;
  align-items: center;
  gap: 16px;
  padding: 9px 12px;
  border-bottom: 1px solid var(--border);
}
.setting-row:last-child {
  border-bottom: 0;
}
.setting-label {
  min-width: 0;
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 3px;
}
.setting-label strong {
  color: var(--text);
  font-size: 12px;
  font-weight: 500;
}
.setting-label small {
  overflow: hidden;
  color: var(--muted);
  font-size: 10.5px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.setting-control {
  flex: 0 0 220px;
  width: 220px;
  height: 34px;
}
.theme-segmented {
  flex: 0 0 auto;
  display: inline-flex;
  height: 36px;
  border-radius: 12px;
}
.theme-segmented button {
  min-width: 78px;
  height: 28px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  padding: 0 10px;
  color: var(--muted);
  background: transparent;
  border: 0;
  border-radius: 9px;
  cursor: pointer;
  font-size: 11.5px;
  font-weight: 500;
  transition: color 180ms var(--ease-out);
}
.theme-segmented button:hover {
  color: var(--text);
}
.theme-segmented button.active {
  color: var(--accent);
  font-weight: 600;
  background: transparent;
  box-shadow: none;
}
.switch {
  position: relative;
  flex: 0 0 38px;
  width: 38px;
  height: 22px;
  cursor: pointer;
}
.switch input {
  position: absolute;
  width: 1px;
  height: 1px;
  opacity: 0;
  pointer-events: none;
}
.switch span {
  position: absolute;
  inset: 0;
  background: var(--border-strong);
  border-radius: 11px;
  transition: background-color 120ms ease;
}
.switch span::after {
  position: absolute;
  top: 3px;
  left: 3px;
  width: 16px;
  height: 16px;
  content: '';
  background: #ffffff;
  border-radius: 50%;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.25);
  transition: transform 120ms ease;
}
.switch input:checked + span {
  background: var(--accent);
}
.switch input:checked + span::after {
  transform: translateX(16px);
}
.switch input:focus-visible + span {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.settings-tab-stage {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.modal-foot {
  flex: 0 0 auto;
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  padding: 12px 16px;
  border-top: 1px solid var(--border);
  background: var(--panel);
}
.row {
  display: flex;
  gap: 12px;
  align-items: flex-end;
}
.grow {
  flex: 1;
  min-width: 0;
}
.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  flex: 1;
  min-width: 0;
}
.field > span {
  font-size: 12px;
  color: var(--muted);
}
.check-field {
  justify-content: flex-end;
}
input,
select {
  width: 100%;
  height: 34px;
  box-sizing: border-box;
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 7px;
  color: var(--text);
  padding: 8px 10px;
  font-size: 13px;
  outline: none;
  min-width: 0;
}
input:focus,
select:focus {
  border-color: var(--accent);
}
input[type='color'] {
  padding: 2px;
  height: 34px;
}
.check {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12.5px;
  color: var(--text);
  cursor: pointer;
}
.check input[type='checkbox'] {
  width: 14px;
  height: 14px;
  padding: 0;
  accent-color: var(--accent);
}
.check.tiny {
  font-size: 11.5px;
  color: var(--muted);
  white-space: nowrap;
}
.hint {
  font-size: 11px;
  color: var(--muted);
  line-height: 1.6;
}
.block-hint {
  margin: 0;
  line-height: 1.7;
}
.muted {
  color: var(--muted);
  font-size: 11.5px;
}
.preview {
  border: 1px dashed var(--border);
  border-radius: 8px;
  background: var(--surface-subtle);
  padding: 10px 12px;
  color: var(--text);
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}
.rules-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
.rule {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--panel-2);
}
.rule.off {
  opacity: 0.6;
}
.rule-pattern {
  flex: 1;
  min-width: 0;
}
.rule-color {
  width: 40px;
  flex: 0 0 40px;
}
.error {
  margin: 0;
  color: var(--danger);
  font-size: 12px;
  white-space: pre-wrap;
}
.empty {
  margin: 0;
}
</style>
