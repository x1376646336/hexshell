import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import vm from 'node:vm'
import test from 'node:test'
import ts from 'typescript'
import { ref } from 'vue'
import { parse } from 'vue/compiler-sfc'

const source = parse(readFileSync(new URL('../src/App.vue', import.meta.url), 'utf8')).descriptor.scriptSetup.content
const ast = ts.createSourceFile('App.ts', source, ts.ScriptTarget.Latest, true)
const names = ['cancelAutomaticReconnect', 'closeUserSession', 'stopAutomaticReconnect', 'restoreInterruptedTunnels', 'handleSessionClosed', 'closeTab']
const functions = ast.statements.filter(n => ts.isFunctionDeclaration(n) && names.includes(n.name?.text))
assert.equal(functions.length, names.length)
const code = ts.transpileModule(functions.map(n => n.getText(ast)).join('\n'), { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText
const settle = () => new Promise(resolve => setImmediate(resolve))

function harness(open) {
  const timers = new Map(), opened = [], restored = [], closed = [], notices = []
  let counter = 0
  const state = {
    reconnectJobs: new Map(), reconnectingPanes: ref({}), suppressedReconnects: new Set(), interruptedTunnels: new Map(),
    closedPanes: ref({}), openingPanes: ref({}), paneRefs: new Map(), broadcastTargets: ref(['old']),
    tabs: ref([{ id: 'old', assetId: 'asset', panes: ['old', 'other'], layout: 'h' }]),
    activeTabId: ref('old'), focusedPane: ref('old'), activeTab: ref(null),
    window: { setTimeout(fn, delay) { timers.set(++counter, {fn, delay}); return counter }, clearTimeout(id) { timers.delete(id) } },
    model: { OpenOptions: class { constructor(o) { Object.assign(this, o) } } },
    OpenSession: async options => { opened.push(options); return open ? open() : { id:'new' } },
    StartTunnel: async (session, tunnel) => { restored.push([session, tunnel]) },
    CloseSession: async id => { closed.push(id) },
    toast: (...args) => notices.push(args), errorText: String,
  }
  vm.createContext(state); vm.runInContext(code, state)
  return { state, timers, opened, restored, closed, notices,
    async tick() { const [id, timer] = timers.entries().next().value; timers.delete(id); timer.fn(); await settle() },
  }
}
const event = { sessionID:'old', reason:'连接中断', reconnect:true, tunnelIDs:['running'] }

test('abnormal disconnect reconnects only its pane and restores only formerly running tunnels', async () => {
  const h = harness()
  h.state.handleSessionClosed(event)
  h.state.handleSessionClosed(event)
  assert.equal(h.timers.size, 1)
  await h.tick()
  assert.deepEqual([...h.state.tabs.value[0].panes], ['new', 'other'])
  assert.equal(h.state.tabs.value[0].layout, 'h')
  assert.equal(h.state.activeTabId.value, 'new')
  assert.equal(h.opened[0].skipAutoStartTunnels, true)
  assert.deepEqual(h.restored, [['new','running']])
  assert.equal(h.state.reconnectJobs.size, 0)
})

test('network failures back off, capped at thirty seconds, until recovery', async () => {
  let tries = 0
  const h = harness(() => { if (++tries < 8) throw new Error('network unavailable'); return {id:'new'} })
  h.state.handleSessionClosed(event)
  const delays = []
  while (h.timers.size) { delays.push([...h.timers.values()][0].delay); await h.tick() }
  assert.deepEqual(delays, [1000,2000,4000,8000,16000,30000,30000,30000])
  assert.deepEqual(h.restored, [['new','running']])
})

test('normal exit and user close never trigger automatic reconnect', async () => {
  const h = harness()
  h.state.handleSessionClosed({...event, reconnect:false})
  assert.equal(h.timers.size, 0)
  await h.state.closeUserSession('old')
  h.state.handleSessionClosed(event)
  assert.equal(h.timers.size, 0)
})

test('closing a tab during a dial discards and closes the resulting connection', async () => {
  let resolve
  const h = harness(() => new Promise(done => { resolve = done }))
  h.state.handleSessionClosed(event)
  await h.tick()
  h.state.closeTab(h.state.tabs.value[0])
  resolve({id:'late'})
  await settle()
  assert.ok(h.closed.includes('late'))
  assert.equal(h.state.tabs.value.length, 0)
  assert.equal(h.restored.length, 0)
})

test('stopping recovery cancels a pending retry; authentication failure pauses retries', async () => {
  const h = harness()
  h.state.handleSessionClosed(event)
  h.state.stopAutomaticReconnect('old')
  assert.equal(h.timers.size, 0)
  const auth = harness(() => { throw new Error('认证失败') })
  auth.state.handleSessionClosed(event)
  await auth.tick()
  assert.equal(auth.timers.size, 0)
  assert.match(auth.state.closedPanes.value.old, /自动重连已暂停/)
})
