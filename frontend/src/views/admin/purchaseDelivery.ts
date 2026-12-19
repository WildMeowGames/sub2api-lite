import type { Product } from '@/api/purchaseBook'

const header = /^(?:[=＝【\[\s*]+)?卡密内容(?:[=＝】\]\s*：:]+)?$/u
const instruction = /^(?:使用说明|发货格式|交付格式|卡密格式|格式说明|教程|说明|邮箱----密码----|账[户号]----密码----|帐号----密码----)/u

// Keep the whole delivery line. Never visit a URL or interpret individual fields.
export function parseDelivery(text: string, kind: Product) {
  const items: string[] = []
  const invalidLines: number[] = []
  const lines = text.trim().replace(/^"([\s\S]*)"$/, '$1').split(/\r\n?|\n/).map(line => line.trim())
  const start = lines.findIndex(line => header.test(line)) + 1
  for (let i = start; i < lines.length; i++) {
    const line = lines[i]
    if (!line || header.test(line)) continue
    if (kind === 'account') {
      if (instruction.test(line)) continue
      const columns = line.split('----')
      // Reject hidden ASCII control characters in the pasted delivery line.
      // eslint-disable-next-line no-control-regex
      if (columns.length !== 3 || columns.some(value => !value) || /[\s\x00-\x1f]|-{5}/u.test(line)) {
        if (line.includes('--')) invalidLines.push(i + 1)
        continue
      }
    }
    items.push(line)
  }
  return { items, invalidLines }
}

export function purchaseDestination(id: number) {
  return { path: '/admin/auto-login', query: { order: id } }
}
