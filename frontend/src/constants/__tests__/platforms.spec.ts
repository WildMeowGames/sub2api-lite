import { describe, expect, it } from 'vitest'
import { DEFAULT_PLATFORM } from '@/constants/platforms'
import { platformDisplayName } from '@/constants/platformCatalog'

describe('Lite platform', () => {
  it('uses OpenAI for all accounts and groups', () => {
    expect(DEFAULT_PLATFORM).toBe('openai')
    expect(platformDisplayName(DEFAULT_PLATFORM)).toBe('OpenAI')
  })
})
