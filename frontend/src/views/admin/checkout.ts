import { bookAPI, type Books, type CheckoutAttempt, type Order } from '@/api/purchaseBook'
import { orderPhase } from './receipt'
import type { PurchaseLimits } from '@/api/workspace'

export interface CheckoutSelection {
  method: string
  quantity: number
  review_trace?: string
  expected_total?: number
  accept_changes: boolean
}

export function latestReview(books: Books | undefined, order: number) {
  const attempt = books?.checkouts?.[order]
  return attempt && attempt.state !== 'not_ordered' ? books?.checkout_reviews?.[attempt.id] : undefined
}

export function checkSelection(o: Order, planned: number | null, method: string, quantity: number,
  limits?: PurchaseLimits, now = Date.now()) {
  const valid = Number.isSafeInteger(quantity) && quantity >= 1 && quantity <= 10000
  const checked = Date.parse(limits?.checked_at ?? '')
  const fresh = now - checked <= 300000 && now - checked >= -60000
  const stock = fresh && ['ready', 'hidden'].includes(limits?.stock?.state ?? '')
  const minimum = stock ? Math.max(1, limits?.minimum ?? 1) : 1
  const maximum = stock ? Math.min(10000, limits?.maximum ?? 10000) : 10000
  const methods = fresh && limits?.payment?.state === 'ready' ? limits.methods ?? [] : []
  const quote = limits?.estimate
  const blocked = !valid ? '请填写 1 至 10000 之间的整数' :
    maximum < minimum ? '目前无可购库存' :
    quantity < minimum || quantity > maximum ? '请选择商家可购范围内的数量' :
    methods.length && !methods.includes(method) ? '原支付方式暂不可用，请重新选择' : ''
  const total = !blocked && stock && methods.includes(method) && o.currency === 'CNY' &&
    !limits?.pending && limits?.trace_id && quote?.progress.state === 'ready' &&
    quote.method === method && quote.quantity === quantity ? quote.total : undefined
  const changed = method !== o.method || quantity !== o.quantity ||
    (total != null && planned != null && total !== planned)
  return { blocked, changed, total, methods, minimum, maximum, fresh }
}

export function purchaseSet(books: Books, order: number) {
  const first = books.purchase_sets?.[order] ?? order
  return {
    first,
    orders: books.orders.filter(o => (books.purchase_sets?.[o.id] ?? o.id) === first)
  }
}

export const deliveryTarget = (o: Order) => o.quantity - (o.cancelled_delivery ?? 0)

export function purchaseProgress(orders: Order[]) {
  return (['account', 'phone'] as const).map(product => {
    const active = orders.filter(o => o.product === product && !['refunded', 'cancelled'].includes(o.status))
    const paid = active.filter(o => o.paid_at)
    const returned = paid.reduce((n, o) => n + (o.cancelled_delivery ?? 0), 0)
    return {
      product,
      planned: active.reduce((n, o) => n + o.quantity, 0),
      paid: paid.reduce((n, o) => n + o.quantity, 0),
      ...(returned ? { returned } : {}),
      delivered: paid.reduce((n, o) => n + o.delivered, 0)
    }
  }).filter(row => row.planned > 0)
}

export const shopURL = (url: string) =>
  /^https:\/\/(?:www\.16688\.(?:com\.cn|store)\/goods\/G\d{1,24}|wzyp\.cn\/item\/[a-zA-Z0-9]{1,32})$/.test(url)

export function pendingTotals(orders: Order[], books: Books) {
  const rows = new Map<string, { method: string; currency: string; count: number; quoted: number; total: number }>()
  for (const o of orders) {
    if ((books.cashier_states?.[o.id] !== 'pending' && orderPhase(o, books.checkouts?.[o.id]) !== 'pending') || o.product === 'fee') continue
    const key = o.method + '-' + o.currency
    const row = rows.get(key) ?? { method: o.method, currency: o.currency, count: 0, quoted: 0, total: 0 }
    row.count++
    const quote = books.quotes?.[o.id]
    if (quote?.total != null && quote.quantity === o.quantity && quote.method === o.method) {
      row.total += quote.total
      row.quoted++
    }
    rows.set(key, row)
  }
  return [...rows.values()]
}

// Obtain a blank window while the click is still active, but only navigate
// once the server has committed the hand-off. Never repeat a lost request.
export async function openCheckout(o: Order, last?: CheckoutAttempt, selection?: CheckoutSelection) {
  if (!shopURL(o.url) || orderPhase(o, last) !== 'pending') throw new Error('请刷新后核对原单')
  const tab = window.open('about:blank', '_blank')
  if (!tab) throw new Error('浏览器拦截了商家窗口，请允许弹出窗口后再试')
  try {
    tab.opener = null
    tab.document.title = '正在保存结算进度…'
    const copied = navigator.clipboard?.writeText(String(selection?.quantity ?? o.quantity)).then(() => true, () => false)
    await bookAPI.save('checkout', { order_id: o.id, previous_checkout: last?.id ?? null, ...selection })
    if (tab.closed) throw new Error('商家窗口已关闭，请核对是否已下单')
    const link = tab.document.createElement('a')
    link.href = o.url
    link.rel = 'noreferrer noopener'
    link.textContent = '前往商家结算'
    tab.document.body.append(link)
    link.click()
    return (await copied) ?? false
  } catch (error) {
    tab.close()
    throw error
  }
}
