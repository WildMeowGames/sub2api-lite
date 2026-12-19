<template>
  <div class="relative" ref="containerRef">
    <button
      type="button"
      :aria-expanded="isOpen" @click="isOpen = !isOpen"
      :class="['date-picker-trigger', isOpen && 'date-picker-trigger-open']"
    >
      <span class="date-picker-icon">
        <Icon name="calendar" size="sm" />
      </span>
      <span class="date-picker-value">
        {{ displayValue }}
      </span>
      <span class="date-picker-chevron">
        <Icon
          name="chevronDown"
          size="sm"
          :class="['transition-transform duration-200', isOpen && 'rotate-180']"
        />
      </span>
    </button>

    <Transition name="date-picker-dropdown">
      <div v-if="isOpen" ref="dropdown" popover="manual" class="date-picker-dropdown" :class="{ precise }">
        <!-- Quick presets -->
        <div class="date-picker-presets">
          <button
            v-for="preset in presets"
            :key="preset" type="button" :aria-pressed="activePreset === preset"
            @click="setDraft(dateRange(preset))"
            :class="['date-picker-preset', activePreset === preset && 'date-picker-preset-active']"
          >
            {{ t('dates.' + labels[preset]) }}
          </button>
        </div>

        <div v-if="!quickOnly" class="date-picker-divider"></div>

        <!-- Custom date range inputs -->
        <div v-if="!quickOnly" class="date-picker-custom">
          <label class="date-picker-field">
            <span class="date-picker-label">{{ t(precise ? 'dates.startTime' : 'dates.startDate') }}</span>
            <input
              :type="precise ? 'datetime-local' : 'date'"
              v-model="localStartDate"
              :max="localEndDate || tomorrow()"
              class="date-picker-input"
              @input="activePreset = null"
            />
          </label>
          <div class="date-picker-separator">
            <Icon name="arrowRight" size="sm" class="text-gray-400" />
          </div>
          <label class="date-picker-field">
            <span class="date-picker-label">{{ t(precise ? 'dates.endTime' : 'dates.endDate') }}</span>
            <input
              :type="precise ? 'datetime-local' : 'date'"
              v-model="localEndDate"
              :min="localStartDate"
              :max="tomorrow()"
              class="date-picker-input"
              @input="activePreset = null"
            />
          </label>
        </div>

        <!-- Apply button -->
        <div class="date-picker-actions">
          <button v-if="allowAll" type="button" class="date-picker-preset mr-auto" @click="apply(dateRange('all'))">{{ t('dates.all') }}</button>
          <span v-if="tooLong" class="mr-2 self-center text-xs text-rose-600">{{ t('dates.maxDays', { n: maxDays }) }}</span>
          <button type="button" @click="apply(draft)" :disabled="!valid || tooLong" class="date-picker-apply disabled:opacity-50">
            {{ t('dates.apply') }}
          </button>
        </div>
      </div>
    </Transition>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import {
  calendarPresets, dateRange, formatDateLocalInput, formatDateTimeLocalInput, rangeBounds, type DateRange
} from '@/utils/dateRange'

const props = defineProps<{
  startDate: string
  endDate: string
  preset?: string | null
  quick?: readonly string[]
  quickOnly?: boolean
  allowAll?: boolean
  precise?: boolean
  maxDays?: number
}>()
const emit = defineEmits<{
  'update:startDate': [value: string]
  'update:endDate': [value: string]
  change: [range: DateRange]
}>()
const { t, locale } = useI18n()
const labels: Record<string, string> = {
  today: 'today', yesterday: 'yesterday', last24Hours: 'last24Hours', '7days': 'last7Days',
  '14days': 'last14Days', '30days': 'last30Days', thisMonth: 'thisMonth', lastMonth: 'lastMonth',
  '1m': 'lastMinute', '5m': 'last5Minutes', '30m': 'last30Minutes', '1h': 'lastHour', '6h': 'last6Hours', '15days': 'last15Days', all: 'all'
}
const presets = computed(() => props.quickOnly ? props.quick : [...calendarPresets, ...(props.quick ?? [])])
const isOpen = ref(false)
const containerRef = ref<HTMLElement>()
const dropdown = ref<HTMLElement>()
const localStartDate = ref('')
const localEndDate = ref('')
const activePreset = ref<string | null>(null)

function tomorrow() {
  const d = new Date()
  d.setDate(d.getDate() + 1)
  return formatDateLocalInput(d) + (props.precise ? 'T23:59' : '')
}

function formatDate(value: string) {
  const d = new Date(value.includes('T') ? value : value + 'T00:00')
  const showTime = value.includes('T')
  return d.toLocaleString(locale?.value === 'zh' ? 'zh-CN' : 'en-US', {
    year: d.getFullYear() === new Date().getFullYear() ? undefined : 'numeric',
    month: 'short', day: 'numeric', hour: showTime ? '2-digit' : undefined, minute: showTime ? '2-digit' : undefined
  })
}

const displayValue = computed(() => {
  if (activePreset.value) return t('dates.' + labels[activePreset.value])
  if (!localStartDate.value || !localEndDate.value) return t('dates.selectDateRange')
  if (localStartDate.value === localEndDate.value) return formatDate(localStartDate.value)
  return formatDate(localStartDate.value) + ' - ' + formatDate(localEndDate.value)
})

function setDraft(range: DateRange) {
  activePreset.value = range.preset
  if (props.precise && range.preset && range.preset !== 'all') {
    const { from, to } = rangeBounds(range)
    localStartDate.value = formatDateTimeLocalInput(Date.parse(from) / 1000)
    localEndDate.value = formatDateTimeLocalInput(Date.parse(to) / 1000)
  } else {
    localStartDate.value = range.startDate
    localEndDate.value = range.endDate
  }
}

function restore() {
  const { startDate, endDate } = props
  const preset = props.preset === undefined ? calendarPresets.find(key => {
    const r = dateRange(key)
    return r.startDate === startDate && r.endDate === endDate
  }) ?? null : props.preset
  setDraft(preset ? dateRange(preset) : { startDate, endDate, preset: null })
}
watch(() => [props.startDate, props.endDate, props.preset], restore, { immediate: true })

const draft = computed(() => activePreset.value ? dateRange(activePreset.value) :
  { startDate: localStartDate.value, endDate: localEndDate.value, preset: null })
const valid = computed(() => {
  const { startDate, endDate } = draft.value
  if (!startDate || !endDate || endDate > tomorrow()) return false
  return props.precise && !activePreset.value ? startDate < endDate : startDate <= endDate
})
const tooLong = computed(() => {
  if (!props.maxDays || !valid.value) return false
  const { from, to } = rangeBounds(draft.value)
  const limit = new Date(from)
  limit.setDate(limit.getDate() + props.maxDays)
  return Date.parse(to) > limit.getTime()
})

function apply(range: DateRange) {
  emit('update:startDate', range.startDate)
  emit('update:endDate', range.endDate)
  emit('change', range)
  isOpen.value = false
}

function position() {
  const panel = dropdown.value
  const anchor = containerRef.value?.querySelector('button')?.getBoundingClientRect()
  if (!panel || !anchor) return
  const left = anchor.left > window.innerWidth / 2 ? anchor.right - panel.offsetWidth : anchor.left
  panel.style.left = Math.max(12, Math.min(left, window.innerWidth - panel.offsetWidth - 12)) + 'px'
  const top = anchor.bottom + panel.offsetHeight + 20 > window.innerHeight && anchor.top > panel.offsetHeight + 12
    ? anchor.top - panel.offsetHeight - 8 : anchor.bottom + 8
  panel.style.top = Math.max(8, Math.min(top, window.innerHeight - panel.offsetHeight - 8)) + 'px'
}

watch(isOpen, async (open, _, onCleanup) => {
  restore()
  if (!open) return
  await nextTick()
  // Keep the picker above scrollable dialogs and dashboard cards.
  if (isOpen.value && dropdown.value?.showPopover && dropdown.value.isConnected) {
    dropdown.value.showPopover()
    position()
    window.addEventListener('scroll', position, true)
    window.addEventListener('resize', position)
    onCleanup(() => {
      window.removeEventListener('scroll', position, true)
      window.removeEventListener('resize', position)
    })
  }
}, { flush: 'post' })

function outside(event: MouseEvent) {
  if (isOpen.value && !containerRef.value?.contains(event.target as Node)) isOpen.value = false
}
function escape(event: KeyboardEvent) {
  if (isOpen.value && event.key === 'Escape') {
    isOpen.value = false
    event.stopPropagation()
  }
}
onMounted(() => {
  document.addEventListener('click', outside)
  document.addEventListener('keydown', escape, true)
})
onUnmounted(() => {
  document.removeEventListener('click', outside)
  document.removeEventListener('keydown', escape, true)
})
</script>

<style scoped>
.date-picker-trigger {
  @apply flex items-center gap-2 whitespace-nowrap;
  @apply rounded-lg px-3 py-2 text-sm;
  @apply bg-white dark:bg-dark-800;
  @apply border border-gray-200 dark:border-dark-600;
  @apply text-gray-700 dark:text-gray-300;
  @apply transition-all duration-200;
  @apply focus:border-primary-500 focus:outline-none focus:ring-2 focus:ring-primary-500/30;
  @apply hover:border-gray-300 dark:hover:border-dark-500;
  @apply cursor-pointer;
}

.date-picker-trigger-open {
  @apply border-primary-500 ring-2 ring-primary-500/30;
}

.date-picker-icon {
  @apply text-gray-400 dark:text-dark-400;
}

.date-picker-value {
  @apply font-medium;
}

.date-picker-chevron {
  @apply text-gray-400 dark:text-dark-400;
}

.date-picker-dropdown {
  @apply absolute left-0 z-[100] mt-2;
  @apply bg-white dark:bg-dark-800;
  @apply rounded-xl;
  @apply border border-gray-200 dark:border-dark-700;
  @apply shadow-lg shadow-black/10 dark:shadow-black/30;
  @apply overflow-hidden;
  @apply w-[320px] p-0;
}

.date-picker-dropdown:popover-open {
  position: fixed;
  inset: auto;
  margin: 0;
  max-height: calc(100vh - 16px);
  overflow: auto;
}
.date-picker-dropdown.precise {
  width: 448px;
}
.date-picker-presets {
  @apply grid grid-cols-2 gap-1 p-2;
}

.date-picker-preset {
  @apply rounded-md px-3 py-1.5 text-xs font-medium;
  @apply text-gray-600 dark:text-gray-400;
  @apply hover:bg-gray-100 dark:hover:bg-dark-700;
  @apply transition-colors duration-150;
}

.date-picker-preset-active {
  @apply bg-primary-100 dark:bg-primary-900/30;
  @apply text-primary-700 dark:text-primary-300;
}

.date-picker-divider {
  @apply border-t border-gray-100 dark:border-dark-700;
}

.date-picker-custom {
  @apply flex items-end gap-2 p-3;
}

.date-picker-field {
  @apply min-w-0 flex-1;
}

.date-picker-label {
  @apply mb-1 block text-left text-xs font-medium text-gray-500 dark:text-gray-400;
}

.date-picker-input {
  @apply w-full rounded-md px-2 py-1.5 text-sm;
  @apply bg-gray-50 dark:bg-dark-700;
  @apply border border-gray-200 dark:border-dark-600;
  @apply text-gray-900 dark:text-gray-100;
  @apply focus:border-primary-500 focus:outline-none focus:ring-2 focus:ring-primary-500/30;
}

.date-picker-input::-webkit-calendar-picker-indicator {
  @apply cursor-pointer opacity-60 hover:opacity-100;
  filter: invert(0.5);
}

.dark .date-picker-input::-webkit-calendar-picker-indicator {
  filter: none;
}

.date-picker-separator {
  @apply flex items-center justify-center pb-1;
}

.date-picker-actions {
  @apply flex justify-end p-2 pt-0;
}

.date-picker-apply {
  @apply rounded-lg px-4 py-1.5 text-sm font-medium;
  @apply bg-primary-600 text-white;
  @apply hover:bg-primary-700;
  @apply transition-colors duration-150;
}

/* Dropdown animation */
.date-picker-dropdown-enter-active,
.date-picker-dropdown-leave-active {
  transition: all 0.2s ease;
}

.date-picker-dropdown-enter-from,
.date-picker-dropdown-leave-to {
  opacity: 0;
  transform: translateY(-8px);
}
</style>
