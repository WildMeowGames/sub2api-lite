import { describe, expect, it } from 'vitest'
import { dateRange, rangeBounds } from '../dateRange'

describe('时间范围', () => {
  const now = new Date(2026, 0, 1, 0, 10, 53, 123)
  it('近七天含今天，跨年按本地日历计算', () => {
    expect(dateRange('7days', now)).toEqual({ preset: '7days', startDate: '2025-12-26', endDate: '2026-01-01' })
    expect(dateRange('thisMonth', now).startDate).toBe('2026-01-01')
    expect(dateRange('yesterday', now).endDate).toBe('2025-12-31')
  })

  it('上月取全月，切换月份继续使用保存的预设', () => {
    const range = dateRange('lastMonth', now)
    expect(rangeBounds(range, now)).toEqual({
      from: new Date(2025, 11, 1).toISOString(), to: new Date(2026, 0, 1).toISOString()
    })
    expect(rangeBounds(range, new Date(2024, 2, 31))).toEqual({
      from: new Date(2024, 1, 1).toISOString(), to: new Date(2024, 2, 1).toISOString()
    })
  })

  it.each([['5m', 5], ['30m', 30], ['1h', 60], ['6h', 360], ['last24Hours', 1440]] as const)(
    '%s 从查询时刻滚动计算', (preset, minutes) => {
      const saved = dateRange(preset, new Date(2025, 11, 10))
      expect(rangeBounds(saved, now)).toEqual({
        from: new Date(now.getTime() - minutes * 60_000).toISOString(), to: now.toISOString()
      })
    }
  )

  it('手选昨日和今日包含完整结束日，不会变成滚动 24 小时', () => {
    expect(rangeBounds({ preset: null, startDate: '2025-12-31', endDate: '2026-01-01' }, now)).toEqual({
      from: new Date(2025, 11, 31).toISOString(), to: new Date(2026, 0, 2).toISOString()
    })
  })
  it('手选分钟按本地时间转换一次，不额外延长一天', () => {
    expect(rangeBounds({ preset: null, startDate: '2025-12-31T23:50', endDate: '2026-01-01T00:10' }, now)).toEqual({
      from: new Date(2025, 11, 31, 23, 50).toISOString(), to: new Date(2026, 0, 1, 0, 10).toISOString()
    })
  })
  it('全部时间没有起止限制', () => {
    expect(rangeBounds(dateRange('all'))).toEqual({ from: '', to: '' })
  })
})
