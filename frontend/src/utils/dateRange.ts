/**
 * 格式化为 date 控件值（YYYY-MM-DD，使用本地时间）
 */
export function formatDateLocalInput(date: Date): string {
  if (isNaN(date.getTime())) return ''
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

/**
 * 格式化为 datetime-local 控件值（YYYY-MM-DDTHH:mm，使用本地时间）
 */
export function formatDateTimeLocalInput(timestampSeconds: number | null): string {
  if (!timestampSeconds) return ''
  const date = new Date(timestampSeconds * 1000)
  if (isNaN(date.getTime())) return ''
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  const hours = String(date.getHours()).padStart(2, '0')
  const minutes = String(date.getMinutes()).padStart(2, '0')
  return `${year}-${month}-${day}T${hours}:${minutes}`
}

export interface DateRange {
  startDate: string
  endDate: string
  preset: string | null
}

export const calendarPresets = ['today', 'yesterday', 'last24Hours', '7days', '14days', '30days', 'thisMonth', 'lastMonth']
export const shortPresets = ['5m', '30m', '1h', '6h']
const minutes: Record<string, number> = { '1m': 1, '5m': 5, '30m': 30, '1h': 60, '6h': 360, last24Hours: 1440 }

export function dateRange(preset: string, now = new Date()): DateRange {
  if (preset === 'all') return { startDate: '', endDate: '', preset }
  const start = new Date(now)
  const end = new Date(now)
  if (minutes[preset]) start.setTime(end.getTime() - minutes[preset] * 60_000)
  else if (preset === 'yesterday') {
    start.setDate(start.getDate() - 1)
    end.setDate(end.getDate() - 1)
  } else if (preset === 'thisMonth') start.setDate(1)
  else if (preset === 'lastMonth') {
    end.setDate(0)
    start.setFullYear(end.getFullYear(), end.getMonth(), 1)
  } else if (preset.endsWith('days')) start.setDate(start.getDate() + 1 - parseInt(preset, 10))
  return { startDate: formatDateLocalInput(start), endDate: formatDateLocalInput(end), preset }
}

// Calendar selections include the whole last local day. Explicit clock times
// and rolling periods already have an exclusive upper bound.
export function rangeBounds(range: DateRange, now = new Date()) {
  const { preset } = range
  if (preset && minutes[preset]) {
    return { from: new Date(now.getTime() - minutes[preset] * 60_000).toISOString(), to: now.toISOString() }
  }
  const { startDate, endDate } = preset ? dateRange(preset, now) : range
  if (!startDate || !endDate) return { from: '', to: '' }
  const from = new Date(startDate.includes('T') ? startDate : startDate + 'T00:00')
  const to = new Date(endDate.includes('T') ? endDate : endDate + 'T00:00')
  if (!endDate.includes('T')) to.setDate(to.getDate() + 1)
  return { from: from.toISOString(), to: to.toISOString() }
}

export function opsTimeParams(range: DateRange) {
  const { from, to } = rangeBounds(range)
  return { start_time: from, end_time: to }
}
