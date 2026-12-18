import { buildApiUrl } from './url'

type Observation = {
  action: string
  trace: string
  reason: string
  order?: number
  account?: number
  job?: number
  hold?: number
  version?: number
  lines?: number
  fields?: string[]
  duration_ms?: number
}
const prefix = 'lite.diagnostic.'
const sending = new Set<string>()
let reconnect: ReturnType<typeof setTimeout> | undefined
let delay = 2000

// Keep only field names, internal references and fixed reason codes. This
// queue never contains a command payload, clipboard contents or auth values.
export function observeClient(event: Observation) {
  try {
    const id = crypto.randomUUID()
    const key = prefix + id
    const payload = JSON.stringify({ ...event, event: id, at: new Date().toISOString() })
    try {
      localStorage.setItem(key, payload)
    } catch { /* restricted browser storage: try direct delivery */ }
    void send(key, payload)
  } catch { /* diagnostics must not change the outcome of an operation */ }
}

function retry() {
  if (reconnect || !navigator.onLine) return
  reconnect = setTimeout(() => {
    reconnect = undefined
    flushObservations()
  }, delay)
  delay = Math.min(60000, delay * 2)
}

async function send(key: string, payload: string) {
  if (sending.has(key)) return
  sending.add(key)
  try {
    const res = await fetch(buildApiUrl('/activity/observations'), {
      method: 'POST', credentials: 'same-origin', keepalive: true,
      headers: { 'Content-Type': 'application/json', 'X-Lite-Console': '1' },
      signal: AbortSignal.timeout(15000), body: payload
    })
    if (res.status === 400 || res.status === 413 || (res.ok && (await res.json()).code === 0)) {
      localStorage.removeItem(key)
      delay = 2000
    } else retry()
  } catch {
    retry()
  } finally {
    sending.delete(key)
  }
}

export function flushObservations() {
  try {
    const keys = Object.keys(localStorage).filter(key => key.startsWith(prefix))
    for (const key of keys.slice(0, 20)) {
      const data = localStorage.getItem(key)
      if (data) void send(key, data)
    }
    if (keys.length > 20) retry()
  } catch { /* browser storage unavailable */ }
}

export function observeRequestFailure(
  context: Omit<Observation, 'reason'>,
  error: unknown
) {
  const err = error as { status?: number; code?: string }
  if (err?.status !== 0) return // an HTTP response is logged by the server
  observeClient({
    ...context,
    reason: !navigator.onLine ? 'browser_offline' :
      ['ECONNABORTED', 'ETIMEDOUT'].includes(err.code || '') ? 'browser_timeout' : 'browser_network'
  })
}
