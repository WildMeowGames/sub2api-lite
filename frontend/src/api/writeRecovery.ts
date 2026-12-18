import { apiClient } from './client'

export interface WriteMarker {
  trace: string
  action: string
  at: string
  order?: number
  job?: number
}

export interface WriteResult {
  committed: boolean
  id?: number
  order_id?: number
  account_id?: number
  job_id?: number
}

export const writePrefix = 'lite.pending-write.'
export const writeChanged = 'lite-write-changed'
const inFlight = new Set<string>()
const lost = new Map<string, WriteMarker>()
const positive = (id: unknown) => typeof id === 'number' && Number.isSafeInteger(id) && id > 0 ? id : undefined

// Save a read-only lookup key before the POST. Never persist a body that could
// be replayed, an OAuth response, a transaction number, or a buyer profile.
export async function trackWrite<T>(
  trace: string, action: string, order: unknown, job: unknown, post: () => Promise<T>
): Promise<T> {
  const marker = { trace, action, at: new Date().toISOString(), order: positive(order), job: positive(job) }
  const key = writePrefix + trace
  let previous = lost.has(trace)
  inFlight.add(trace)
  try {
    previous ||= localStorage.getItem(key) !== null
    localStorage.setItem(key, JSON.stringify(marker))
  } catch { /* memory only */ }
  try {
    const result = await post()
    dismissWrite(trace)
    return result
  } catch (e) {
    const status = (e as { status?: number })?.status ?? 0
    if (previous || !status || status >= 500 || status === 408) {
      lost.set(trace, marker)
    } else {
      dismissWrite(trace)
    }
    throw e
  } finally {
    inFlight.delete(trace)
    if (lost.has(trace)) window.dispatchEvent(new Event(writeChanged))
  }
}

export function pendingWrites() {
  const entries = new Map(lost)
  try {
    for (let i = 0; i < localStorage.length; i++) {
      const key = localStorage.key(i)
      if (!key?.startsWith(writePrefix)) continue
      try {
        const m: WriteMarker = JSON.parse(localStorage.getItem(key) || 'null')
        if (key !== writePrefix + m.trace || !/^[a-f0-9-]{36}$/i.test(m.trace) ||
          !/^[a-z_]{2,32}$/.test(m.action) || !Number.isFinite(Date.parse(m.at))) continue
        entries.set(m.trace, { trace: m.trace, action: m.action, at: m.at, order: positive(m.order), job: positive(m.job) })
      } catch { /* ignore a damaged marker without hiding other results */ }
    }
  } catch { /* blocked browser storage */ }
  return Array.from(entries.values()).filter(m => !inFlight.has(m.trace)).sort((a, b) => b.at.localeCompare(a.at))
}

export function dismissWrite(trace: string) {
  lost.delete(trace)
  try { localStorage.removeItem(writePrefix + trace) } catch { /* memory only */ }
  window.dispatchEvent(new Event(writeChanged))
}

export async function lookupWrite(marker: WriteMarker) {
  const { data } = await apiClient.get<WriteResult>('/procurement/results/' + marker.trace, {
    params: { action: marker.action, job: marker.job }
  })
  return data
}
