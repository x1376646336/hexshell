import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import vm from 'node:vm'
import test from 'node:test'
import ts from 'typescript'
import { computed, reactive, ref } from 'vue'
import { parse } from 'vue/compiler-sfc'

// Exercise the actual App handlers and session-opening implementation, replacing
// only backend calls. No saved assets, credentials, or SSH servers are involved.
const app = readFileSync(new URL('../src/App.vue', import.meta.url), 'utf8')
const script = parse(app).descriptor.scriptSetup.content
const ast = ts.createSourceFile('App.ts', script, ts.ScriptTarget.Latest, true)
const names = ['activateTab', 'openAsset', 'handleAssetAction', 'handleAssetDoubleClick']
const functions = ast.statements.filter(node => ts.isFunctionDeclaration(node) && names.includes(node.name?.text))
assert.equal(functions.length, names.length)
const code = ts.transpileModule(functions.map(node => node.getText(ast)).join('\n'), {
  compilerOptions: { target: ts.ScriptTarget.ES2022 },
}).outputText
const asset = { id: 'server-a', name: 'Server A', host: 'example.test', enableSftp: true }
const settle = () => new Promise(resolve => setImmediate(resolve))

function harness(open) {
  const calls = []
  const closed = []
  const state = {
    reactive,
    batchMode: ref(false), selectedAsset: ref(''), tabs: ref([]),
    activeTabId: ref(''), focusedPane: ref(''), tabContextMenu: ref(null),
    closedPanes: ref({}), openingAssetId: ref(''), lastError: ref(''),
    model: { OpenOptions: class { constructor(options) { Object.assign(this, options) } } },
    OpenSession: async options => {
      calls.push(options)
      return open ? open() : { id: `session-${calls.length}` }
    },
    closeUserSession: async id => { closed.push(id) },
    refresh: async () => {}, reconnectTab: async () => {}, toast: () => {}, errorText: String,
    toggleBatchAsset: id => { state.toggled.push(id) }, toggled: [],
  }
  vm.createContext(state)
  vm.runInContext(code, state)
  return { state, calls, closed }
}

test('two clicks plus double-click open exactly one new session each time', async () => {
  const { state, calls } = harness()
  for (let i = 1; i <= 2; i++) {
    state.handleAssetAction(asset)
    state.handleAssetAction(asset)
    assert.equal(calls.length, i - 1)
    state.handleAssetDoubleClick(asset)
    await settle()
    assert.equal(calls.length, i)
    assert.equal(state.tabs.value.length, i)
    assert.equal(state.focusedPane.value, `session-${i}`)
  }
  assert.notEqual(state.tabs.value[0].panes[0], state.tabs.value[1].panes[0])
})

test('single click selects an unopened server and activates an existing tab without connecting', async () => {
  const { state, calls } = harness()
  state.handleAssetAction(asset)
  assert.equal(state.selectedAsset.value, asset.id)
  assert.equal(calls.length, 0)
  state.handleAssetDoubleClick(asset)
  await settle()
  state.activeTabId.value = 'elsewhere'
  state.handleAssetAction(asset)
  assert.equal(state.activeTabId.value, 'session-1')
  assert.equal(calls.length, 1)
})

test('keyboard activation opens new sessions; batch mode never connects', async () => {
  const { state, calls } = harness()
  state.handleAssetAction(asset, true)
  await settle()
  state.handleAssetAction(asset, true)
  await settle()
  assert.equal(calls.length, 2)
  state.batchMode.value = true
  state.handleAssetAction(asset)
  state.handleAssetDoubleClick(asset)
  state.handleAssetAction(asset, true)
  assert.equal(calls.length, 2)
  assert.deepEqual(state.toggled, [asset.id, asset.id])
})

test('an in-flight connection blocks duplicate opens and closing its tab cleans up the session', async () => {
  let resolve
  const { state, calls, closed } = harness(() => new Promise(done => { resolve = done }))
  state.handleAssetDoubleClick(asset)
  state.handleAssetDoubleClick(asset)
  assert.equal(calls.length, 1)
  state.tabs.value = []
  resolve({ id: 'cancelled-session' })
  await settle()
  assert.deepEqual(closed, ['cancelled-session'])
  assert.equal(state.openingAssetId.value, '')
})

test('both sidebar lists bind double-click and nested action buttons stop it', () => {
  assert.equal(app.match(/@dblclick="handleAssetDoubleClick\(asset\)"/g)?.length, 2)
  assert.match(app, /class="asset-side" @dblclick\.stop @keydown\.stop/)
  assert.equal(app.match(/@keydown\.enter\.prevent="!\$event\.repeat && handleAssetAction\(asset, true\)"/g)?.length, 2)
})


test('session counters react when a pending connection becomes a live pane', async () => {
  let resolve
  const { state } = harness(() => new Promise(done => { resolve = done }))
  const paneCount = computed(() => state.tabs.value.reduce((count, tab) => count + tab.panes.length, 0))
  state.handleAssetDoubleClick(asset)
  assert.equal(paneCount.value, 0)
  resolve({ id: 'ready-session' })
  await settle()
  assert.equal(paneCount.value, 1)
  assert.equal(state.tabs.value[0].connecting, false)
})
