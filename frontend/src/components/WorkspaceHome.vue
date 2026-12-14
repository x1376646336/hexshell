<script setup lang="ts">
import { computed } from 'vue'
import { ArrowDownToLine, ArrowRight, Command, FolderOpen, History as HistoryIcon, KeyRound, Plus, Search, Server, ShieldCheck, SlidersHorizontal, Terminal, Zap } from 'lucide-vue-next'
import type { model } from '../../wailsjs/go/models'
import { envLabel, ENV_COLORS } from '../lib/api'

const props = defineProps<{
  assets: model.Asset[]
  loading: boolean
  unavailable: boolean
}>()
const emit = defineEmits<{
  create: []
  import: []
  search: []
  connect: [asset: model.Asset]
  commands: []
  settings: []
}>()

// The home screen is independent of the sidebar's active search filter.
const recentAssets = computed(() => [...props.assets]
  .sort((a, b) => (b.lastUsedAt || b.updatedAt || '').localeCompare(a.lastUsedAt || a.updatedAt || ''))
  .slice(0, 4))
const environmentCount = computed(() => new Set(props.assets.map(asset => asset.environment).filter(env => env && env !== 'none')).size)

function lastUsedLabel(asset: model.Asset) {
  if (!asset.lastUsedAt) return '尚未连接'
  const timestamp = new Date(asset.lastUsedAt)
  if (Number.isNaN(timestamp.getTime())) return '曾使用'
  return `${timestamp.getMonth() + 1} 月 ${timestamp.getDate()} 日`
}

function reflectPointer(event: PointerEvent) {
  if (event.pointerType !== 'mouse') return
  const card = event.currentTarget as HTMLElement
  const rect = card.getBoundingClientRect()
  card.style.setProperty('--pointer-x', `${event.clientX - rect.left}px`)
  card.style.setProperty('--pointer-y', `${event.clientY - rect.top}px`)
}
</script>

<template>
  <section class="workspace-home" aria-labelledby="workspace-title">
    <div class="home-ambient" aria-hidden="true"></div>
    <div class="home-content">
      <header class="home-heading">
        <div>
          <div class="home-eyebrow"><span></span> YOUR LOCAL WORKSPACE</div>
          <h1 id="workspace-title">连接远方，<span>专注当下。</span></h1>
          <p>从一次连接开始，让终端、文件与日常运维井然有序。</p>
        </div>
        <div class="home-summary" aria-label="连接概览">
          <div><strong>{{ loading ? '—' : assets.length.toString().padStart(2, '0') }}</strong><span>已保存连接</span></div>
          <div><strong>{{ loading ? '—' : environmentCount.toString().padStart(2, '0') }}</strong><span>环境分组</span></div>
        </div>
      </header>

      <div class="home-grid">
        <section class="recent-card home-glass" aria-labelledby="recent-title" :aria-busy="loading">
          <header class="home-card-heading">
            <div><HistoryIcon /><h2 id="recent-title">最近连接</h2></div>
            <button class="home-text-button" :disabled="!assets.length" @click="emit('search')">全部连接 <ArrowRight :size="14" /></button>
          </header>

          <div v-if="loading" class="recent-skeleton" role="status" aria-label="正在读取连接">
            <div v-for="index in 4" :key="index"><span></span><span></span></div>
          </div>
          <div v-else-if="recentAssets.length" class="recent-list">
            <button v-for="asset in recentAssets" :key="asset.id" class="recent-connection"
              :style="{ '--connection-color': asset.color || ENV_COLORS[asset.environment] || 'var(--muted)' }"
              :aria-label="`连接 ${asset.name}，${asset.user}@${asset.host}`" @click="emit('connect', asset)">
              <span class="recent-icon"><Terminal :size="19" /></span>
              <span class="recent-identity"><strong>{{ asset.name || asset.host }}</strong><span>{{ asset.user || '—' }}@{{ asset.host }}:{{ asset.port }}</span></span>
              <span class="recent-meta"><span class="recent-environment">{{ envLabel(asset.environment) }}</span><small>{{ lastUsedLabel(asset) }}</small></span>
              <ArrowRight class="recent-arrow" :size="16" />
            </button>
          </div>
          <div v-else class="home-empty">
            <span class="home-empty-icon"><Server :size="27" :stroke-width="1.4" /></span>
            <h3>{{ unavailable ? '工作空间已就绪' : '你的下一站，从这里出发' }}</h3>
            <p>{{ unavailable ? '在桌面应用中，已保存的连接会显示在这里。' : '添加第一台服务器，或导入已有的 SSH 配置。' }}</p>
            <button class="home-text-button" @click="emit('import')"><ArrowDownToLine :size="14" /> 导入已有连接</button>
          </div>

          <footer class="recent-footer"><ShieldCheck :size="14" /><span>凭据存于本机钥匙串</span><span class="recent-footer-separator">/</span><span>连接时校验主机指纹</span></footer>
        </section>

        <section class="new-connection-card" @pointermove="reflectPointer">
          <div class="connection-art" aria-hidden="true">
            <div class="art-orbit orbit-outer"></div><div class="art-orbit orbit-inner"></div>
            <span class="art-node node-key"><KeyRound :size="17" /></span>
            <span class="art-node node-folder"><FolderOpen :size="18" /></span>
            <div class="art-terminal"><Terminal :size="42" :stroke-width="1.3" /></div>
            <span class="art-caption">SSH / SFTP</span>
          </div>
          <div class="new-connection-copy"><span class="home-eyebrow">A NEW CONNECTION</span><h2>下一台服务器，<br />即刻抵达。</h2><p>密码、密钥或 Agent<br />选择你熟悉的连接方式。</p></div>
          <button class="home-create-button" @click="emit('create')"><Plus :size="17" />新建连接<ArrowRight :size="17" /></button>
        </section>
      </div>

      <section class="home-tools" aria-label="工作台工具">
        <button class="home-tool home-glass" @click="emit('import')"><span class="home-tool-icon"><ArrowDownToLine :size="20" /></span><span><strong>带上你的连接</strong><small>导入 SSH Config、JSON 或 CSV</small></span><ArrowRight :size="16" /></button>
        <button class="home-tool home-glass" @click="emit('commands')"><span class="home-tool-icon"><Zap :size="20" /></span><span><strong>常用命令，一触即达</strong><small>管理命令模板与运行参数</small></span><ArrowRight :size="16" /></button>
        <button class="home-tool home-glass" @click="emit('settings')"><span class="home-tool-icon"><SlidersHorizontal :size="20" /></span><span><strong>按你的习惯工作</strong><small>外观、终端与快捷键偏好</small></span><ArrowRight :size="16" /></button>
      </section>

      <footer class="home-footer"><span><ShieldCheck :size="14" /> 本地工作，安心连接。</span><button @click="emit('search')"><Search :size="12" />快速查找连接<kbd><Command :size="10" /> K</kbd></button></footer>
    </div>
  </section>
</template>



<style scoped>
.workspace-home { position: absolute; inset: 0; overflow: auto; isolation: isolate; background: var(--home-bg); }
.home-ambient { position: absolute; inset: 0; z-index: -1; pointer-events: none; background: radial-gradient(ellipse at 90% 0%, var(--home-glow) 0%, transparent 55%), radial-gradient(ellipse at 0% 85%, var(--home-glow-secondary), transparent 60%); }
.home-content { max-width: 1190px; min-height: 100%; margin: auto; padding: clamp(30px, 5vh, 64px) clamp(24px, 4vw, 64px) 22px; display: flex; flex-direction: column; justify-content: center; }
.home-heading { display: flex; align-items: center; justify-content: space-between; gap: 22px; margin-bottom: 32px; animation: home-focus 550ms var(--ease-out) both; }
.home-eyebrow { display: flex; align-items: center; gap: 8px; color: var(--muted); font-size: 11px; letter-spacing: 1.6px; font-weight: 600; }
.home-eyebrow > span { width: 5px; height: 5px; background: var(--accent); border-radius: 50%; }
.home-heading h1 { margin: 14px 0 10px; font-size: clamp(25px, 2.8vw, 38px); font-weight: 600; line-height: 1.4; letter-spacing: -1.4px; }
.home-heading h1 span { color: var(--muted-strong); }
.home-heading p { margin: 0; color: var(--muted); font-size: 13px; line-height: 1.75; }
.home-summary { display: flex; gap: 26px; flex-shrink: 0; padding-left: 22px; border-left: 1px solid var(--border); }
.home-summary > div { display: flex; flex-direction: column; gap: 6px; }
.home-summary strong { font-size: 28px; line-height: 1; letter-spacing: -1px; font-weight: 400; font-variant-numeric: tabular-nums; }
.home-summary span { color: var(--muted); font-size: 11.5px; }
.home-grid { display: grid; grid-template-columns: minmax(0, 1.55fr) minmax(240px, 1fr); gap: 18px; }
.home-glass { background: var(--glass-fill); border: 1px solid var(--glass-stroke); box-shadow: var(--glass-shadow); backdrop-filter: blur(24px) saturate(145%); -webkit-backdrop-filter: blur(24px) saturate(145%); }
.recent-card { display: flex; flex-direction: column; min-width: 0; min-height: 338px; border-radius: 20px; animation: home-focus 650ms 60ms var(--ease-out) both; }
.home-card-heading { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 21px 22px 16px; }
.home-card-heading > div { display: flex; align-items: center; gap: 9px; }
.home-card-heading > div > svg { width: 16px; height: 16px; color: var(--muted); }
.home-card-heading h2 { margin: 0; font-size: 14px; font-weight: 600; }
.home-text-button { display: inline-flex; align-items: center; justify-content: center; gap: 6px; padding: 4px 0; background: none; border: 0; font-size: 11.5px; color: var(--muted-strong); cursor: pointer; }
.home-text-button:hover { color: var(--accent); }
.home-text-button:disabled { opacity: .4; cursor: default; }
.recent-list { flex: 1; padding: 0 10px 10px; }
.recent-connection { position: relative; width: 100%; display: flex; align-items: center; gap: 12px; min-height: 63px; padding: 10px 12px; background: transparent; color: var(--text); border: 1px solid transparent; border-radius: 12px; text-align: left; cursor: pointer; transition: background 180ms, border-color 180ms; }
.recent-connection:hover, .recent-connection:focus-visible { background: var(--surface-hover); border-color: var(--border); }
.recent-icon { width: 35px; height: 35px; flex: 0 0 35px; display: grid; place-items: center; border: 1px solid var(--border); border-radius: 10px; color: var(--connection-color); background: var(--panel-2); }
.recent-identity { min-width: 0; flex: 1; display: flex; flex-direction: column; gap: 4px; }
.recent-identity strong { font-size: 13px; font-weight: 550; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.recent-identity > span { color: var(--muted); font: 11px Menlo, Monaco, monospace; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.recent-meta { display: flex; flex-direction: column; align-items: flex-end; gap: 4px; flex: 0 0 auto; }
.recent-environment { color: var(--muted-strong); font-size: 11px; }
.recent-environment::before { content: ''; display: inline-block; width: 5px; height: 5px; background: var(--connection-color); border-radius: 50%; margin-right: 5px; vertical-align: middle; }
.recent-meta small { color: var(--muted); font-size: 11px; }
.recent-arrow { color: var(--muted); flex-shrink: 0; transition: transform 180ms; }
.recent-connection:hover .recent-arrow { color: var(--accent); transform: translateX(2px); }
.recent-footer { display: flex; align-items: center; justify-content: center; gap: 7px; min-height: 40px; padding: 10px; color: var(--muted); border-top: 1px solid var(--border); font-size: 11px; }
.recent-footer svg { color: var(--accent); flex-shrink: 0; }
.recent-footer-separator { opacity: .4; margin: 0 2px; }
.home-empty { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; padding: 25px 20px 30px; text-align: center; }
.home-empty-icon { width: 62px; height: 62px; display: grid; place-items: center; border: 1px solid var(--glass-stroke); border-radius: 19px; background: var(--glass-fill); color: var(--muted); box-shadow: var(--glass-shadow); }
.home-empty h3 { font-size: 14px; font-weight: 550; margin: 19px 0 8px; }
.home-empty p { font-size: 11px; color: var(--muted); margin: 0 0 15px; line-height: 1.8; }
.home-empty .home-text-button { color: var(--accent); }
.recent-skeleton { padding: 0 22px 10px; flex: 1; }
.recent-skeleton > div { display: flex; align-items: center; gap: 12px; height: 63px; }
.recent-skeleton span { display: block; width: 35px; height: 35px; border-radius: 10px; background: var(--border); animation: skeleton-breathe 1.4s ease-in-out infinite alternate; }
.recent-skeleton span + span { width: 65%; height: 24px; }
.new-connection-card { position: relative; isolation: isolate; overflow: hidden; display: flex; flex-direction: column; justify-content: flex-end; min-height: 338px; padding: 25px; border: 1px solid var(--gem-border); border-radius: 20px; background: var(--gem-bg); color: var(--gem-text); box-shadow: var(--glass-shadow); animation: home-focus 700ms 100ms var(--ease-out) both; }
.new-connection-card::before { content: ''; position: absolute; inset: 0; z-index: -1; background: linear-gradient(132deg, rgba(255,255,255,.12), transparent 55%); pointer-events: none; }
.new-connection-card::after { content: ''; position: absolute; inset: 0; pointer-events: none; background: radial-gradient(220px circle at var(--pointer-x, 50%) var(--pointer-y, 25%), rgba(255,255,255,.13), transparent 70%); opacity: 0; transition: opacity 350ms; z-index: -1; }
.new-connection-card:hover::after { opacity: 1; }
.connection-art { position: absolute; right: -18px; top: -30px; width: 230px; height: 210px; pointer-events: none; }
.art-orbit { position: absolute; border: 1px solid var(--gem-line); border-radius: 50%; transform: rotate(-25deg); }
.orbit-outer { inset: 0; }
.orbit-inner { inset: 25px; }
.art-terminal { position: absolute; top: 68px; left: 76px; width: 83px; height: 75px; display: grid; place-items: center; background: linear-gradient(135deg, rgba(255,255,255,.19), rgba(255,255,255,.03)); border: 1px solid rgba(255,255,255,.26); border-radius: 22px; box-shadow: 0 15px 25px rgba(0,0,0,.13), inset 0 1px 0 rgba(255,255,255,.16); transform: rotate(-9deg); transition: transform 450ms var(--ease-out); }
.new-connection-card:hover .art-terminal { transform: translateY(-4px) rotate(-4deg); }
.art-node { position: absolute; display: grid; place-items: center; width: 32px; height: 32px; background: var(--gem-node); border: 1px solid var(--gem-line); border-radius: 10px; }
.node-key { top: 68px; left: 12px; transform: rotate(-12deg); }
.node-folder { top: 162px; right: 40px; transform: rotate(12deg); }
.art-caption { position: absolute; top: 151px; left: 84px; font: 10px monospace; letter-spacing: 1.5px; opacity: .62; transform: rotate(-9deg); }
.new-connection-copy { position: relative; margin-top: 106px; }
.new-connection-copy .home-eyebrow { color: var(--gem-muted); font-size: 10.5px; letter-spacing: 1.5px; }
.new-connection-copy h2 { margin: 10px 0 8px; font-size: 24px; line-height: 1.45; letter-spacing: -.5px; font-weight: 500; }
.new-connection-copy p { margin: 0; color: var(--gem-muted); font-size: 12px; line-height: 1.7; }
.home-create-button { display: flex; align-items: center; justify-content: center; gap: 7px; width: 100%; margin-top: 20px; padding: 12px; border: 1px solid rgba(255,255,255,.5); border-radius: 10px; background: var(--gem-button); color: #163e30; font-weight: 600; font-size: 13px; cursor: pointer; box-shadow: 0 3px 8px rgba(0,0,0,.08); transition: transform 180ms, filter 180ms; }
.home-create-button > svg:last-child { margin-left: auto; }
.home-create-button:hover { filter: brightness(1.07); transform: translateY(-1px); }
.home-create-button:active { transform: translateY(0); }
.home-tools { display: grid; grid-template-columns: 1.13fr 1.08fr 1fr; gap: 12px; margin-top: 18px; animation: home-focus 700ms 160ms var(--ease-out) both; }
.home-tool { min-width: 0; display: flex; align-items: center; gap: 12px; padding: 18px 16px; border-radius: 14px; color: var(--text); text-align: left; cursor: pointer; transition: transform 180ms, border-color 180ms; }
.home-tool:hover { transform: translateY(-3px); border-color: var(--border-strong); }
.home-tool-icon { color: var(--muted-strong); flex-shrink: 0; }
.home-tool > span:nth-child(2) { min-width: 0; flex: 1; display: flex; flex-direction: column; gap: 5px; }
.home-tool strong { font-size: 12.5px; font-weight: 550; }
.home-tool small { color: var(--muted); font-size: 11px; line-height: 1.45; }
.home-tool > svg { color: var(--muted); flex-shrink: 0; width: 13px; }
.home-footer { display: flex; justify-content: space-between; align-items: center; gap: 12px; margin-top: 24px; color: var(--muted); font-size: 11px; }
.home-footer > span, .home-footer button { display: inline-flex; align-items: center; gap: 7px; }
.home-footer button { background: none; border: 0; color: var(--muted); font-size: 11px; cursor: pointer; }
.home-footer button:hover { color: var(--text); }
.home-footer kbd { display: inline-flex; align-items: center; gap: 3px; border: 1px solid var(--border); border-radius: 4px; padding: 2px 6px; font-size: 10.5px; }
@keyframes home-focus { from { opacity: 0; filter: blur(3px); transform: translateY(8px); } to { opacity: 1; filter: blur(0); transform: translateY(0); } }
@keyframes skeleton-breathe { to { opacity: .4; } }
@media (max-width: 1150px) { .home-summary { gap: 16px; padding-left: 16px; } .home-heading h1 { font-size: 28px; } .home-content { padding-inline: 28px; } .home-grid { grid-template-columns: minmax(0, 1.3fr) minmax(220px, 1fr); } .home-tool { padding: 16px 12px; gap: 8px; } .home-tool > svg { display: none; } }
@media (max-width: 960px) { .home-summary { display: none; } .home-grid { grid-template-columns: minmax(0, 1fr); } .new-connection-card { min-height: 220px; padding: 22px; } .new-connection-copy { margin-top: 0; } .new-connection-copy h2 br, .new-connection-copy p br { display: none; } .new-connection-copy h2 { font-size: 22px; } .new-connection-copy { padding-right: 105px; } .connection-art { right: -25px; top: -15px; transform: scale(.8); transform-origin: right top; } .home-create-button { width: 180px; } .home-tools { grid-template-columns: 1fr; } .home-tool { padding: 16px; } .home-tool > svg { display: block; } .home-tool > span:nth-child(2) { gap: 4px; } .home-content { justify-content: flex-start; } }
@media (max-width: 600px) { .home-content { padding: 25px 16px 20px; } .home-heading h1 { font-size: 25px; } .home-heading h1 span { display: block; } .home-heading p { font-size: 11px; } .recent-meta, .recent-footer-separator, .recent-footer > span:last-child { display: none; } .home-card-heading { padding-inline: 16px; } .new-connection-copy { padding-right: 45px; } .connection-art { opacity: .55; } .home-footer { flex-wrap: wrap; line-height: 1.8; } }
@media (prefers-reduced-motion: reduce) { *, *::before, *::after { animation: none !important; transition: none !important; } .home-tool:hover, .home-create-button:hover { transform: none; } .new-connection-card:hover .art-terminal { transform: rotate(-9deg); } .new-connection-card::after { display: none; } }
</style>
