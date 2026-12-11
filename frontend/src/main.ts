import { createApp } from 'vue'
import App from './App.vue'
import './style.css'
import './workbench.css'
import { ClientLog } from '../wailsjs/go/main/App'
import { hasWailsRuntime } from './lib/api'

function clientLog(level: string, message: string) {
  if (!hasWailsRuntime()) return
  try {
    void ClientLog(level, message).catch(() => {})
  } catch {
    // The standalone Vite preview has no Wails bridge.
  }
}

// Surface frontend failures in the backend log so a broken UI is visible from
// the terminal (and from the smoke test) instead of failing silently.
window.addEventListener('error', (event) => {
  clientLog('error', `${event.message} @ ${event.filename}:${event.lineno}`)
})
window.addEventListener('unhandledrejection', (event) => {
  clientLog('error', `unhandled rejection: ${String(event.reason)}`)
})

createApp(App).mount('#app')
clientLog('info', 'mounted')
