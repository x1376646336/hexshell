import type { model } from '../../wailsjs/go/models'
import { ClientLog, Settings, SftpAsRoot, SftpList, SudoActive } from '../../wailsjs/go/main/App'
import { errorText } from './api'

export interface SelfTestContext {
  assets: () => model.Asset[]
  openAsset: (asset: model.Asset) => Promise<string | null>
  focusedPane: () => string
  paneApi: (sessionId?: string) => any
  activeTab: () => { sftpOpen?: boolean } | null
  sftpPanel: () => any
  uploadDir: () => string
  handleFileDrop: (x: number, y: number, paths: string[]) => Promise<void>
}

/**
 * Optional headless verification (HEXSHELL_SELFTEST=<asset id>): connect, report
 * the geometry the terminal measured, then push one command through the real
 * input path and check that output came back.
 */
export async function executeSelfTest(request: model.SelfTest, ctx: SelfTestContext): Promise<void> {
  const asset = ctx.assets().find((a) => a.id === request.assetID)
  if (!asset) {
    void ClientLog('error', `selftest: asset ${request.assetID} not found`)
    return
  }
  void ClientLog('info', `selftest: connecting to ${asset.name} (${asset.user}@${asset.host}:${asset.port})`)
  const openError = await ctx.openAsset(asset)
  if (openError) {
    void ClientLog('error', `selftest: connection failed: ${openError}`)
    return
  }

  const sessionId = ctx.focusedPane()
  for (let i = 0; i < 50 && !ctx.paneApi(sessionId); i++) {
    await new Promise((resolve) => setTimeout(resolve, 100))
  }
  const api = ctx.paneApi(sessionId)
  if (!api) {
    void ClientLog('error', 'selftest: the terminal pane never mounted')
    return
  }

  const layout = api.getLayout()
  const geometryOK = layout.width > 200 && layout.height > 120 && layout.rows >= 5 && layout.cols >= 20
  void ClientLog(
    geometryOK ? 'info' : 'error',
    `selftest: terminal geometry ${layout.width}x${layout.height} cols=${layout.cols} rows=${layout.rows}`,
  )

  await new Promise((resolve) => setTimeout(resolve, 1200))
  const banner = api.getBufferText(200)
  void ClientLog('info', `selftest: received ${banner.length} chars before input`)

  api.simulateInput(request.command + '\r')
  void ClientLog('info', `selftest: sent ${JSON.stringify(request.command)}`)

  await new Promise((resolve) => setTimeout(resolve, 1500))
  const after = api.getBufferText(200)
  const echoed = after.includes(request.command) || after.includes(`echo:${request.command}`)
  void ClientLog(
    echoed ? 'info' : 'error',
    `selftest: input round-trip ${echoed ? 'OK' : 'FAILED'} (${after.length} chars buffered)`,
  )
  await verifySftp(ctx)
  void ClientLog('info', 'selftest: done')
}

async function verifySftp(ctx: SelfTestContext) {
  const tab = ctx.activeTab()
  if (!tab?.sftpOpen) {
    void ClientLog('error', 'selftest: the SFTP panel did not open automatically')
    return
  }
  void ClientLog('info', 'selftest: SFTP panel opened automatically')

  await new Promise((resolve) => setTimeout(resolve, 1500))
  const panel = ctx.sftpPanel()
  if (!panel) {
    void ClientLog('error', 'selftest: the SFTP panel component is not mounted')
    return
  }
  const dir = panel.currentPath?.() ?? ''
  const pane = ctx.focusedPane()
  try {
    const entries = await SftpList(pane, dir)
    void ClientLog(entries.length ? 'info' : 'error', `selftest: SFTP listed ${entries.length} entries in ${dir}`)
  } catch (e) {
    void ClientLog('error', `selftest: SFTP listing failed: ${errorText(e)}`)
    return
  }

  const uploaded = await panel.uploadPaths(['/etc/hosts'])
  void ClientLog(uploaded > 0 ? 'info' : 'error', `selftest: uploaded ${uploaded} file(s)`)

  await new Promise((resolve) => setTimeout(resolve, 800))
  try {
    const after = await SftpList(pane, dir)
    const found = after.some((entry: any) => entry.name === 'hosts')
    void ClientLog(found ? 'info' : 'error', `selftest: uploaded file is visible remotely: ${found}`)
  } catch (e) {
    void ClientLog('error', `selftest: verifying the upload failed: ${errorText(e)}`)
  }

  await verifyPasteUpload(ctx, dir)
  await verifyDropRouting(ctx, dir)
  await verifySudoAndResize(ctx, dir)
}

async function verifyPasteUpload(ctx: SelfTestContext, panelDir: string) {
  const pane = ctx.focusedPane()
  const panelEl = document.querySelector('.sftp') as HTMLElement | null
  if (!pane || !panelEl) {
    void ClientLog('error', 'selftest: paste upload could not be checked (no panel element)')
    return
  }
  try {
    const data = new DataTransfer()
    data.setData('text/uri-list', 'file:///etc/services')
    panelEl.dispatchEvent(
      new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }),
    )
    await new Promise((resolve) => setTimeout(resolve, 900))
    const entries = await SftpList(pane, panelDir)
    const found = entries.some((entry: any) => entry.name === 'services')
    void ClientLog(found ? 'info' : 'error', `selftest: paste upload landed in the panel directory: ${found}`)
  } catch (e) {
    void ClientLog('error', `selftest: paste upload failed: ${errorText(e)}`)
  }
}

async function verifySudoAndResize(ctx: SelfTestContext, dir: string) {
  const pane = ctx.focusedPane()
  if (!pane) return

  try {
    const message = await SftpAsRoot(pane)
    const entries = await SftpList(pane, dir)
    const active = await SudoActive(pane)
    const ok = active && entries.length > 0
    void ClientLog(ok ? 'info' : 'error', `selftest: SFTP-SUDO ${ok ? 'OK' : 'FAILED'} (${message}, ${entries.length} entries)`)
  } catch (e) {
    void ClientLog('error', `selftest: SFTP-SUDO failed: ${errorText(e)}`)
  }

  const splitter = document.querySelector('.panel-splitter') as HTMLElement | null
  const panelEl = document.querySelector('.right-panel') as HTMLElement | null
  if (!splitter || !panelEl) {
    void ClientLog('error', 'selftest: panel splitter not found')
    return
  }
  const before = Math.round(panelEl.getBoundingClientRect().width)
  const startX = Math.round(splitter.getBoundingClientRect().left)
  splitter.dispatchEvent(new MouseEvent('mousedown', { clientX: startX, bubbles: true }))
  window.dispatchEvent(new MouseEvent('mousemove', { clientX: startX - 80, bubbles: true }))
  window.dispatchEvent(new MouseEvent('mouseup', { clientX: startX - 80, bubbles: true }))
  await new Promise((resolve) => setTimeout(resolve, 400))
  const after = Math.round(panelEl.getBoundingClientRect().width)
  void ClientLog(after > before ? 'info' : 'error', `selftest: panel width ${before} -> ${after}`)

  try {
    const saved = await Settings()
    const persisted = saved.sftpPanelWidth === after
    void ClientLog(persisted ? 'info' : 'error', `selftest: panel width persisted: ${persisted} (${saved.sftpPanelWidth})`)
  } catch (e) {
    void ClientLog('error', `selftest: reading settings back failed: ${errorText(e)}`)
  }
}

async function verifyDropRouting(ctx: SelfTestContext, panelDir: string) {
  const pane = ctx.focusedPane()
  if (!pane) return
  const panelEl = document.querySelector('.sftp') as HTMLElement | null
  if (!panelEl) {
    void ClientLog('error', 'selftest: drop routing could not be checked (no panel element)')
    return
  }
  const rect = panelEl.getBoundingClientRect()

  try {
    await ctx.handleFileDrop(rect.left + 20, rect.top + 20, ['/etc/passwd'])
    await new Promise((resolve) => setTimeout(resolve, 900))
    const entries = await SftpList(pane, panelDir)
    const inside = entries.some((entry: any) => entry.name === 'passwd')
    void ClientLog(inside ? 'info' : 'error', `selftest: drop inside the panel routed to its directory: ${inside}`)
  } catch (e) {
    void ClientLog('error', `selftest: panel drop routing failed: ${errorText(e)}`)
  }

  try {
    await ctx.handleFileDrop(320, 420, ['/etc/shells'])
    await new Promise((resolve) => setTimeout(resolve, 900))
    const entries = await SftpList(pane, ctx.uploadDir())
    const outside = entries.some((entry: any) => entry.name === 'shells')
    void ClientLog(
      outside ? 'info' : 'error',
      `selftest: drop outside the panel routed to the terminal directory: ${outside}`,
    )
  } catch (e) {
    void ClientLog('error', `selftest: terminal drop routing failed: ${errorText(e)}`)
  }
}
