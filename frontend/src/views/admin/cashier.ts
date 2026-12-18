import { bookAPI, type Books, type CashierState, type Order } from '@/api/purchaseBook'

export const cashierLabels: Record<CashierState, string> = {
  browser: '请在商家页面完成购买',
  submitting: '商家正在处理下单请求，请勿重复提交',
  pending: '等待扫码付款',
  syncing: '正在同步商家结果，请勿重复付款',
  unknown: '未收到下单结果，请核对原单',
  manual: '自动同步已暂停，可重新同步本单',
  received: '商家已返回，详情待核对，请勿重复付款',
  paid: '商家已确认付款',
  closed: '商家已关闭订单',
  refunded: '商家已退款'
}

export function cashierState(books: Books | undefined, id: number) {
  const state = books?.cashier_states?.[id]
  if (!state) return
  const receipt = books?.receipts.find(r => r.order_id === id)
  if (receipt && ['paid', 'closed', 'refunded'].includes(receipt.payment_state)) {
    return receipt.payment_state as 'paid' | 'closed' | 'refunded'
  }
  return state
}

export function merchantResult(o: Order, state?: CashierState) {
  if (o.platform !== 'wzyp' || !/^[a-zA-Z0-9_-]{1,128}$/.test(o.merchant_order || '')) return
  if (o.paid_at || state === 'paid' || state === 'received' || state === 'syncing') {
    return 'https://wzyp.cn/order/result/' + o.merchant_order
  }
}

// Reserve the popup in the click handler. If the browser refuses it, don't
// create an order. No merchant data or payment URL is stored in the browser.
export function paymentWindow() {
  const tab = window.open('about:blank', '_blank', 'popup,width=560,height=760')
  if (!tab) throw new Error('请允许弹出付款窗口后重试')
  tab.opener = null
  tab.document.title = '正在打开付款页'
  const note = tab.document.createElement('p')
  note.textContent = '正在核对商家报价并打开付款页，请稍候…'
  note.style.cssText = 'margin:20vh auto;text-align:center;color:#475569;font:15px system-ui'
  tab.document.body.append(note)
  return {
    close: () => tab.close(),
    visit(url: string) {
      if (tab.closed) throw new Error('付款窗口已关闭，可在原单重新打开')
      const dest = new URL(url)
      if (dest.protocol !== 'https:' || dest.username || dest.password || dest.port) throw new Error('商家付款链接无效，请核对原单')
      const link = tab.document.createElement('a')
      link.href = dest.href
      link.rel = 'noopener noreferrer'
      link.textContent = '打开付款页'
      note.replaceChildren(link)
      link.click()
    }
  }
}

export async function reopenPayment(id: number) {
  const popup = paymentWindow()
  try {
    popup.visit((await bookAPI.resumePayment(id)).url)
  } catch (error) {
    popup.close()
    throw error
  }
}
