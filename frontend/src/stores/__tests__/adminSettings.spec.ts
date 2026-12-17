import { beforeEach, describe, expect, it } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useAdminSettingsStore } from '../adminSettings'

beforeEach(() => {
  localStorage.clear()
  setActivePinia(createPinia())
})

describe('local monitoring settings', () => {
  it('initializes locally and handles the monitoring-disabled event', async () => {
    const store = useAdminSettingsStore()
    await store.fetch()
    expect(store.loaded).toBe(true)
    expect(store.loading).toBe(false)
    expect(store.opsMonitoringEnabled).toBe(true)
    window.dispatchEvent(new Event('ops-monitoring-disabled'))
    expect(store.opsMonitoringEnabled).toBe(false)
    expect(localStorage.getItem('ops_monitoring_enabled_cached')).toBe('false')
  })

  it('loads the cached query mode and persists changes', () => {
    localStorage.setItem('ops_query_mode_default_cached', 'raw')
    const store = useAdminSettingsStore()
    expect(store.opsQueryModeDefault).toBe('raw')
    store.setOpsQueryModeDefaultLocal('')
    expect(localStorage.getItem('ops_query_mode_default_cached')).toBe('auto')
  })
})
