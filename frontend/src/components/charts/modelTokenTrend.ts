import type { TrendDataPoint } from '@/types'

export interface TrendRange {
  preset?: string | null
  granularity: 'hour' | 'day'
  startDate: string
  endDate: string
  rolling: boolean
}

export interface ModelTrendProps extends TrendRange {
  points: TrendDataPoint[]
  generatedAt: string
  showAccountCost?: boolean
}

const pad = (n: number) => String(n).padStart(2, '0')

function bucketKey(date: Date, hourly: boolean) {
  const day = [date.getFullYear(), pad(date.getMonth() + 1), pad(date.getDate())].join('-')
  return hourly ? day + ' ' + pad(date.getHours()) + ':00' : day
}

export function lastDayRange(): TrendRange {
  const now = new Date()
  return {
    startDate: bucketKey(new Date(now.getTime() - 86_400_000), false),
    endDate: bucketKey(now, false),
    granularity: 'hour',
    rolling: true
  }
}

// SQL omits inactive buckets. Keep those gaps on the time axis, including
// the partially used hours at the two ends of a rolling window.
export function trendLabels(props: ModelTrendProps): string[] {
  const hourly = props.granularity === 'hour'
  const now = new Date(props.generatedAt)
  const start = props.rolling ? new Date(now.getTime() - 86_400_000) : new Date(props.startDate + 'T00:00:00')
  const end = props.rolling ? now : new Date(Math.min(now.getTime(), Date.parse(props.endDate + 'T23:59:59')))
  const labels = new Set(props.points.map(point => point.date))
  if (hourly) start.setMinutes(0, 0, 0)
  else start.setHours(0, 0, 0, 0)
  for (const cursor = start; cursor <= end;) {
    labels.add(bucketKey(cursor, hourly))
    if (hourly) cursor.setHours(cursor.getHours() + 1)
    else cursor.setDate(cursor.getDate() + 1)
  }
  return [...labels].sort()
}

export function sumUsage(points: TrendDataPoint[]) {
  let tokens = 0, requests = 0, input = 0, output = 0, read = 0, created = 0
  let cost = 0, actual = 0, account = 0
  for (const p of points) {
    tokens += p.total_tokens
    requests += p.requests
    input += p.input_tokens
    output += p.output_tokens
    read += p.cache_read_tokens
    created += p.cache_creation_tokens
    cost += p.cost
    actual += p.actual_cost
    account += p.account_cost ?? 0
  }
  const prompt = input + read + created
  return { tokens, requests, input, output, read, created, cost, actual, account, hitRate: prompt ? read / prompt : 0 }
}

const palette = ['#0DAD9C', '#5484F3', '#9465DB', '#E9A33B', '#EB668B', '#37BADD', '#7FA848', '#E27649']

export function groupByModel(points: TrendDataPoint[]) {
  const groups = new Map<string, TrendDataPoint[]>()
  for (const point of points) {
    const model = point.model || ''
    const group = groups.get(model)
    if (group) group.push(point)
    else groups.set(model, [point])
  }

  return Array.from(groups, ([name, rows]) => ({
    name,
    totals: sumUsage(rows),
    rows: new Map(rows.map(row => [row.date, row]))
  }))
    .sort((a, b) => b.totals.tokens - a.totals.tokens || a.name.localeCompare(b.name))
    .map((model, index) => ({
      ...model,
      color: palette[index] || 'hsl(' + (index * 137.5 % 360) + ', 60%, 54%)'
    }))
}
