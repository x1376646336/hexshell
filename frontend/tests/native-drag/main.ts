import { createApp, h, ref } from 'vue'
import SftpPanel from '../../src/components/SftpPanel.vue'
import TerminalPane from '../../src/components/TerminalPane.vue'
import '../../src/style.css'

const records = ref<string[]>([])
const localDrops = ref(0)
const phases = ref<string[]>([])
for (const kind of ['dragstart', 'dragover', 'drop', 'dragend']) {
  window.addEventListener(kind, () => {
    if (phases.value.at(-1) !== kind) phases.value = [...phases.value.slice(-7), kind]
  }, true)
}

// Only the terminal input sink is mocked; source rows, drag handlers, directory
// selection, xterm paste and Wails' native drag/drop routing are real.
Object.assign(window, { go: { main: { App: {
  ClientLog: async () => {}, ResizeSession: async () => {},
  SyncHistory: async () => [],
  SessionCwd: async (id: string) => id === 'other' ? '/tmp' : '/data/app',
  SftpHome: async () => '/data/app',
  SftpList: async () => ['app.jar', 'start.sh', '中文 name.jar', 'logs'].map((name) => ({
    name, path: `/data/app/${name}`, dir: name === 'logs', symlink: false,
    size: 1234, mode: '-rw-r--r--', modTime: '2026-11-18 12:00:00', linkTarget: '',
  })),
  ReadySession: async (id: string) => setTimeout(() => window.runtime.EventsEmit('session:data', {
    sessionID: id, dataB64: btoa(`${id === 'other' ? '/tmp' : '/data/app'} $ `),
  }), 100),
  WriteSession: async (id: string, payload: string) => {
    const text = new TextDecoder().decode(Uint8Array.from(atob(payload), (c) => c.charCodeAt(0)))
    records.value.push(`${id}: ${JSON.stringify(text)}`)
  },
  BroadcastWrite: async () => { records.value.push('ERROR: broadcast invoked') },
} } } })
window.runtime.OnFileDrop((_x: number, _y: number, paths: string[]) => {
  if (paths?.some(Boolean)) localDrops.value++
}, false)

createApp({ setup: () => () => h('div', { style: 'padding:12px;height:100vh;display:flex;flex-direction:column;gap:8px' }, [
  h('strong', 'Native drag regression — isolated, no SSH commands are executed'),
  h('div', { style: 'display:flex;gap:12px;flex:1;min-height:0' }, [
    h('div', { style: 'flex:1;display:flex;flex-direction:column;min-width:0' },
      ['same', 'other'].map(id => h('div', { style: 'height:50%;min-height:0' }, [
        h('p', `${id}: ${id === 'same' ? '/data/app' : '/tmp'}`),
        h('div', { style: 'height:calc(100% - 50px)' }, [h(TerminalPane, {
          sessionId: id, active: true, broadcastIds: ['same', 'other'],
          onNotice: (s: string) => records.value.push(`ERROR: ${s}`),
        })]),
      ]))),
    h(SftpPanel, { sessionId: 'same', assetId: 'fixture', cwd: '/data/app', style: 'width:500px',
      onError: (s: string) => records.value.push(`ERROR: ${s}`) }),
  ]),
  h('div', `Native local-file events: ${localDrops.value}; DOM: ${phases.value.join(' → ')}`),
  h('pre', { style: 'min-height:80px;max-height:140px;overflow:auto;margin:0' }, records.value.join('\n')),
]) }).mount('#app')
