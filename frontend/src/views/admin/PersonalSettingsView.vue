<template>
  <AppLayout>
    <section class="mx-auto max-w-3xl space-y-5">
      <div class="card p-5 sm:p-6">
        <h2 class="font-semibold text-gray-900 dark:text-white">{{ zh ? '异常自动补登' : 'Automatic sign-in recovery' }}</h2>
        <form v-if="automation" class="mt-4 space-y-4 text-sm dark:text-gray-200" @submit.prevent="saveAutomation">
          <label class="flex cursor-pointer items-start gap-2">
            <input v-model="automation.auto_relogin_enabled" data-testid="auto-relogin-enabled" type="checkbox" class="mt-1 h-4 w-4 shrink-0 accent-primary-600" :disabled="savingAutomation" />
            <span>
              <span class="font-medium">{{ zh ? '开启异常自动补登' : 'Enable automatic sign-in recovery' }}</span>
              <span class="mt-1 block text-xs leading-5 text-gray-500 dark:text-gray-400">{{ zh ? '登录失效或 401 后，后台自动续期，必要时使用库存资料重新登录。已封禁、需二验的账号会自动归类。关闭后停止启动自动补登，已开始的任务会完成，手动批量登录仍可用。' : 'After an expired login or 401, renew credentials and sign in using inventory details when needed. Confirmed bans and verification requests are classified automatically. Disabling stops new automatic recovery tasks. Running tasks finish and manual batch login remains available.' }}</span>
            </span>
          </label>
          <div class="flex justify-end">
            <button type="submit" class="btn btn-primary" data-testid="save-automation" :disabled="savingAutomation">{{ t('common.save') }}</button>
          </div>
        </form>
        <p v-else-if="automationFailed" role="alert" class="mt-3 text-sm text-red-600">
          {{ zh ? '未能加载自动补登设置' : 'Could not load automatic sign-in settings' }}
          <button class="underline" @click="loadAutomation">{{ zh ? '重试' : 'Retry' }}</button>
        </p>
      </div>
      <div class="card p-5 sm:p-6">
        <h2 class="font-semibold text-gray-900 dark:text-white">{{ zh ? '自动降智检测' : 'Automatic degradation checks' }}</h2>
        <p class="mt-2 text-sm text-gray-500 dark:text-gray-400">
          {{ zh ? '只检查正在使用或上个周期内有请求的账号。检测后的调度处理遵循本卡片的「降智自动停止调度」设置。' : 'Check accounts with live or recent traffic. Scheduling follows the automatic pause setting in this card.' }}
        </p>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
          <span class="font-medium text-gray-700 dark:text-gray-200">{{ zh ? '检测原理' : 'How it works' }}</span>
          {{ zh ? '通过音频测试判断上游是否支持音频输入。仅在上游明确拒绝音频输入时判为降智，超时、限流等情况不会判为降智。' : 'An audio test checks input support. Only an explicit rejection of audio input counts as degradation. Timeouts and rate limits do not count as degradation.' }}
        </p>
        <form v-if="audio && automation" class="mt-4 space-y-4 text-sm dark:text-gray-200" @submit.prevent="saveAudio">
          <div class="flex flex-wrap items-center gap-3">
            <label class="flex flex-1 cursor-pointer items-center gap-2">
              <input v-model="audio.enabled" data-testid="audio-enabled" type="checkbox" class="h-4 w-4 accent-primary-600" :disabled="savingAudio || savingAutomation" />
              {{ zh ? '开启自动降智检测' : 'Enable automatic degradation checks' }}
            </label>
            <label class="flex items-center gap-2">
              {{ zh ? '每' : 'Every' }}
              <input v-model.number="audio.interval_minutes" data-testid="audio-interval" class="input w-24" type="number" min="1" max="1440" step="1" :disabled="savingAudio || savingAutomation" required />
              {{ zh ? '分钟检测一次' : 'minutes' }}
            </label>
          </div>
          <label class="flex cursor-pointer items-start gap-2">
            <input v-model="automation.pause_on_degraded" data-testid="pause-on-degraded" type="checkbox" class="mt-1 h-4 w-4 shrink-0 accent-primary-600" :disabled="savingAudio || savingAutomation" />
            <span>
              <span class="font-medium">{{ zh ? '降智自动停止调度' : 'Automatically pause degraded accounts' }}</span>
              <span class="mt-1 block text-xs leading-5 text-gray-500 dark:text-gray-400">{{ zh ? '手动、批量或自动检测明确降智时，移入「降智」并停止调度。关闭后仅记录检测结果，已停调的账号仍需手动恢复。' : 'A confirmed manual, batch or automatic check moves the account to Degraded and pauses scheduling. When disabled, checks only save results. Existing pauses need a manual resume.' }}</span>
            </span>
          </label>
          <div class="flex justify-end">
            <button type="submit" class="btn btn-primary" data-testid="save-audio" :disabled="savingAudio || savingAutomation">{{ t('common.save') }}</button>
          </div>
        </form>
        <p v-else-if="audioFailed || automationFailed" role="alert" class="mt-3 text-sm text-red-600">
          {{ zh ? '未能加载降智检测设置' : 'Could not load degradation check settings' }}
          <button class="underline" @click="loadAudio(); loadAutomation()">{{ zh ? '重试' : 'Retry' }}</button>
        </p>
      </div>
      <div class="card p-5 sm:p-6">
        <h2 class="font-semibold text-gray-900 dark:text-white">{{ zh ? '训练数据共享' : 'Training data sharing' }}</h2>
        <form v-if="training" class="mt-4 space-y-4 text-sm dark:text-gray-200" @submit.prevent="saveTraining">
          <label class="flex cursor-pointer items-start gap-2">
            <input v-model="trainingEnabled" data-testid="training-enabled" type="checkbox" class="mt-1 h-4 w-4 shrink-0 accent-primary-600" :disabled="savingTraining" />
            <span>
              <span class="font-medium">{{ zh ? '开启训练数据共享' : 'Enable training data sharing' }}</span>
              <span class="mt-1 block text-xs leading-5 text-gray-500 dark:text-gray-400">
                {{ zh ? '开启后，允许上游将对话数据用于模型训练。也许能有效减少降智率，实际效果尚未验证。仅同步并统计已登录的 OpenAI OAuth 主账号。需二验的账号须手动重新登录成功后才会同步。' : 'Allows the provider to use conversation data for training. Any effect on degradation rates is unverified. Only signed-in primary OpenAI OAuth accounts are counted and synced. Accounts requiring verification must be signed in again manually first.' }}
              </span>
            </span>
          </label>
          <div class="flex flex-wrap items-center justify-between gap-3">
            <span role="status" class="text-xs tabular-nums text-gray-500 dark:text-gray-400">
              {{ zh ? '已确认' : 'Confirmed' }} {{ training.confirmed }} · {{ zh ? '待同步' : 'Pending' }} {{ training.pending }}
              <span v-if="training.failed" class="text-amber-700 dark:text-amber-300">
                · {{ zh ? '未确认' : 'Unconfirmed' }} {{ training.failed }}{{ zh ? '，再次保存可重试' : '. Save to retry.' }}
              </span>
            </span>
            <button type="submit" class="btn btn-primary" data-testid="save-training" :disabled="savingTraining">{{ t('common.save') }}</button>
          </div>
        </form>
        <p v-else-if="trainingFailed" role="alert" class="mt-3 text-sm text-red-600">
          {{ zh ? '未能加载训练数据共享设置' : 'Could not load training settings' }}
          <button class="underline" @click="loadTraining()">{{ zh ? '重试' : 'Retry' }}</button>
        </p>
      </div>
      <div class="card p-5 sm:p-6">
        <h2 class="font-semibold text-gray-900 dark:text-white">{{ zh ? '行情采集间隔' : 'Market sampling interval' }}</h2>
        <p class="mt-2 text-sm text-gray-500 dark:text-gray-400">
          {{ zh ? '后台自动记录账号和接码的报价、库存。关闭页面后仍会采集，手动刷新也会记录。' : 'Prices and stock are recorded in the background, even when the page is closed. Manual refreshes also save a sample.' }}
        </p>
        <form v-if="marketMinutes != null" class="mt-4 flex items-center gap-3 text-sm dark:text-gray-200" @submit.prevent="saveMarket">
          <label class="flex items-center gap-2">
            {{ zh ? '每' : 'Every' }}
            <input v-model.number="marketMinutes" data-testid="market-interval" type="number" step="1" min="1" max="1440"
              class="input !w-24" required :disabled="savingMarket" />
            {{ zh ? '分钟采集一次' : 'minutes' }}
          </label>
          <button class="btn btn-primary ml-auto" type="submit" :disabled="savingMarket" data-testid="save-market">{{ t('common.save') }}</button>
        </form>
        <p v-else-if="marketFailed" role="alert" class="mt-3 text-sm text-red-600">
          {{ zh ? '未能加载行情设置' : 'Could not load market settings' }}
          <button class="underline" @click="loadMarket">{{ zh ? '重试' : 'Retry' }}</button>
        </p>
      </div>
      <div class="card p-5 sm:p-6">
        <h2 class="font-semibold text-gray-900 dark:text-white">{{ zh ? '全局 HTTP 代理' : 'Global HTTP proxy' }}</h2>
        <p class="mt-2 text-sm text-gray-500 dark:text-gray-400">
          {{ zh ? '所有账号共用，长期有效。两项留空并保存即可恢复直连。' : 'Shared by all accounts with no expiry. Clear both fields and save to connect directly.' }}
        </p>
        <form class="mt-4 grid grid-cols-[minmax(0,1fr)_6.5rem] items-end gap-3 sm:grid-cols-[1fr_7rem_auto]" @submit.prevent="saveProxy">
          <label class="text-sm dark:text-gray-200">{{ zh ? '主机' : 'Host' }}
            <input v-model.trim="host" class="input mt-1" autocomplete="off" placeholder="127.0.0.1" maxlength="255"
              :disabled="!proxyReady || savingProxy" :required="!!port" />
          </label>
          <label class="text-sm dark:text-gray-200">{{ zh ? '端口' : 'Port' }}
            <input v-model.number="port" class="input mt-1" type="number" min="1" max="65535" placeholder="7890"
              :disabled="!proxyReady || savingProxy" :required="!!host" />
          </label>
          <button type="submit" class="btn btn-primary" :disabled="!proxyReady || savingProxy">{{ t('common.save') }}</button>
        </form>
        <p v-if="proxyFailed" role="alert" class="mt-2 text-sm text-red-600">{{ zh ? '无法加载代理设置' : 'Could not load proxy' }}
          <button class="underline" @click="loadProxy">{{ zh ? '重试' : 'Retry' }}</button>
        </p>
        <p v-else class="mt-3 text-xs text-gray-500 dark:text-gray-400">
          {{ zh ? '使用本机代理时，直接运行 Lite 请填 127.0.0.1，通过 Docker Desktop 运行请填 host.docker.internal。' : 'For a proxy on this computer, use 127.0.0.1 when running Lite directly or host.docker.internal when running Lite in Docker Desktop.' }}
        </p>
      </div>
      <div class="card p-5 sm:p-6">
        <h2 class="font-semibold text-gray-900 dark:text-white">{{ zh ? '上游请求冷却' : 'Upstream cooldowns' }}</h2>
        <p v-if="failed" role="alert" class="my-3 text-sm text-red-600">{{ zh ? '未能加载冷却设置' : 'Could not load cooldown settings' }}</p>
        <form v-for="item in rows" :key="item.code" class="mt-4 flex flex-wrap items-center gap-3 border-t border-gray-100 pt-4 dark:border-dark-700" @submit.prevent="save(item)">
          <label class="flex flex-1 items-center gap-2 whitespace-nowrap text-sm dark:text-gray-200">
            <input v-model="item.enabled" type="checkbox" class="accent-primary-600" />
            {{ item.code === 429 ? (zh ? '限流' : 'Rate limit') : (zh ? '过载' : 'Overload') }} ({{ item.code }})
          </label>
          <label class="flex items-center gap-2 text-sm dark:text-gray-200">
            <input v-model.number="item.value" class="input w-24" :disabled="!item.enabled" type="number" min="1" step="1" required />
            {{ item.code === 429 ? (zh ? '秒' : 'sec') : (zh ? '分钟' : 'min') }}
          </label>
          <button class="btn btn-primary" type="submit" :disabled="item.saving">{{ t('common.save') }}</button>
        </form>
      </div>
    </section>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useIntervalFn, useStorage } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { workspaceAPI } from '@/api/workspace'
import { accountAudio, type AccountAutomationSettings, type AudioSettings, type TrainingSettings } from '@/api/admin/accountAudio'
import AppLayout from '@/components/layout/AppLayout.vue'
import { getOverloadCooldownSettings, getRateLimit429CooldownSettings, updateOverloadCooldownSettings, updateRateLimit429CooldownSettings } from '@/api/admin/settings'

const { t, locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const app = useAppStore()

const training = ref<TrainingSettings>()
const trainingEnabled = ref(false)
const trainingFailed = ref(false)
const savingTraining = ref(false)
let checkingTraining = false
let trainingVersion = 0

async function loadTraining() {
  if (checkingTraining || savingTraining.value) return
  const version = trainingVersion
  checkingTraining = true
  try {
    const saved = await accountAudio.trainingSettings()
    if (version !== trainingVersion) return
    if (!training.value || trainingEnabled.value === training.value.enabled) trainingEnabled.value = saved.enabled
    training.value = saved
    trainingFailed.value = false
  } catch {
    trainingFailed.value = true
  } finally {
    checkingTraining = false
  }
}

async function saveTraining() {
  if (savingTraining.value || !training.value) return
  savingTraining.value = true
  trainingVersion++
  try {
    training.value = await accountAudio.saveTrainingSettings(trainingEnabled.value)
    trainingEnabled.value = training.value.enabled
    app.showSuccess(zh.value ? '训练数据共享设置已保存' : 'Training settings saved')
  } catch {
    app.showError(zh.value ? '未能保存训练数据共享设置' : 'Could not save training settings')
  } finally {
    savingTraining.value = false
  }
}
onMounted(loadTraining)
useIntervalFn(() => {
  if (!document.hidden && training.value?.pending) void loadTraining()
}, 5000)

const automation = ref<AccountAutomationSettings>()
let savedAutomation: AccountAutomationSettings
const savingAutomation = ref(false)
const automationFailed = ref(false)

async function loadAutomation() {
  automationFailed.value = false
  try {
    const settings = await accountAudio.automationSettings()
    savedAutomation = { ...settings }
    automation.value = settings
  } catch {
    automationFailed.value = true
  }
}

async function saveAutomationSetting(key: keyof AccountAutomationSettings) {
  if (!automation.value) return
  const settings = await accountAudio.saveAutomationSettings({ ...savedAutomation, [key]: automation.value[key] })
  savedAutomation = { ...settings }
  automation.value[key] = settings[key]
}

async function saveAutomation() {
  if (!automation.value || savingAutomation.value) return
  savingAutomation.value = true
  try {
    await saveAutomationSetting('auto_relogin_enabled')
    app.showSuccess(zh.value ? '自动补登设置已保存' : 'Automatic sign-in settings saved')
  } catch {
    app.showError(zh.value ? '未能保存自动补登设置' : 'Could not save automatic sign-in settings')
  } finally {
    savingAutomation.value = false
  }
}

onMounted(loadAutomation)

const audio = ref<AudioSettings>()
const savingAudio = ref(false)
const audioFailed = ref(false)

async function loadAudio() {
  audioFailed.value = false
  try {
    audio.value = await accountAudio.settings()
  } catch {
    audioFailed.value = true
  }
}

async function saveAudio() {
  if (!audio.value || !automation.value || savingAudio.value || savingAutomation.value) return
  savingAudio.value = true
  savingAutomation.value = true
  try {
    audio.value = await accountAudio.save(audio.value.enabled, audio.value.interval_minutes)
    await saveAutomationSetting('pause_on_degraded')
    app.showSuccess(zh.value ? '降智检测设置已保存' : 'Degradation check settings saved')
  } catch {
    app.showError(zh.value ? '未能保存降智检测设置' : 'Could not save degradation check settings')
  } finally {
    savingAudio.value = false
    savingAutomation.value = false
  }
}

onMounted(loadAudio)

const marketMinutes = ref<number>()
const savedMinutes = useStorage('procurement.intervalMinutes', 10)
const savingMarket = ref(false)
const marketFailed = ref(false)
async function loadMarket() {
  marketFailed.value = false
  try {
    marketMinutes.value = (await workspaceAPI.procurementSettings()).interval_minutes
  } catch {
    marketFailed.value = true
  }
}
async function saveMarket() {
  if (marketMinutes.value == null || savingMarket.value) return
  savingMarket.value = true
  try {
    const result = await workspaceAPI.saveProcurementSettings(marketMinutes.value)
    marketMinutes.value = savedMinutes.value = result.interval_minutes
    app.showSuccess(zh.value ? '行情采集间隔已保存' : 'Sampling interval saved')
  } catch {
    app.showError(zh.value ? '未能保存行情采集间隔' : 'Could not save sampling interval')
  } finally {
    savingMarket.value = false
  }
}
onMounted(loadMarket)

type Cooldown = { code: number; enabled: boolean; value: number; saving: boolean }
const rows = ref<Cooldown[]>([])
const failed = ref(false)

const host = ref('')
const port = ref<number | ''>('')
const savingProxy = ref(false)
const proxyReady = ref(false)
const proxyFailed = ref(false)

async function loadProxy() {
  proxyFailed.value = false
  try {
    const endpoint = await workspaceAPI.proxy()
    host.value = endpoint.host
    port.value = endpoint.port || ''
    proxyReady.value = true
  } catch {
    proxyFailed.value = true
  }
}

async function saveProxy() {
  if (!proxyReady.value || savingProxy.value) return
  savingProxy.value = true
  try {
    const result = await workspaceAPI.saveProxy({ host: host.value.trim(), port: Number(port.value) })
    host.value = result.host
    port.value = result.port || ''
    app.showSuccess(zh.value ? '代理设置已保存' : 'Proxy saved')
  } catch {
    app.showError(zh.value ? '保存失败，请检查主机和端口' : 'Could not save. Check host and port.')
  } finally {
    savingProxy.value = false
  }
}

onMounted(loadProxy)

onMounted(async () => {
  try {
    const [rate, overload] = await Promise.all([getRateLimit429CooldownSettings(), getOverloadCooldownSettings()])
    rows.value = [
      { code: 429, enabled: rate.enabled, value: rate.cooldown_seconds, saving: false },
      { code: 529, enabled: overload.enabled, value: overload.cooldown_minutes, saving: false }
    ]
  } catch {
    failed.value = true
  }
})

async function save(item: Cooldown) {
  item.saving = true
  try {
    if (item.code === 429) {
      const result = await updateRateLimit429CooldownSettings({ enabled: item.enabled, cooldown_seconds: item.value })
      item.value = result.cooldown_seconds
    } else {
      const result = await updateOverloadCooldownSettings({ enabled: item.enabled, cooldown_minutes: item.value })
      item.value = result.cooldown_minutes
    }
    app.showSuccess(zh.value ? '已保存' : 'Saved')
  } catch (e) {
    app.showError((e as Error).message || (zh.value ? '保存失败' : 'Could not save'))
  } finally {
    item.saving = false
  }
}
</script>
