import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import vm from 'node:vm'
import test from 'node:test'
import ts from 'typescript'
import { ref } from 'vue'
import { parse } from 'vue/compiler-sfc'

const source = parse(readFileSync(new URL('../src/components/TunnelManager.vue', import.meta.url), 'utf8')).descriptor.scriptSetup.content
const ast = ts.createSourceFile('TunnelManager.ts', source, ts.ScriptTarget.Latest, true)
const names = ['statusFor', 'stateOf', 'applyStatus', 'updateTunnels', 'refreshStatuses', 'saveEditor', 'validate', 'isSocks']
const functions = ast.statements.filter(n => ts.isFunctionDeclaration(n) && names.includes(n.name?.text))
assert.equal(functions.length, names.length)
const code = ts.transpileModule(functions.map(n => n.getText(ast)).join('\n'), { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText
const settle = () => new Promise(resolve => setImmediate(resolve))
function harness() {
 const changed = [], calls = []
 class Model { constructor(value) { Object.assign(this, value) } }
 const state = {
  props:{sessionId:'current'}, selectedAssetId:ref('asset'), statuses:ref([]), loadingStatuses:ref(false),
  localTunnels:ref({}), assets:ref([{id:'asset', tunnels:[]}]), error:ref(''), notice:ref(''),
  saving:ref(false), editing:ref({id:'', type:'localSocks5', bindIp:'127.0.0.1', bindPort:1088, autoStart:true}),
  SOCKS_TYPES:['localSocks5','remoteSocks5'], model:{Tunnel:Model, TunnelInput:Model},
  emit:(type, asset, rules) => changed.push({type,asset,rules}), errorText:String,
  closeEditor:() => { state.editing.value = null },
  Assets:async () => [{id:'asset', tunnels:[{id:'persisted'}]}], TunnelStatuses:async () => [],
  SaveTunnel:async input => { calls.push(input); return {...input.tunnel,id:'saved'} },
  StartTunnel:async (sessionID, tunnelID) => ({sessionID,tunnelID,state:'running'}),
  StopTunnel:async () => {},
 }
 vm.createContext(state); vm.runInContext(code,state)
 return {state,changed,calls}
}

test('refresh reloads persisted rules and notifies parent so reopening uses current data', async () => {
 const {state,changed} = harness()
 await state.refreshStatuses()
 assert.equal(state.localTunnels.value.asset[0].id,'persisted')
 assert.equal(changed[0].asset,'asset')
 assert.equal(changed[0].rules[0].id,'persisted')
})

test('the same tunnel has independent state in two sessions', () => {
 const {state} = harness()
 state.applyStatus({sessionID:'current',tunnelID:'t',state:'running'})
 state.applyStatus({sessionID:'other',tunnelID:'t',state:'error'})
 assert.equal(state.stateOf('t'),'running')
 state.props.sessionId='other'
 assert.equal(state.stateOf('t'),'error')
})

test('rapid repeated submit saves once and synchronizes saved rules', async () => {
 const {state,changed,calls} = harness()
 await Promise.all([state.saveEditor(),state.saveEditor()])
 assert.equal(calls.length,1)
 assert.equal(changed[0].rules[0].id,'saved')
 assert.equal(state.stateOf('saved'),'running')
})

test('save completion stays associated with its original asset and session', async () => {
 const {state,changed} = harness()
 let resolve
 state.SaveTunnel = input => new Promise(done => { resolve = () => done({...input.tunnel,id:'saved'}) })
 const pending = state.saveEditor()
 state.selectedAssetId.value = 'different'
 state.props.sessionId = 'other'
 state.editing.value = {id:'other-editor'}
 resolve(); await pending; await settle()
 assert.equal(changed[0].asset,'asset')
 assert.equal(state.editing.value.id,'other-editor')
 assert.equal(state.statuses.value[0].sessionID,'current')
})
