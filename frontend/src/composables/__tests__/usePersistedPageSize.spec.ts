import { afterEach, describe, expect, it } from 'vitest'

import { getPersistedPageSize, setPersistedPageSize } from '@/composables/usePersistedPageSize'

describe('usePersistedPageSize', () => {
  afterEach(() => {
    localStorage.clear()
    delete window.__APP_CONFIG__
  })

  it('remembers an explicit choice while it is still an available page size', () => {
    window.__APP_CONFIG__ = {
      table_default_page_size: 20,
      table_page_size_options: [10, 20, 50]
    } as any
    expect(getPersistedPageSize()).toBe(20)
    setPersistedPageSize(50)
    expect(getPersistedPageSize()).toBe(50)
    window.__APP_CONFIG__!.table_page_size_options = [10, 20]
    expect(getPersistedPageSize()).toBe(20)
  })
})
