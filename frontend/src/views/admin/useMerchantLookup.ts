import { computed, onMounted, onScopeDispose, ref, shallowRef, watch, type Ref } from 'vue'
import { workspaceAPI, type PurchaseLimits, type MerchantProgress } from '@/api/workspace'

export function lookupLabel(step?: MerchantProgress) {
  if (step?.reason === 'verification_required') return '需本人验证'
  switch (step?.state) {
    case 'queued': return '排队中'
    case 'checking': return step.attempt && step.attempt > 1 ? '第 ' + step.attempt + ' 次查询' : '查询中…'
    case 'waiting': return '等待商品信息'
    case 'retrying': return step.reason === 'throttled' ? '限流，稍后重试' : '连接中断，自动重试中'
    case 'failed': return step.reason === 'throttled' ? '商家限流' : step.reason === 'timeout' ? '查询超时' : '暂未确认'
    case 'blocked': return '等待重新核对'
    case 'manual': return '商家页核对'
    case 'hidden': return '未公开'
    default: return '查询中…'
  }
}

export function useMerchantLookup(url: string | undefined, method: Ref<string>, quantity: Ref<number>) {
  const limits = shallowRef<PurchaseLimits>()
  const checking = ref(!!url)
  const connection = ref('')
  const cooldown = ref('')
  let timer: number | undefined
  let failures = 0
  let polls = 0
  let active: AbortController | undefined
  let disposed = false
  const confirmed = computed(() => ['ready', 'hidden'].includes(limits.value?.stock?.state ?? '') ? limits.value : undefined)

  const choice = computed(() =>
    ['alipay', 'wechat'].includes(method.value) && Number.isSafeInteger(quantity.value) && quantity.value > 0 && quantity.value <= 10000
      ? { method: method.value, quantity: quantity.value } : undefined
  )
  const total = computed(() => {
    const result = limits.value?.estimate
    return result && result.method === method.value && result.quantity === quantity.value ? result : undefined
  })
  watch(choice, () => {
    if (!url || disposed) return
    active?.abort()
    active = undefined
    window.clearTimeout(timer)
    failures = 0
    checking.value = true
    later(() => read('start'), 300)
  })
  function later(fn: () => void, delay: number) {
    window.clearTimeout(timer)
    timer = window.setTimeout(fn, delay)
  }
  async function read(mode: 'start' | 'poll' | 'retry') {
    if (!url || disposed || active) return
    if (mode !== 'poll') {
      window.clearTimeout(timer)
      polls = 0
      cooldown.value = ''
    }
    checking.value = true
    const request = new AbortController()
    active = request
    try {
      const result = await workspaceAPI.purchaseLimits(url, true, mode, request.signal, choice.value)
      if (disposed || request.signal.aborted) return
      limits.value = result
      failures = 0
      connection.value = ''
      checking.value = !!result.pending
      if (result.pending) {
        // Poll only the local snapshot. The worker owns the upstream retries.
        later(() => read('poll'), Math.min(400 + polls++ * 300, 3000))
      } else {
        const retryAt = result.stock?.retry_at || result.payment?.retry_at || result.estimate?.progress.retry_at
        const remaining = retryAt ? Date.parse(retryAt) - Date.now() : 0
        if (remaining > 0) {
          cooldown.value = new Date(retryAt!).toLocaleTimeString() + ' 后可重试'
          later(() => { cooldown.value = '' }, Math.min(remaining, 2147483647))
        }
      }
    } catch (error) {
      if (disposed || request.signal.aborted) return
      const status = (error as { status?: number }).status
      if (status && status < 500 && status !== 429) {
        checking.value = false
        connection.value = '无法查询，请在商家页核对。'
        return
      }
      failures++
      checking.value = failures <= 3
      connection.value = checking.value ? '连接暂时中断，正在重新连接…' : '暂时连不上 Lite，已保留可见结果。'
      if (checking.value) later(() => read(limits.value ? 'poll' : 'start'), 1000 * 2 ** (failures - 1))
    } finally {
      if (active === request) active = undefined
    }
  }
  function retry() {
    if (checking.value || cooldown.value) return
    failures = 0
    connection.value = ''
    void read('retry')
  }
  function reconnect() {
    if (connection.value && !active) {
      failures = 0
      window.clearTimeout(timer)
      void read(limits.value ? 'poll' : 'start')
    }
  }
  onMounted(() => {
    if (!url) return
    window.addEventListener('online', reconnect)
    void read('start')
  })
  onScopeDispose(() => {
    disposed = true
    window.clearTimeout(timer)
    active?.abort()
    window.removeEventListener('online', reconnect)
  })
  return { limits, confirmed, checking, connection, cooldown, retry, total }
}
