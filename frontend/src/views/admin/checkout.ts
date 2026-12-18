import { bookAPI, type Books, type CheckoutAttempt, type Order } from '@/api/purchaseBook'
import { orderPhase } from './receipt'

export const shopURL = (url: string) =>
  /^https:\/\/(?:www\.16688\.(?:com\.cn|store)\/goods\/G\d{1,24}|wzyp\.cn\/item\/[a-zA-Z0-9]{1,32})$/.test(url)

export function pendingTotals(orders: Order[], books: Books) {
  const rows = new Map<string, { method: string; currency: string; count: number; quoted: number; total: number }>()
  for (const o of orders) {
    if (orderPhase(o, books.checkouts?.[o.id]) !== 'pending' || o.product === 'fee') continue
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
export async function openCheckout(o: Order, last?: CheckoutAttempt) {
  if (!shopURL(o.url) || orderPhase(o, last) !== 'pending') throw new Error('请刷新后核对原单')
  const tab = window.open('about:blank', '_blank')
  if (!tab) throw new Error('浏览器拦截了商家窗口，请允许弹出窗口后再试')
  try {
    tab.opener = null
    tab.document.title = '正在保存结算进度…'
    const copied = navigator.clipboard?.writeText(String(o.quantity)).then(() => true, () => false)
    await bookAPI.save('checkout', { order_id: o.id, previous_checkout: last?.id ?? null })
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
