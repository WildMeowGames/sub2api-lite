<template>
  <AppLayout>
    <div class="space-y-4">
        <div class="flex flex-wrap-reverse items-start justify-between gap-3">
          <AccountTableFilters
            v-model:searchQuery="params.search"
            @change="debouncedReload"
            @update:searchQuery="debouncedReload"
          />
          <AccountTableActions
            :loading="loading || refreshingCategory"
            :refresh-label="refreshLabel"
            :refresh-title="zh ? '刷新当前分类和搜索结果中的所有页，检查额度和 401 状态' : 'Check quota and authorization for all matches across pages'"
            @refresh="handleManualRefresh()"
            @create="showCreate = true"
          >
            <template #before>
              <button v-if="failedCount" class="btn btn-secondary text-amber-700" :disabled="loading||refreshingCategory" @click="handleManualRefresh(true)">仅重试失败（{{ failedCount }}）</button>
            </template>
            <template #after>
              <div class="relative" ref="autoRefreshDropdownRef">
                <button class="btn btn-secondary gap-1.5" data-testid="auto-refresh"
                  :aria-expanded="showAutoRefreshDropdown" @click="toggleRefreshMenu">
                  <span v-if="refreshSettings?.enabled" class="h-2 w-2 rounded-full bg-emerald-500"></span>
                  {{ t('admin.accounts.autoRefresh') }}
                  <span v-if="refreshSettings?.enabled">{{ intervalLabel(refreshSettings.interval_minutes) }}</span>
                  <Icon name="chevronDown" size="xs" />
                </button>
                <div v-if="showAutoRefreshDropdown"
                  class="absolute right-0 z-50 mt-2 w-64 rounded-lg border border-gray-200 bg-white p-3 text-sm shadow-lg dark:border-dark-700 dark:bg-dark-800">
                  <template v-if="refreshSettings">
                    <label class="flex cursor-pointer items-center justify-between font-medium">
                      {{ t('admin.accounts.enableAutoRefresh') }}
                      <input type="checkbox" data-testid="auto-refresh-enabled" class="h-4 w-4 accent-primary-600"
                        :checked="refreshSettings.enabled" :disabled="refreshSettingsBusy"
                        @change="saveRefresh(!refreshSettings.enabled, refreshSettings.interval_minutes)" />
                    </label>
                    <p class="my-2 text-xs leading-5 text-gray-500 dark:text-gray-400">
                      {{ zh ? '后台逐个刷新全部账号。每个账号从上次有效检查后单独计时。' : 'All accounts refresh in the background, each timed from its last verified check.' }}
                    </p>
                    <div class="grid grid-cols-3 gap-1.5">
                      <button v-for="minutes in autoRefreshIntervals" :key="minutes" :disabled="refreshSettingsBusy"
                        :data-testid="'refresh-minutes-' + minutes" :aria-pressed="refreshSettings.interval_minutes === minutes"
                        class="rounded-md py-1.5 text-xs font-medium hover:bg-gray-100 dark:hover:bg-dark-700"
                        :class="{ 'bg-primary-50 text-primary-700 dark:bg-primary-900 dark:text-primary-200': refreshSettings.interval_minutes === minutes }"
                        @click="saveRefresh(refreshSettings.enabled, minutes)">{{ intervalLabel(minutes) }}</button>
                    </div>
                  </template>
                  <span v-else-if="refreshSettingsBusy">{{ t('common.loading') }}</span>
                  <button v-else @click="loadRefreshSettings">{{ zh ? '重新读取刷新设置' : 'Reload settings' }}</button>
                </div>
              </div>
              <button type="button" data-testid="audio-batch" class="btn btn-secondary"
                :disabled="audioBatchRunning || loading || !pagination.total || !canBatchTest" :title="zh ? '检测当前筛选中符合条件的账号，含已暂停账号。检出降智后自动暂停调度' : 'Check eligible matches on all pages, including paused accounts. A confirmed degradation result pauses scheduling.'"
                @click="runAudioBatch">
                {{ audioBatchRunning ? (zh ? '检测中 ' : 'Checking ') + audioProgress : (zh ? '一键降智检测' : 'Check for degradation') }}
              </button>

              <!-- More Tools Dropdown -->
              <div class="relative" ref="accountToolsDropdownRef">
                <button
                  ref="accountToolsTriggerRef"
                  @click="toggleAccountToolsDropdown"
                  class="btn btn-secondary px-2 md:px-3"
                  :title="t('admin.accounts.moreActions')"
                  :aria-expanded="showAccountToolsDropdown"
                >
                  <Icon name="more" size="sm" class="md:mr-1.5" />
                  <span class="hidden md:inline">{{ t('admin.accounts.moreActions') }}</span>
                  <Icon name="chevronDown" size="xs" class="ml-1 hidden md:inline" />
                </button>
                <Teleport to="body">
                  <div
                    v-if="showAccountToolsDropdown"
                    class="fixed z-[9999] origin-top-right overflow-hidden rounded-lg border border-gray-200 bg-white shadow-xl dark:border-dark-700 dark:bg-dark-800"
                    :style="accountToolsDropdownStyle"
                    @click.stop
                  >
                    <div class="overflow-y-auto p-2" :style="{ maxHeight: `${accountToolsDropdownPosition.maxHeight}px` }">
                      <div class="px-2 py-2">
                        <div class="text-xs font-semibold uppercase tracking-wide text-gray-400 dark:text-gray-500">
                          {{ t('admin.accounts.dataActions') }}
                        </div>
                      </div>
                      <button class="account-tools-menu-item" @click="showAccountToolsDropdown = false; showRemoved = true">
                        <span class="account-tools-menu-icon bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300"><Icon name="trash" size="sm" /></span>
                        {{ zh ? '移除记录' : 'Removed accounts' }}
                      </button>
                      <button class="account-tools-menu-item" @click="openImportData">
                        <span class="account-tools-menu-icon bg-emerald-50 text-emerald-600 dark:bg-emerald-900/30 dark:text-emerald-300">
                          <Icon name="upload" size="sm" />
                        </span>
                        <span class="flex-1 text-left">{{ t('admin.accounts.dataImport') }}</span>
                      </button>
                      <button class="account-tools-menu-item" @click="openExportDataDialogFromMenu">
                        <span class="account-tools-menu-icon bg-violet-50 text-violet-600 dark:bg-violet-900/30 dark:text-violet-300">
                          <Icon name="download" size="sm" />
                        </span>
                        <span class="flex-1 text-left">
                          {{ selIds.length ? t('admin.accounts.dataExportSelected') : t('admin.accounts.dataExport') }}
                        </span>
                        <span
                          v-if="selIds.length"
                          class="rounded-full bg-primary-100 px-2 py-0.5 text-xs font-medium text-primary-700 dark:bg-primary-900/40 dark:text-primary-300"
                        >
                          {{ t('admin.accounts.selectedCount', { count: selIds.length }) }}
                        </span>
                      </button>

                      <div class="my-2 border-t border-gray-100 dark:border-dark-700"></div>
                      <div class="px-2 py-2">
                        <div class="text-xs font-semibold uppercase tracking-wide text-gray-400 dark:text-gray-500">
                          {{ t('admin.accounts.toolActions') }}
                        </div>
                      </div>
                      <button class="account-tools-menu-item" @click="openErrorPassthrough">
                        <span class="account-tools-menu-icon bg-amber-50 text-amber-600 dark:bg-amber-900/30 dark:text-amber-300">
                          <Icon name="shield" size="sm" />
                        </span>
                        <span class="flex-1 text-left">{{ t('admin.errorPassthrough.title') }}</span>
                      </button>
                      <button class="account-tools-menu-item" @click="openTLSFingerprintProfiles">
                        <span class="account-tools-menu-icon bg-slate-100 text-slate-600 dark:bg-slate-700 dark:text-slate-200">
                          <Icon name="lock" size="sm" />
                        </span>
                        <span class="flex-1 text-left">{{ t('admin.tlsFingerprintProfiles.title') }}</span>
                      </button>
                    </div>
                  </div>
                </Teleport>
              </div>
            </template>
          </AccountTableActions>
        </div>
        <div
          v-if="hasPendingListSync"
          class="mt-2 flex items-center justify-between rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-800 dark:border-amber-700/40 dark:bg-amber-900/20 dark:text-amber-200"
        >
          <span>{{ t('admin.accounts.listPendingSyncHint') }}</span>
          <button
            class="btn btn-secondary px-2 py-1 text-xs"
            @click="syncPendingListChanges"
          >
            {{ t('admin.accounts.listPendingSyncAction') }}
          </button>
        </div>
        <div class="flex flex-wrap items-center gap-3 text-xs text-gray-600 dark:text-gray-300">
          <label class="flex cursor-pointer items-center gap-1.5">
            <input v-model="compactCards" type="checkbox" class="h-4 w-4 rounded accent-primary-600" data-testid="compact-cards" />
            {{ zh ? '简洁模式' : 'Compact mode' }}
          </label>
          <div role="group" :aria-label="zh ? '账号分类' : 'Account categories'" class="flex flex-wrap items-center gap-0.5 border-l border-gray-300 pl-2 dark:border-dark-600">
            <button v-for="[key, cn, en] in visibleCategories" :key="key" type="button"
              :data-testid="'category-' + (key || 'all')" :aria-pressed="params.status === key"
              class="inline-flex h-7 items-center gap-1 rounded-md px-2 font-medium transition-colors"
              :class="params.status === key ? 'bg-white text-primary-700 shadow-sm ring-1 ring-primary-200 dark:bg-dark-700 dark:text-primary-300 dark:ring-primary-800' : 'hover:bg-white/70 dark:hover:bg-dark-700'"
              @click="selectCategory(key)">
              {{ zh ? cn : en }}
              <span v-if="overviewReady" class="tabular-nums opacity-75">{{ (counts[key] || 0) + stockIssueCount(key) }}</span>
            </button>
          </div>
          <div class="ml-auto flex items-center gap-1">
            <select class="rounded-md border border-gray-200 bg-white px-2 py-1.5 text-xs dark:border-dark-700 dark:bg-dark-800"
              :value="sortState.sort_by" :aria-label="zh ? '排序' : 'Sort by'"
              @change="handleSort(($event.target as HTMLSelectElement).value)">
              <option v-for="option in sortOptions" :key="option.key" :value="option.key">{{ option.label }}</option>
            </select>
            <button class="rounded-md p-1.5 hover:bg-gray-100 dark:hover:bg-dark-700" :aria-label="zh ? '切换排序方向' : 'Reverse sort'"
              @click="handleSort(sortState.sort_by, sortState.sort_order === 'asc' ? 'desc' : 'asc')">
              <Icon :name="sortState.sort_order === 'asc' ? 'arrowUp' : 'arrowDown'" size="sm" />
            </button>
          </div>
        </div>
        <AccountBulkActionsBar v-if="selIds.length"
          :selected-ids="selIds"
          :total-results="pagination.total"
          :selecting-all="selectingAllResults"
          :all-results-selected="allResultsSelected"
          @delete="handleBulkDelete"
          @reset-status="handleBulkResetStatus"
          @refresh-token="handleBulkRefreshToken"
          @edit-selected="openBulkEditSelected"
          @edit-filtered="openBulkEditFiltered"
          @clear="clearSelection"
          @select-page="selectPage"
          @select-all-results="handleSelectAllResults"
          @toggle-schedulable="handleBulkToggleSchedulable"
        />
        <div v-if="showAccessStock" class="account-grid">
          <article v-for="row in visibleAccessStock" :key="row.id" class="card space-y-2 p-3 text-sm" data-testid="access-stock">
            <div class="flex items-center justify-between gap-2">
              <strong class="truncate">{{ row.name }}</strong>
              <a class="shrink-0 text-xs text-primary-600 hover:underline" :href="'/usage?view=activity&job=' + row.job_id">操作日志 ↗</a>
            </div>
            <p class="truncate text-xs text-gray-500">{{ row.email }}</p>
            <AccessSnapshot :snapshot="row.snapshot" />
            <div class="flex items-center justify-between gap-2 border-t pt-2 text-xs dark:border-dark-700">
              <a class="truncate text-primary-600 hover:underline" :href="'/admin/auto-login?order=' + row.order_id">{{ row.shop }} · 采购 #{{ row.order_id }}</a>
              <strong class="shrink-0" :title="'购号 ' + money(row.cost, row.currency) + ' ＋ 接码 ' + money(row.phone_cost, row.currency)">合计 {{ money(row.total_cost, row.currency) }}</strong>
            </div>
            <p v-if="row.paid_at" class="text-xs text-gray-500">购入 {{ formatDateTime(row.paid_at) }}</p>
          </article>
        </div>
        <div v-if="accounts.length" class="account-grid" :aria-busy="loading" :inert="loading">
          <AccountCard v-for="row in accounts" :key="row.id" :account="row" :selected="isSelected(row.id)"
            :overview="overview[row.id]" :audio-busy="audioBusy.has(row.id)" @audio="testOne(row.id)" @review="review = row"
            :compact="compactCards" :pending="togglingSchedulable.has(row.id)" :now="now"
            :stats="todayStatsByAccountId[row.id]" :usage="usageBatchByAccountId[row.id]"
            :usage-error="usageBatchErrorByAccountId[row.id]" :usage-loading="!!usageBatchLoadingByAccountId[row.id]"
            @quota-checked="refreshOverview(true)" @query="queueBatchedUsage(row, { force: true })" @updated="handleAccountUpdated" @error="appStore.showError($event)"
            @select="toggleSel(row.id)" @schedule="handleToggleSchedulable(row)" @edit="handleEdit(row)"
            @delete="handleDelete(row)" @more="openMenu(row, $event)" @stats="handleViewStats(row)" @details="overview[row.id]?.deletion || overview[row.id]?.verification ? review = row : detailId = row.id" />
        </div>
        <div v-else-if="loading" class="account-grid" aria-busy="true">
          <div v-for="n in 8" :key="n" :class="compactCards ? 'h-40' : 'h-64'" class="animate-pulse rounded-xl bg-gray-100 dark:bg-dark-800"></div>
        </div>
        <div v-else-if="!showAccessStock" class="card flex flex-col items-center gap-3 px-4 py-16 text-center">
          <Icon name="users" size="lg" class="text-primary-500" />
          <h2 class="font-medium text-gray-900 dark:text-white">{{ filtered ? (zh ? '没有匹配的账号' : 'No matching accounts') : (zh ? '添加第一个 OpenAI 账号' : 'Add your first OpenAI account') }}</h2>
          <div v-if="!filtered" class="flex items-center gap-3">
            <button class="btn btn-secondary" @click="openImportData">{{ t('admin.accounts.dataImport') }}</button>
            <button class="btn btn-primary" @click="showCreate = true">{{ t('admin.accounts.createAccount') }}</button>
          </div>
        </div>
        <RemovedAccounts v-if="showRemoved" @close="showRemoved = false" />
        <AccountReview v-if="review" :account="review" @close="review = null" />
        <BaseDialog :show="!!detail" :title="detail?.name || ''" @close="detailId = null">
          <div v-if="detail" class="space-y-4 text-sm text-gray-700 dark:text-gray-200">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <AccountStatusIndicator :account="detail" @show-temp-unsched="handleShowTempUnsched" />
              <span class="font-mono text-xs text-gray-400">#{{ detail.id }}</span>
            </div>
            <div v-if="canSetTraining(detail)" class="flex items-center justify-between gap-3">
              <span>{{ t('admin.accounts.trainingSharing') }}</span>
              <button class="text-primary-600 hover:underline dark:text-primary-400" @click="trainingAccount = detail">
                {{ t(trainingStatusKey(detail.extra?.privacy_mode)) }}
              </button>
            </div>
            <p v-if="detail.error_message" class="break-words text-xs text-red-600 dark:text-red-400">{{ detail.error_message }}</p>
            <p v-if="accountDisplayEmail(detail)" class="break-all">{{ accountDisplayEmail(detail) }}</p>
            <button class="text-primary-600 hover:underline" @click="review = detail; detailId = null">来源与记录</button>
            <p v-if="detail.notes" class="break-words text-gray-500 dark:text-gray-400">{{ detail.notes }}</p>
            <dl class="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-4 gap-y-3 border-t border-gray-100 pt-4 dark:border-dark-700">
              <dt>{{ t('admin.accounts.columns.todayStats') }}</dt>
              <dd><AccountTodayStatsCell :stats="todayStatsByAccountId[detail.id] ?? null" :loading="todayStatsLoading" :error="todayStatsError" /></dd>
              <dt>{{ t('admin.accounts.columns.lastUsed') }}</dt><dd>{{ formatRelativeTime(detail.last_used_at) }}</dd>
              <dt>{{ t('admin.accounts.columns.createdAt') }}</dt><dd>{{ formatDateTime(detail.created_at) }}</dd>
              <dt>{{ t('admin.accounts.columns.expiresAt') }}</dt><dd>{{ formatExpiresAt(detail.expires_at ?? null) }}</dd>
            </dl>
          </div>
        </BaseDialog>
      <Pagination v-if="pagination.total > 0" :page="pagination.page" :total="pagination.total" :page-size="pagination.page_size" @update:page="handlePageChange" @update:pageSize="handlePageSizeChange" />
    </div>
    <TrainingSharingDialog v-if="trainingAccount" :key="trainingAccount.id" :account="trainingAccount"
      @updated="handleAccountUpdated" @close="trainingAccount = null" />
    <CreateAccountModal :show="showCreate" @close="showCreate = false" @created="handleAccountsCreated" />
    <EditAccountModal :show="showEdit" :account="edAcc" @close="showEdit = false" @updated="handleAccountUpdated" />
    <ReAuthAccountModal :show="showReAuth" :account="reAuthAcc" @close="closeReAuthModal" @reauthorized="handleAccountUpdated" />
    <AccountTestModal :show="showTest" :account="testingAcc" @close="closeTestModal" />
    <AccountStatsModal :show="showStats" :account="statsAcc" @close="closeStatsModal" />
    <ScheduledTestsPanel :show="showSchedulePanel" :account-id="scheduleAcc?.id ?? null" :model-options="scheduleModelOptions" @close="closeSchedulePanel" />
    <AccountActionMenu :show="menu.show" :account="menu.acc" :anchor-rect="menu.anchorRect" @close="menu.show = false" @test="handleTest" @stats="handleViewStats" @schedule="handleSchedule" @duplicate="handleDuplicateAccount" @reauth="handleReAuth" @refresh-token="handleRefresh" @recover-state="handleRecoverState" @reset-quota="handleResetQuota" @set-privacy="handleSetPrivacy" @create-spark-shadow="handleCreateSparkShadow" />
    <ImportDataModal :show="showImportData" @close="showImportData = false" @imported="handleDataImported" />
    <BulkEditAccountModal
      :show="showBulkEdit"
      :account-ids="selIds"
      :selected-platforms="selPlatforms"
      :selected-types="selTypes"
      :target="bulkEditTarget ?? undefined"
      @close="showBulkEdit = false"
      @updated="handleBulkUpdated"
    />
    <TempUnschedStatusModal :show="showTempUnsched" :account="tempUnschedAcc" @close="showTempUnsched = false" @reset="handleTempUnschedReset" />
    <ConfirmDialog :show="showDeleteDialog" :title="t('admin.accounts.deleteAccount')" :message="t('admin.accounts.deleteConfirm', { name: deletingAcc?.name })" :confirm-text="t('common.delete')" :cancel-text="t('common.cancel')" :danger="true" @confirm="confirmDelete" @cancel="showDeleteDialog = false" />
    <ConfirmDialog :show="showCreateShadowDialog" :title="t('admin.accounts.createSparkShadow')" :message="t('admin.accounts.createSparkShadowConfirm', { name: creatingShadowAcc?.name })" @confirm="confirmCreateSparkShadow" @cancel="showCreateShadowDialog = false" />
    <ConfirmDialog :show="showExportDataDialog" :title="t('admin.accounts.dataExport')" :message="t('admin.accounts.dataExportConfirmMessage')" :confirm-text="t('admin.accounts.dataExportConfirm')" :cancel-text="t('common.cancel')" @confirm="handleExportData" @cancel="showExportDataDialog = false">
    </ConfirmDialog>
    <ErrorPassthroughRulesModal :show="showErrorPassthrough" @close="showErrorPassthrough = false" />
    <TLSFingerprintProfilesModal :show="showTLSFingerprintProfiles" @close="showTLSFingerprintProfiles = false" />
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted, onUnmounted, toRaw, watch } from 'vue'
import { useIntervalFn, useStorage } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminAPI } from '@/api/admin'
import { useTableLoader } from '@/composables/useTableLoader'
import { useTableSelection } from '@/composables/useTableSelection'
import AppLayout from '@/components/layout/AppLayout.vue'
import TrainingSharingDialog from '@/components/admin/account/TrainingSharingDialog.vue'
import { canSetTraining, trainingStatusKey } from '@/utils/trainingSharing'
import AccountCard from '@/components/account/AccountCard.vue'
import AccessSnapshot from '@/components/account/AccessSnapshot.vue'
import { money } from '@/api/purchaseBook'
import RemovedAccounts from '@/components/account/RemovedAccounts.vue'
import AccountReview from '@/components/account/AccountReview.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { CreateAccountModal, EditAccountModal, BulkEditAccountModal, TempUnschedStatusModal } from '@/components/account'
import AccountTableActions from '@/components/admin/account/AccountTableActions.vue'
import AccountTableFilters from '@/components/admin/account/AccountTableFilters.vue'
import AccountBulkActionsBar from '@/components/admin/account/AccountBulkActionsBar.vue'
import AccountActionMenu from '@/components/admin/account/AccountActionMenu.vue'
import ImportDataModal from '@/components/admin/account/ImportDataModal.vue'
import ReAuthAccountModal from '@/components/admin/account/ReAuthAccountModal.vue'
import AccountTestModal from '@/components/admin/account/AccountTestModal.vue'
import AccountStatsModal from '@/components/admin/account/AccountStatsModal.vue'
import ScheduledTestsPanel from '@/components/admin/account/ScheduledTestsPanel.vue'
import type { SelectOption } from '@/components/common/Select.vue'
import AccountStatusIndicator from '@/components/account/AccountStatusIndicator.vue'
import AccountTodayStatsCell from '@/components/account/AccountTodayStatsCell.vue'
import Icon from '@/components/icons/Icon.vue'
import ErrorPassthroughRulesModal from '@/components/admin/ErrorPassthroughRulesModal.vue'
import TLSFingerprintProfilesModal from '@/components/admin/TLSFingerprintProfilesModal.vue'
import { overviewCategories, categoryCounts, matchesCategory } from '@/utils/accountOverview'
import { accountAudio, type OverviewRows, type AccessInventory, type RefreshSettings } from '@/api/admin/accountAudio'
import { nameMatcher } from '@/utils/nameSearch'
import { fetchAllAccountIds } from '@/utils/accountSelection'
import { buildAccountUsageRefreshKey } from '@/utils/accountUsageRefresh'
import { formatDateTime, formatRelativeTime } from '@/utils/format'
import { extractApiErrorMessage } from '@/utils/apiError'
import { getFloatingPanelPosition } from '@/utils/floatingPanel'
import type { Account, AccountListItem, AccountPlatform, AccountType, AccountUsageInfo, WindowStats, ClaudeModel } from '@/types'

const { t, locale } = useI18n()
const zh = computed(() => locale.value.startsWith('zh'))
const appStore = useAppStore()

const compactCards = useStorage('account-cards-compact', false)
const review = ref<{ id: number; name: string } | null>(null)
const detailId = ref<number | null>(null)
const trainingAccount = ref<AccountListItem | null>(null)
const now = ref(Date.now())
useIntervalFn(() => { now.value = Date.now() }, 15000)
type AccountBulkEditTarget =
  | {
      mode: 'selected'
      accountIds: number[]
      selectedPlatforms: AccountPlatform[]
      selectedTypes: AccountType[]
    }
  | {
      mode: 'filtered'
      filters: {
        platform?: string
        type?: string
        status?: string
        group?: string
        search?: string
      }
      previewCount: number
      selectedPlatforms: AccountPlatform[]
      selectedTypes: AccountType[]
    }
const selPlatforms = computed<AccountPlatform[]>(() => {
  const platforms = new Set(
    accounts.value
      .filter(a => isSelected(a.id))
      .map(a => a.platform)
  )
  return [...platforms]
})
const selTypes = computed<AccountType[]>(() => {
  const types = new Set(
    accounts.value
      .filter(a => isSelected(a.id))
      .map(a => a.type)
  )
  return [...types]
})
const showCreate = ref(false)
const showEdit = ref(false)
const showImportData = ref(false)
const showExportDataDialog = ref(false)
const showBulkEdit = ref(false)
const bulkEditTarget = ref<AccountBulkEditTarget | null>(null)
const showTempUnsched = ref(false)
const showDeleteDialog = ref(false)
const showCreateShadowDialog = ref(false)
const showReAuth = ref(false)
const showTest = ref(false)
const showStats = ref(false)
const showErrorPassthrough = ref(false)
const showTLSFingerprintProfiles = ref(false)

const handleAccountsCreated = () => { void reload() }

const edAcc = ref<Account | null>(null)
const tempUnschedAcc = ref<Account | null>(null)
const deletingAcc = ref<Account | null>(null)
const creatingShadowAcc = ref<Account | null>(null)
const reAuthAcc = ref<Account | null>(null)
const testingAcc = ref<Account | null>(null)
const statsAcc = ref<Account | null>(null)
const showSchedulePanel = ref(false)
const scheduleAcc = ref<Account | null>(null)
const scheduleModelOptions = ref<SelectOption[]>([])
const togglingSchedulable = reactive(new Set<number>())
const menu = reactive<{show:boolean, acc:Account|null, anchorRect:DOMRect|null}>({ show: false, acc: null, anchorRect: null })
const exportingData = ref(false)

// Account tools dropdown
const showRemoved = ref(false)
const showAccountToolsDropdown = ref(false)
const accountToolsDropdownRef = ref<HTMLElement | null>(null)
const accountToolsTriggerRef = ref<HTMLElement | null>(null)
const accountToolsDropdownPosition = reactive({
  top: null as number | null,
  bottom: null as number | null,
  left: 16,
  width: 320,
  maxHeight: 0
})
const accountToolsDropdownStyle = computed(() => ({
  top: accountToolsDropdownPosition.top == null ? 'auto' : `${accountToolsDropdownPosition.top}px`,
  bottom: accountToolsDropdownPosition.bottom == null ? 'auto' : `${accountToolsDropdownPosition.bottom}px`,
  left: `${accountToolsDropdownPosition.left}px`,
  width: `${accountToolsDropdownPosition.width}px`
}))
// Account filter settings
const ACCOUNT_FILTER_STORAGE_KEY = 'account-filter-values'
type AccountFilterValues = {
  status: string
}
const loadInitialAccountFilterValues = (): AccountFilterValues => {
  const fallback: AccountFilterValues = { status: '' }
  try {
    const raw = localStorage.getItem(ACCOUNT_FILTER_STORAGE_KEY)
    if (!raw) return fallback
    const parsed: unknown = JSON.parse(raw)
    if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return fallback
    const values = parsed as Record<string, unknown>
    const option = (value: unknown, allowed: string[]) => typeof value === 'string' && allowed.includes(value) ? value : ''
    return {
      status: option(values.status, overviewCategories.map(([key]) => key))
    }
  } catch {
    return fallback
  }
}

// Sorting settings
const ACCOUNT_SORT_STORAGE_KEY = 'account-table-sort'
type AccountSortOrder = 'asc' | 'desc'
type AccountSortState = {
  sort_by: string
  sort_order: AccountSortOrder
}
const accountSortChoices = [
  ['remaining_5h', '5h 剩余额度', '5h remaining', 'desc'],
  ['remaining_7d', '7d 剩余额度', '7d remaining', 'desc'],
  ['reset_5h', '5h 重置时间', '5h reset', 'asc'],
  ['reset_7d', '7d 重置时间', '7d reset', 'asc'],
  ['quota_updated', '额度更新时间', 'Quota updated', 'desc'],
  ['audio_checked_at', '降智检测时间', 'Degradation check time', 'desc'],
  ['disabled_at', '暂停时间', 'Paused at', 'desc'],
  ['last_used_at', '最近使用', 'Last used', 'desc'],
  ['priority', '调度优先级', 'Priority', 'asc'],
  ['name', '账号名称', 'Account name', 'asc']
] as const
const sortOptions = computed(() => accountSortChoices.map(([key, cn, en]) => ({ key, label: zh.value ? cn : en })))
const loadInitialAccountSortState = (): AccountSortState => {
  const fallback: AccountSortState = { sort_by: 'name', sort_order: 'asc' }
  try {
    const raw = localStorage.getItem(ACCOUNT_SORT_STORAGE_KEY)
    if (!raw) return fallback
    const parsed = JSON.parse(raw) as { key?: string; order?: string }
    const key = typeof parsed.key === 'string' ? parsed.key : ''
    if (!accountSortChoices.some(([value]) => value === key)) return fallback
    return {
      sort_by: key,
      sort_order: parsed.order === 'desc' ? 'desc' : 'asc'
    }
  } catch {
    return fallback
  }
}
const sortState = reactive<AccountSortState>(loadInitialAccountSortState())

// Auto refresh settings
const showAutoRefreshDropdown = ref(false)
const autoRefreshDropdownRef = ref<HTMLElement | null>(null)
const autoRefreshIntervals = [1, 2, 5, 10, 30, 60]
const refreshSettings = ref<RefreshSettings | null>(null)
const refreshSettingsBusy = ref(false)
const refreshingCategory = ref(false)
const refreshProgress = ref('')
const autoRefreshETag = ref<string | null>(null)
const autoRefreshFetching = ref(false)
const AUTO_REFRESH_SILENT_WINDOW_MS = 15000
const autoRefreshSilentUntil = ref(0)
const hasPendingListSync = ref(false)
const todayStatsByAccountId = ref<Record<string, WindowStats>>({})
const todayStatsLoading = ref(false)
const todayStatsError = ref<string | null>(null)
const todayStatsReqSeq = ref(0)
const pendingTodayStatsRefresh = ref(false)


const usageBatchByAccountId = ref<Record<string, AccountUsageInfo | null>>({})
const usageBatchErrorByAccountId = ref<Record<string, string | null>>({})
const usageBatchLoadingByAccountId = ref<Record<string, boolean>>({})
const usageBatchRequestTokenByAccountId = ref<Record<string, number>>({})
const usageBatchCache = new Map<number, { data: AccountUsageInfo; ts: number; refreshKey: string }>()
const USAGE_BATCH_CACHE_TTL = 5 * 60 * 1000
const pendingUsageBatch = new Map<number, boolean>()
let usageBatchFlushTimer: ReturnType<typeof setTimeout> | null = null
let usageBatchRequestToken = 0

const buildDefaultTodayStats = (): WindowStats => ({
  requests: 0,
  tokens: 0,
  cost: 0,
  standard_cost: 0,
  user_cost: 0
})

const accountSupportsBatchUsage = (account: Account) => account.type === 'oauth'

const setUsageBatchLoading = (accountID: number, loadingState: boolean) => {
  usageBatchLoadingByAccountId.value = {
    ...usageBatchLoadingByAccountId.value,
    [String(accountID)]: loadingState
  }
}

const setUsageBatchState = (accountID: number, usage: AccountUsageInfo | null, error: string | null) => {
  const key = String(accountID)
  usageBatchByAccountId.value = {
    ...usageBatchByAccountId.value,
    [key]: usage
  }
  usageBatchErrorByAccountId.value = {
    ...usageBatchErrorByAccountId.value,
    [key]: error
  }
}

// A single manual query must not force an upstream refresh of unrelated cards.
const flushQueuedUsageBatch = () => {
  usageBatchFlushTimer = null
  const normal: number[] = []
  const forced: number[] = []
  for (const [id, force] of pendingUsageBatch) {
    if (force) forced.push(id)
    else normal.push(id)
  }
  pendingUsageBatch.clear()
  if (normal.length) void loadUsageBatch(normal, false)
  if (forced.length) void loadUsageBatch(forced, true)
}

const loadUsageBatch = async (accountIDs: number[], force: boolean) => {
  const refreshKeys = new Map(accounts.value.map(account => [account.id, buildAccountUsageRefreshKey(account)]))
  const requestTokensByAccount = accountIDs.reduce<Record<string, number>>((acc, accountID) => {
    acc[String(accountID)] = usageBatchRequestTokenByAccountId.value[String(accountID)] ?? 0
    return acc
  }, {})

  try {
    const result = await adminAPI.accounts.getBatchUsage(accountIDs, force)

    const usageMap = result.usage ?? {}
    const errorMap = result.errors ?? {}
    const now = Date.now()
    const nextUsage = { ...usageBatchByAccountId.value }
    const nextErrors = { ...usageBatchErrorByAccountId.value }
    const nextLoading = { ...usageBatchLoadingByAccountId.value }

    for (const accountID of accountIDs) {
      const key = String(accountID)
      if ((usageBatchRequestTokenByAccountId.value[key] ?? 0) !== requestTokensByAccount[key]) {
        continue
      }
      const usage = usageMap[key] ?? null
      if (usage || !errorMap[key]) nextUsage[key] = usage
      nextErrors[key] = errorMap[key] ?? null
      nextLoading[key] = false
      if (usage) {
        usageBatchCache.set(accountID, { data: usage, ts: now, refreshKey: refreshKeys.get(accountID) ?? '' })
      } else {
        usageBatchCache.delete(accountID)
      }
    }

    usageBatchByAccountId.value = nextUsage
    usageBatchErrorByAccountId.value = nextErrors
    usageBatchLoadingByAccountId.value = nextLoading
    if (force || Object.values(usageMap).some(item => item?.error_code === 'unauthenticated')) {
      void refreshOverview(true)
    }
  } catch (error) {
    const nextErrors = { ...usageBatchErrorByAccountId.value }
    const nextLoading = { ...usageBatchLoadingByAccountId.value }
    for (const accountID of accountIDs) {
      const key = String(accountID)
      if ((usageBatchRequestTokenByAccountId.value[key] ?? 0) !== requestTokensByAccount[key]) {
        continue
      }
      nextErrors[key] = 'Failed'
      nextLoading[key] = false
    }
    usageBatchErrorByAccountId.value = nextErrors
    usageBatchLoadingByAccountId.value = nextLoading
    console.error('Failed to load account usage batch:', error)
  }
}

const queueBatchedUsage = (account: Account, options?: { force?: boolean }) => {
  if (!accountSupportsBatchUsage(account)) return

  const force = options?.force === true
  const cacheKey = account.id
  const key = String(cacheKey)

  if (force) {
    usageBatchCache.delete(cacheKey)
  } else {
    const cached = usageBatchCache.get(cacheKey)
    if (cached && cached.refreshKey === buildAccountUsageRefreshKey(account) && Date.now() - cached.ts < USAGE_BATCH_CACHE_TTL) {
      setUsageBatchState(cacheKey, cached.data, null)
      setUsageBatchLoading(cacheKey, false)
      return
    }
  }

  usageBatchErrorByAccountId.value = {
    ...usageBatchErrorByAccountId.value,
    [key]: null
  }
  usageBatchRequestTokenByAccountId.value = {
    ...usageBatchRequestTokenByAccountId.value,
    [key]: ++usageBatchRequestToken
  }
  setUsageBatchLoading(cacheKey, true)
  pendingUsageBatch.set(cacheKey, force || pendingUsageBatch.get(cacheKey) === true)

  if (usageBatchFlushTimer !== null) return
  usageBatchFlushTimer = setTimeout(() => {
    flushQueuedUsageBatch()
  }, 0)
}

const refreshTodayStatsBatch = async () => {
  const accountIDs = accounts.value.map(account => account.id)
  const reqSeq = ++todayStatsReqSeq.value
  if (accountIDs.length === 0) {
    todayStatsByAccountId.value = {}
    todayStatsError.value = null
    todayStatsLoading.value = false
    return
  }

  todayStatsLoading.value = true
  todayStatsError.value = null

  try {
    const result = await adminAPI.accounts.getBatchTodayStats(accountIDs)
    if (reqSeq !== todayStatsReqSeq.value) return
    const serverStats = result.stats ?? {}
    const nextStats: Record<string, WindowStats> = {}
    for (const accountID of accountIDs) {
      const key = String(accountID)
      nextStats[key] = serverStats[key] ?? buildDefaultTodayStats()
    }
    todayStatsByAccountId.value = nextStats
  } catch (error) {
    if (reqSeq !== todayStatsReqSeq.value) return
    todayStatsError.value = 'Failed'
    console.error('Failed to load account today stats:', error)
  } finally {
    if (reqSeq === todayStatsReqSeq.value) {
      todayStatsLoading.value = false
    }
  }
}

const intervalLabel = (minutes: number) => minutes + (zh.value ? ' 分钟' : ' min')

async function loadRefreshSettings() {
  if (refreshSettingsBusy.value) return
  refreshSettingsBusy.value = true
  try {
    refreshSettings.value = await accountAudio.refreshSettings()
  } catch {
    appStore.showError(zh.value ? '读取自动刷新设置失败' : 'Could not read refresh settings')
  } finally {
    refreshSettingsBusy.value = false
  }
}

function toggleRefreshMenu() {
  showAccountToolsDropdown.value = false
  showAutoRefreshDropdown.value = !showAutoRefreshDropdown.value
  if (showAutoRefreshDropdown.value) void loadRefreshSettings()
}

async function saveRefresh(enabled: boolean, minutes: number) {
  if (refreshSettingsBusy.value) return
  refreshSettingsBusy.value = true
  try {
    refreshSettings.value = await accountAudio.saveRefreshSettings(enabled, minutes)
  } catch {
    appStore.showError(zh.value ? '保存自动刷新设置失败' : 'Could not save refresh settings')
  } finally {
    refreshSettingsBusy.value = false
  }
}

const {
  items: accounts,
  loading,
  params,
  pagination,
  load: baseLoad,
  reload: baseReload,
  debouncedReload: baseDebouncedReload,
  handlePageChange: baseHandlePageChange,
  handlePageSizeChange: baseHandlePageSizeChange
} = useTableLoader<AccountListItem, any>({
  fetchFn: adminAPI.accounts.list,
  initialParams: {
    ...loadInitialAccountFilterValues(),
    platform: '',
    search: '',
    lite: '1',
    sort_by: sortState.sort_by,
    sort_order: sortState.sort_order
  }
})

const {
  selectedSet,
  selectedIds: selIds,
  isSelected,
  setSelectedIds,
  toggle: toggleSel,
  clear: clearSelectedIds,
  removeMany: removeSelectedAccounts,
  selectVisible: selectPage,
} = useTableSelection<AccountListItem>({
  rows: accounts,
  getId: (account) => account.id
})

const selectingAllResults = ref(false)
const selectedAllResultIDs = ref<Set<number> | null>(null)
const selectionRequestVersion = ref(0)
const allResultsSelected = computed(() => {
  const snapshot = selectedAllResultIDs.value
  if (!snapshot || snapshot.size === 0 || snapshot.size !== selectedSet.value.size) return false
  return Array.from(snapshot).every(id => selectedSet.value.has(id))
})

const clearSelection = () => {
  selectionRequestVersion.value++
  selectingAllResults.value = false
  selectedAllResultIDs.value = null
  clearSelectedIds()
}

const detail = computed(() => accounts.value.find(a => a.id === detailId.value))
const overview = ref<OverviewRows>({})
const accessStock = ref<AccessInventory[]>([])
const matchingAccessStock = computed(() => {
  const match = nameMatcher(params.search || '')
  return accessStock.value.filter(s => match(s.name, s.email))
})
const stockIssueCount = (key: string) => matchingAccessStock.value.filter(s => s.category === key).length
const visibleAccessStock = computed(() => matchingAccessStock.value.filter(s => s.category === params.status))
const showAccessStock = computed(() => pagination.page === 1 && visibleAccessStock.value.length > 0)
const overviewReady = ref(false)
const counts = computed(() => categoryCounts(overview.value))
// Keep the selected filter visible if the final restriction ends mid-search.
const visibleCategories = computed(() => overviewCategories.filter(([key]) =>
  key !== 'restricted' || counts.value.restricted > 0 || params.status === key))
const audioBatchRunning = ref(false)
const audioProgress = ref('')
const audioBusy = reactive(new Set<number>())
const audioController = new AbortController()
let overviewVersion = 0

function selectCategory(key: string) {
  if (params.status === key) return
  params.status = key
  saveAccountFilterValues()
  clearSelection()
  void reload()
}

const overviewFilters = () => ({ search: params.search })
const canBatchTest = computed(() => !overviewReady.value ||
  Object.values(overview.value).some(row => row.testable && matchesCategory(row, params.status)))

async function refreshOverview(reconcile = false) {
  const version = ++overviewVersion
  try {
    const { rows, access_stock } = await accountAudio.overviewWithAccessStock(overviewFilters())
    if (version !== overviewVersion || audioController.signal.aborted) return
    accessStock.value = access_stock
    overview.value = rows
    overviewReady.value = true
    if (!reconcile || loading.value) return
    const changed = accounts.value.some(row => rows[row.id] && rows[row.id].schedulable !== row.schedulable)
    const category = params.status
    if (category) {
      const total = counts.value[category] || 0
      const missing = accounts.value.filter(row => !rows[row.id] || !matchesCategory(rows[row.id], category))
      if (total !== pagination.total || missing.length) {
        removeSelectedAccounts(missing.map(row => row.id))
        pagination.page = Math.min(pagination.page, Math.max(1, Math.ceil(total / pagination.page_size)))
        await load()
        return
      }
    }
    // A 401 or a successful retry may change the account even on the All tab.
    if (accounts.value.some(row => rows[row.id] && !['verification', 'deleted'].includes(rows[row.id].category) &&
      (rows[row.id].category === 'abnormal') !== (row.status === 'error'))) {
      await load()
      return
    }
    // The overview is cheap to poll. Fetch updated rows only when visible
    // quota windows changed. List and card snapshot reads stay local.
    if (!inAutoRefreshSilentWindow() && accounts.value.some(row =>
      rows[row.id]?.quota_updated && rows[row.id].quota_updated !== row.extra?.codex_usage_updated_at)) {
      await refreshAccountsIncrementally()
      return
    }
    if (changed) accounts.value = accounts.value.map(row => {
      const info = rows[row.id]
      return info && info.schedulable !== row.schedulable ? { ...row, schedulable: info.schedulable } : row
    })
  } catch {
    if (version === overviewVersion) overviewReady.value = false
  }
}

useIntervalFn(() => {
  if (document.hidden || loading.value || audioBatchRunning.value || refreshingCategory.value) return
  void refreshOverview(true)
}, 10000)

async function testOne(id: number, batch = false) {
  if (audioBusy.has(id) || audioController.signal.aborted) return false
  audioBusy.add(id)
  try {
    const result = await accountAudio.check(id, audioController.signal)
    const info = overview.value[id]
    if (info) {
      info.audio = result
      if (result.verdict === 'degraded' && result.reason === 'audio_unsupported') {
        info.schedulable = false
        info.disable_reason = 'degraded'
        if (info.testable) info.category = 'degraded'
        accounts.value = accounts.value.map(row => row.id === id && row.schedulable ? { ...row, schedulable: false } : row)
      }
    }
    return true
  } catch (error) {
    if (!batch && !audioController.signal.aborted) appStore.showError(extractApiErrorMessage(error, zh.value ? '降智检测失败' : 'Degradation check failed'))
    return false
  } finally {
    audioBusy.delete(id)
    if (!batch && !audioController.signal.aborted) void refreshOverview(true)
  }
}

async function runAudioBatch() {
  if (audioBatchRunning.value || loading.value) return
  audioBatchRunning.value = true
  audioProgress.value = ''
  const filters = buildAccountQueryFilters()
  try {
    const rows = await accountAudio.overview(overviewFilters())
    const ids = Object.keys(rows).map(Number).filter(id => matchesCategory(rows[id], filters.status))
    const eligible = ids.filter(id => rows[id]?.testable && !audioBusy.has(id))
    if (!eligible.length) {
      appStore.showInfo(zh.value ? '当前分类没有可检测的账号' : 'No eligible accounts in this view')
      return
    }
    const queue = eligible.values()
    let done = 0
    let failed = 0
    audioProgress.value = '0/' + eligible.length
    async function worker() {
      for (const id of queue) {
        if (audioController.signal.aborted) return
        if (!await testOne(id, true)) failed++
        audioProgress.value = ++done + '/' + eligible.length
      }
    }
    await Promise.all(Array.from({ length: Math.min(3, eligible.length) }, worker))
    if (audioController.signal.aborted) return
    const skipped = ids.length - eligible.length
    const message = zh.value
      ? '降智检测完成 ' + (done - failed) + ' 个，跳过 ' + skipped + ' 个，失败 ' + failed + ' 个'
      : 'Degradation checks completed ' + (done - failed) + ', skipped ' + skipped + ', failed ' + failed
    if (failed) appStore.showWarning(message)
    else appStore.showSuccess(message)
  } catch {
    appStore.showError(zh.value ? '无法读取当前分类的账号' : 'Could not load matching accounts')
  } finally {
    audioBatchRunning.value = false
    if (!audioController.signal.aborted) void refreshOverview(true)
  }
}
const filtered = computed(() => !!(params.search || params.status))
const resetAutoRefreshCache = () => {
  autoRefreshETag.value = null
}

const load = async () => {
  const requestParams = params as any
  hasPendingListSync.value = false
  resetAutoRefreshCache()
  pendingTodayStatsRefresh.value = false
  requestParams.lite = '1'
  await baseLoad()
  await refreshTodayStatsBatch()
}

const reload = async () => {
  hasPendingListSync.value = false
  resetAutoRefreshCache()
  pendingTodayStatsRefresh.value = false
  await baseReload()
  await refreshTodayStatsBatch()
}

const saveAccountFilterValues = () => {
  try {
    localStorage.setItem(ACCOUNT_FILTER_STORAGE_KEY, JSON.stringify({
      status: params.status
    }))
  } catch {
    // Filtering must remain available when browser storage is unavailable.
  }
}

const debouncedReload = () => {
  overviewVersion++
  overviewReady.value = false
  saveAccountFilterValues()
  clearSelection()
  hasPendingListSync.value = false
  resetAutoRefreshCache()
  pendingTodayStatsRefresh.value = true
  baseDebouncedReload()
}

const handlePageChange = (page: number) => {
  hasPendingListSync.value = false
  resetAutoRefreshCache()
  pendingTodayStatsRefresh.value = true
  baseHandlePageChange(page)
}

const handlePageSizeChange = (size: number) => {
  hasPendingListSync.value = false
  resetAutoRefreshCache()
  pendingTodayStatsRefresh.value = true
  baseHandlePageSizeChange(size)
}

const handleSort = (key: string, order: AccountSortOrder = accountSortChoices.find(([value]) => value === key)?.[3] ?? 'asc') => {
  try { localStorage.setItem(ACCOUNT_SORT_STORAGE_KEY, JSON.stringify({ key, order })) } catch { /* optional */ }
  sortState.sort_by = key
  sortState.sort_order = order
  const requestParams = params as any
  requestParams.sort_by = key
  requestParams.sort_order = order
  pagination.page = 1
  hasPendingListSync.value = false
  resetAutoRefreshCache()
  pendingTodayStatsRefresh.value = true
  load()
}

watch(loading, (isLoading, wasLoading) => {
  if (wasLoading && !isLoading) void refreshOverview()
  if (wasLoading && !isLoading && pendingTodayStatsRefresh.value) {
    pendingTodayStatsRefresh.value = false
    refreshTodayStatsBatch().catch((error) => {
      console.error('Failed to refresh account today stats after table load:', error)
    })
  }
})

watch(accounts, (rows) => {
  for (const row of rows) queueBatchedUsage(row)
  const visibleIDs = new Set(rows.map((row) => String(row.id)))
  usageBatchByAccountId.value = Object.fromEntries(
    Object.entries(usageBatchByAccountId.value).filter(([key]) => visibleIDs.has(key))
  )
  usageBatchErrorByAccountId.value = Object.fromEntries(
    Object.entries(usageBatchErrorByAccountId.value).filter(([key]) => visibleIDs.has(key))
  )
  usageBatchLoadingByAccountId.value = Object.fromEntries(
    Object.entries(usageBatchLoadingByAccountId.value).filter(([key]) => visibleIDs.has(key))
  )
  usageBatchRequestTokenByAccountId.value = Object.fromEntries(
    Object.entries(usageBatchRequestTokenByAccountId.value).filter(([key]) => visibleIDs.has(key))
  )
})

const isAnyModalOpen = computed(() => {
  return (
    !!detail.value ||
    !!trainingAccount.value ||
    showCreate.value ||
    showEdit.value ||
    showImportData.value ||
    showExportDataDialog.value ||
    showBulkEdit.value ||
    showTempUnsched.value ||
    showDeleteDialog.value ||
    showReAuth.value ||
    showTest.value ||
    showStats.value ||
    showSchedulePanel.value ||
    showErrorPassthrough.value ||
    showTLSFingerprintProfiles.value
  )
})

const enterAutoRefreshSilentWindow = () => {
  autoRefreshSilentUntil.value = Date.now() + AUTO_REFRESH_SILENT_WINDOW_MS
}

const inAutoRefreshSilentWindow = () => {
  return Date.now() < autoRefreshSilentUntil.value
}

const shouldReplaceAutoRefreshRow = (current: Account, next: Account) => {
  return (
    current.updated_at !== next.updated_at ||
    current.extra?.privacy_mode !== next.extra?.privacy_mode ||
    current.current_concurrency !== next.current_concurrency ||
    current.current_window_cost !== next.current_window_cost ||
    current.active_sessions !== next.active_sessions ||
    current.schedulable !== next.schedulable ||
    current.status !== next.status ||
    current.rate_limit_reset_at !== next.rate_limit_reset_at ||
    current.overload_until !== next.overload_until ||
    current.temp_unschedulable_until !== next.temp_unschedulable_until ||
    buildAccountUsageRefreshKey(current) !== buildAccountUsageRefreshKey(next)
  )
}

const syncAccountRefs = (nextAccount: Account) => {
  if (edAcc.value?.id === nextAccount.id) edAcc.value = nextAccount
  if (reAuthAcc.value?.id === nextAccount.id) reAuthAcc.value = nextAccount
  if (tempUnschedAcc.value?.id === nextAccount.id) tempUnschedAcc.value = nextAccount
  if (deletingAcc.value?.id === nextAccount.id) deletingAcc.value = nextAccount
  if (menu.acc?.id === nextAccount.id) menu.acc = nextAccount
}

const mergeAccountsIncrementally = (nextRows: Account[]) => {
  const currentRows = accounts.value
  const currentByID = new Map(currentRows.map(row => [row.id, row]))
  let changed = nextRows.length !== currentRows.length
  const mergedRows = nextRows.map((nextRow) => {
    const currentRow = currentByID.get(nextRow.id)
    if (!currentRow) {
      changed = true
      return nextRow
    }
    if (shouldReplaceAutoRefreshRow(currentRow, nextRow)) {
      changed = true
      syncAccountRefs(nextRow)
      return nextRow
    }
    return currentRow
  })
  if (!changed) {
    for (let i = 0; i < mergedRows.length; i += 1) {
      if (mergedRows[i].id !== currentRows[i]?.id) {
        changed = true
        break
      }
    }
  }
  if (changed) {
    accounts.value = mergedRows
  }
}

const refreshAccountsIncrementally = async () => {
  if (autoRefreshFetching.value) return
  autoRefreshFetching.value = true
  const query = JSON.stringify([pagination.page, pagination.page_size, params])
  try {
    const result = await adminAPI.accounts.listWithEtag(
      pagination.page,
      pagination.page_size,
      toRaw(params),
      { etag: autoRefreshETag.value }
    )

    if (loading.value || audioController.signal.aborted || query !== JSON.stringify([pagination.page, pagination.page_size, params])) return
    if (result.etag) {
      autoRefreshETag.value = result.etag
    }
    if (!result.notModified && result.data) {
      pagination.total = result.data.total || 0
      pagination.pages = result.data.pages || 0
      mergeAccountsIncrementally(result.data.items || [])
      hasPendingListSync.value = false
    }

    await refreshTodayStatsBatch()
  } catch (error) {
    console.error('Auto refresh failed:', error)
  } finally {
    autoRefreshFetching.value = false
  }
}

// 新账号在后台同步共享选项。仅在本页有待同步记录时短暂刷新，避免逐账号轮询。
watch(
  () => accounts.value.filter(a => a.extra?.privacy_mode === 'training_pending').map(a => a.id).join(','),
  (ids, _, onCleanup) => {
    if (!ids) return
    let attempts = 0
    const timer = window.setInterval(() => {
      if (++attempts >= 6) window.clearInterval(timer)
      if (!document.hidden && !isAnyModalOpen.value && !loading.value) void refreshAccountsIncrementally()
    }, 3000)
    onCleanup(() => window.clearInterval(timer))
  }
)

const refreshLabel = computed(() => {
  if (refreshingCategory.value) return (zh.value ? '刷新中 ' : 'Checking ') + refreshProgress.value
  if (params.search) return zh.value ? '刷新搜索结果' : 'Refresh matches'
  const category = overviewCategories.find(([key]) => key === params.status) ?? overviewCategories[0]
  return zh.value ? '刷新' + category[1] : 'Refresh ' + category[2]
})

const canRetry = (o: OverviewRows[number]) => !!o.quota_error && !['401','forbidden'].includes(o.quota_error) && o.refreshable
const failedCount=computed(()=>Object.values(overview.value).filter(o=>canRetry(o)&&matchesCategory(o,params.status)).length)
const handleManualRefresh = async (failedOnly=false) => {
  if (loading.value || refreshingCategory.value) return
  refreshingCategory.value = true
  refreshProgress.value = ''
  const category = params.status
  try {
    // Freeze membership before the first request can move a row to another tab.
    const rows = await accountAudio.overview(overviewFilters())
    const ids = Object.keys(rows).map(Number).filter(id => rows[id].refreshable && matchesCategory(rows[id], category) && (!failedOnly || canRetry(rows[id])))
    if (!ids.length) {
      appStore.showInfo(zh.value ? '当前没有可刷新额度的账号' : 'No matching accounts support quota checks')
      return
    }
    let failed = 0
    let unauthorized = 0
    refreshProgress.value = '0/' + ids.length
    for (let i = 0; i < ids.length; i += 6) {
      if (audioController.signal.aborted) return
      const latest=failedOnly?await accountAudio.overview(overviewFilters()):rows
      const batch = ids.slice(i, i + 6).filter(id=>!failedOnly || (latest[id]&&canRetry(latest[id])&&matchesCategory(latest[id],category)))
      if(!batch.length)continue
      try {
        const result = await adminAPI.accounts.getBatchUsage(batch, true)
        for (const id of batch) {
          const usage = result.usage?.[id]
          if (usage?.error_code === 'unauthenticated') unauthorized++
          else if (!usage || usage.error_code || result.errors?.[id]) failed++
        }
      } catch {
        failed += batch.length
      }
      for (const id of batch) usageBatchCache.delete(id)
      refreshProgress.value = (i + batch.length) + '/' + ids.length
    }
    if (audioController.signal.aborted) return
    const message = zh.value
      ? '已检查 ' + ids.length + ' 个账号，401 异常 ' + unauthorized + ' 个，查询失败 ' + failed + ' 个'
      : 'Checked ' + ids.length + ' accounts, 401 errors ' + unauthorized + ', failed ' + failed
    if (failed || unauthorized) appStore.showWarning(message)
    else appStore.showSuccess(message)
  } catch {
    appStore.showError(zh.value ? '无法读取当前分类的账号' : 'Could not load matching accounts')
  } finally {
    if (!audioController.signal.aborted && !loading.value) {
      await refreshOverview(true)
      if (!audioController.signal.aborted && !loading.value) await load()
    }
    refreshingCategory.value = false
  }
}

const closeAccountToolsDropdown = () => {
  showAccountToolsDropdown.value = false
}

const updateAccountToolsDropdownPosition = () => {
  const trigger = accountToolsTriggerRef.value
  if (!trigger) return

  const position = getFloatingPanelPosition(
    trigger.getBoundingClientRect(),
    document.documentElement.clientWidth || window.innerWidth,
    window.innerHeight
  )
  Object.assign(accountToolsDropdownPosition, position)
}

const toggleAccountToolsDropdown = () => {
  const nextVisible = !showAccountToolsDropdown.value
  showAutoRefreshDropdown.value = false
  if (nextVisible) updateAccountToolsDropdownPosition()
  showAccountToolsDropdown.value = nextVisible
}

const openImportData = () => {
  closeAccountToolsDropdown()
  showImportData.value = true
}

const openExportDataDialogFromMenu = () => {
  closeAccountToolsDropdown()
  openExportDataDialog()
}

const openErrorPassthrough = () => {
  closeAccountToolsDropdown()
  showErrorPassthrough.value = true
}

const openTLSFingerprintProfiles = () => {
  closeAccountToolsDropdown()
  showTLSFingerprintProfiles.value = true
}

const syncPendingListChanges = async () => {
  hasPendingListSync.value = false
  await load()
}

function accountDisplayEmail(row: any): string {
  return row.extra?.email_address || row.extra?.email || row.credentials?.email || row.parent_email || ''
}

const accountDetailLoading = new Set<number>()
const loadAccountDetails = async (account: Pick<AccountListItem, 'id'>): Promise<Account | null> => {
  if (accountDetailLoading.has(account.id)) return null
  accountDetailLoading.add(account.id)
  try {
    return await adminAPI.accounts.getById(account.id)
  } catch (error) {
    console.error('Failed to load account details:', error)
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
    return null
  } finally {
    accountDetailLoading.delete(account.id)
  }
}

const handleEdit = async (a: AccountListItem) => {
  const account = await loadAccountDetails(a)
  if (!account) return
  edAcc.value = account
  showEdit.value = true
}
const openMenu = (a: Account, e: MouseEvent) => {
  menu.acc = a
  const target = e.currentTarget as HTMLElement
  menu.anchorRect = target.getBoundingClientRect()
  menu.show = true
}
const handleBulkDelete = async () => {
  const accountIds = [...selIds.value]
  if (!confirm(t('admin.accounts.bulkActions.confirmDelete', { count: accountIds.length }))) return
  try {
    const result = await adminAPI.accounts.batchDelete(accountIds)
    if (result.failed > 0) {
      appStore.showError(t('admin.accounts.bulkActions.partialSuccess', {
        success: result.success,
        failed: result.failed
      }))
      setSelectedIds(result.failed_ids?.length ? result.failed_ids : accountIds)
    } else {
      appStore.showSuccess(t('admin.accounts.bulkActions.deleteSuccess', { count: result.success }))
      clearSelection()
    }
    await reload()
  } catch (error) {
    console.error('Failed to bulk delete accounts:', error)
    appStore.showError(String(error))
  }
}
const handleBulkResetStatus = async () => {
  if (!confirm(t('common.confirm'))) return
  try {
    const result = await adminAPI.accounts.batchClearError(selIds.value)
    if (result.failed > 0) {
      appStore.showError(t('admin.accounts.bulkActions.partialSuccess', { success: result.success, failed: result.failed }))
    } else {
      appStore.showSuccess(t('admin.accounts.bulkActions.resetStatusSuccess', { count: result.success }))
      clearSelection()
    }
    reload()
  } catch (error) {
    console.error('Failed to bulk reset status:', error)
    appStore.showError(String(error))
  }
}
const handleBulkRefreshToken = async () => {
  if (!confirm(t('common.confirm'))) return
  const accountIds = [...selIds.value]
  try {
    const result = await adminAPI.accounts.batchRefresh(accountIds)
    if (result.failed > 0) {
      appStore.showError(t('admin.accounts.bulkActions.partialSuccess', { success: result.success, failed: result.failed }))
      const failedIds = result.errors?.map(error => error.account_id) ?? []
      setSelectedIds(failedIds.length > 0 ? failedIds : accountIds)
    } else {
      appStore.showSuccess(t('admin.accounts.bulkActions.refreshTokenSuccess', { count: result.success }))
      clearSelection()
    }
    reload()
  } catch (error) {
    console.error('Failed to bulk refresh token:', error)
    appStore.showError(String(error))
  }
}
const updateSchedulableInList = (accountIds: number[], schedulable: boolean) => {
  if (accountIds.length === 0) return
  const idSet = new Set(accountIds)
  accounts.value = accounts.value.map((account) => (idSet.has(account.id) ? { ...account, schedulable } : account))
  void refreshOverview(true)
}
const normalizeBulkSchedulableResult = (
  result: {
    success?: number
    failed?: number
    success_ids?: number[]
    failed_ids?: number[]
    results?: Array<{ account_id: number; success: boolean }>
  },
  accountIds: number[]
) => {
  const responseSuccessIds = Array.isArray(result.success_ids) ? result.success_ids : []
  const responseFailedIds = Array.isArray(result.failed_ids) ? result.failed_ids : []
  if (responseSuccessIds.length > 0 || responseFailedIds.length > 0) {
    return {
      successIds: responseSuccessIds,
      failedIds: responseFailedIds,
      successCount: typeof result.success === 'number' ? result.success : responseSuccessIds.length,
      failedCount: typeof result.failed === 'number' ? result.failed : responseFailedIds.length,
      hasIds: true,
      hasCounts: true
    }
  }

  const results = Array.isArray(result.results) ? result.results : []
  if (results.length > 0) {
    const successIds = results.filter(item => item.success).map(item => item.account_id)
    const failedIds = results.filter(item => !item.success).map(item => item.account_id)
    return {
      successIds,
      failedIds,
      successCount: typeof result.success === 'number' ? result.success : successIds.length,
      failedCount: typeof result.failed === 'number' ? result.failed : failedIds.length,
      hasIds: true,
      hasCounts: true
    }
  }

  const hasExplicitCounts = typeof result.success === 'number' || typeof result.failed === 'number'
  const successCount = typeof result.success === 'number' ? result.success : 0
  const failedCount = typeof result.failed === 'number' ? result.failed : 0
  if (hasExplicitCounts && failedCount === 0 && successCount === accountIds.length && accountIds.length > 0) {
    return {
      successIds: accountIds,
      failedIds: [],
      successCount,
      failedCount,
      hasIds: true,
      hasCounts: true
    }
  }

  return {
    successIds: [],
    failedIds: [],
    successCount,
    failedCount,
    hasIds: false,
    hasCounts: hasExplicitCounts
  }
}
const handleBulkToggleSchedulable = async (schedulable: boolean) => {
  const accountIds = [...selIds.value]
  try {
    const result = await adminAPI.accounts.bulkUpdate(accountIds, { schedulable })
    const { successIds, failedIds, successCount, failedCount, hasIds, hasCounts } = normalizeBulkSchedulableResult(result, accountIds)
    if (!hasIds && !hasCounts) {
      appStore.showError(t('admin.accounts.bulkSchedulableResultUnknown'))
      setSelectedIds(accountIds)
      load().catch((error) => {
        console.error('Failed to refresh accounts:', error)
      })
      return
    }
    if (successIds.length > 0) {
      updateSchedulableInList(successIds, schedulable)
    }
    if (successCount > 0 && failedCount === 0) {
      const message = schedulable
        ? t('admin.accounts.bulkSchedulableEnabled', { count: successCount })
        : t('admin.accounts.bulkSchedulableDisabled', { count: successCount })
      appStore.showSuccess(message)
    }
    if (failedCount > 0) {
      const message = hasCounts || hasIds
        ? t('admin.accounts.bulkSchedulablePartial', { success: successCount, failed: failedCount })
        : t('admin.accounts.bulkSchedulableResultUnknown')
      appStore.showError(message)
      setSelectedIds(failedIds.length > 0 ? failedIds : accountIds)
    } else {
      if (hasIds) clearSelection()
      else setSelectedIds(accountIds)
    }
  } catch (error) {
    console.error('Failed to bulk toggle schedulable:', error)
    appStore.showError(t('common.error'))
  }
}
const handleSelectAllResults = async () => {
  if (selectingAllResults.value || pagination.total === 0) return

  const requestVersion = ++selectionRequestVersion.value
  const filters = buildAccountQueryFilters()
  selectingAllResults.value = true
  try {
    const ids = await fetchAllAccountIds(
      (page, pageSize, requestFilters) => adminAPI.accounts.list(page, pageSize, requestFilters),
      filters
    )
    if (requestVersion !== selectionRequestVersion.value) return

    setSelectedIds(ids)
    selectedAllResultIDs.value = new Set(ids)
  } catch (error) {
    if (requestVersion !== selectionRequestVersion.value) return
    console.error('Failed to select all account results:', error)
    appStore.showError(t('admin.accounts.bulkActions.selectAllFailed'))
  } finally {
    if (requestVersion === selectionRequestVersion.value) {
      selectingAllResults.value = false
    }
  }
}

const collectSelectionMetadata = (rows: Account[]) => {
  const selectedPlatforms = Array.from(new Set(rows.map(account => account.platform)))
  const selectedTypes = Array.from(new Set(rows.map(account => account.type)))
  return { selectedPlatforms, selectedTypes }
}

const openBulkEditSelected = () => {
  bulkEditTarget.value = {
    mode: 'selected',
    accountIds: [...selIds.value],
    selectedPlatforms: [...selPlatforms.value],
    selectedTypes: [...selTypes.value]
  }
  showBulkEdit.value = true
}

const openBulkEditFiltered = async () => {
  const filters = buildAccountQueryFilters()
  const preview = await adminAPI.accounts.list(1, 100, filters)
  const { selectedPlatforms, selectedTypes } = collectSelectionMetadata(preview.items)
  bulkEditTarget.value = {
    mode: 'filtered',
    filters,
    previewCount: preview.total,
    selectedPlatforms,
    selectedTypes
  }
  showBulkEdit.value = true
}

const handleBulkUpdated = () => {
  showBulkEdit.value = false
  bulkEditTarget.value = null
  clearSelection()
  reload()
}
const handleDataImported = () => { showImportData.value = false; reload() }
const buildAccountQueryFilters = () => ({
  platform: params.platform || '',
  status: params.status || '',
  search: params.search || '',
  sort_by: sortState.sort_by,
  sort_order: sortState.sort_order
})
const accountMatchesCurrentFilters = (account: Account) => {
  const filters = buildAccountQueryFilters()
  if (filters.platform && account.platform !== filters.platform) return false
  const search = String(filters.search || '').trim().toLowerCase()
  if (search && !nameMatcher(search)(account.name, accountDisplayEmail(account))) return false
  return true
}
const mergeRuntimeFields = (oldAccount: Account, updatedAccount: Account): Account => ({
  ...updatedAccount,
  current_concurrency: updatedAccount.current_concurrency ?? oldAccount.current_concurrency,
  current_window_cost: updatedAccount.current_window_cost ?? oldAccount.current_window_cost,
  active_sessions: updatedAccount.active_sessions ?? oldAccount.active_sessions
})

const syncPaginationAfterLocalRemoval = () => {
  const nextTotal = Math.max(0, pagination.total - 1)
  pagination.total = nextTotal
  pagination.pages = nextTotal > 0 ? Math.ceil(nextTotal / pagination.page_size) : 0

  const maxPage = Math.max(1, pagination.pages || 1)

  if (pagination.page > maxPage) {
    pagination.page = maxPage
  }
  // 行被本地移除后不立刻全量补页，改为提示用户手动同步。
  hasPendingListSync.value = nextTotal > 0
}

const patchAccountInList = (updatedAccount: Account) => {
  void refreshOverview(true)
  const index = accounts.value.findIndex(account => account.id === updatedAccount.id)
  if (index === -1) return
  const mergedAccount = mergeRuntimeFields(accounts.value[index], updatedAccount)
  if (!accountMatchesCurrentFilters(mergedAccount)) {
    accounts.value = accounts.value.filter(account => account.id !== mergedAccount.id)
    syncPaginationAfterLocalRemoval()
    removeSelectedAccounts([mergedAccount.id])
    if (menu.acc?.id === mergedAccount.id) {
      menu.show = false
      menu.acc = null
    }
    return
  }
  const nextAccounts = [...accounts.value]
  nextAccounts[index] = mergedAccount
  accounts.value = nextAccounts
  syncAccountRefs(mergedAccount)
}
const handleAccountUpdated = (updatedAccount: Account) => {
  patchAccountInList(updatedAccount)
  enterAutoRefreshSilentWindow()
}
const formatExportTimestamp = () => {
  const now = new Date()
  const pad2 = (value: number) => String(value).padStart(2, '0')
  return `${now.getFullYear()}${pad2(now.getMonth() + 1)}${pad2(now.getDate())}${pad2(now.getHours())}${pad2(now.getMinutes())}${pad2(now.getSeconds())}`
}
const openExportDataDialog = () => {
  showExportDataDialog.value = true
}
const handleExportData = async () => {
  if (exportingData.value) return
  exportingData.value = true
  try {
    const dataPayload = await adminAPI.accounts.exportData(
      selIds.value.length > 0
        ? { ids: selIds.value }
        : {
            filters: buildAccountQueryFilters()
          }
    )
    const timestamp = formatExportTimestamp()
    const filename = `sub2api-account-${timestamp}.json`
    const blob = new Blob([JSON.stringify(dataPayload, null, 2)], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = filename
    link.click()
    URL.revokeObjectURL(url)
    // spark 影子账号被后端排除出备份(其凭据透传母账号、调度配置不可经凭据型导入重建);
    // 跳过非零时明确提示用户,避免「下载成功但少了账号」的静默丢失。
    if (dataPayload.skipped_shadows && dataPayload.skipped_shadows > 0) {
      appStore.showWarning(t('admin.accounts.dataExportedSkippedShadows', { count: dataPayload.skipped_shadows }))
    } else {
      appStore.showSuccess(t('admin.accounts.dataExported'))
    }
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.accounts.dataExportFailed'))
  } finally {
    exportingData.value = false
    showExportDataDialog.value = false
  }
}
const closeTestModal = () => { showTest.value = false; testingAcc.value = null }
const closeStatsModal = () => { showStats.value = false; statsAcc.value = null }
const closeReAuthModal = () => { showReAuth.value = false; reAuthAcc.value = null }
const handleTest = async (a: AccountListItem) => {
  const account = await loadAccountDetails(a)
  if (!account) return
  testingAcc.value = account
  showTest.value = true
}
const handleViewStats = async (a: AccountListItem) => {
  const account = await loadAccountDetails(a)
  if (!account) return
  statsAcc.value = account
  showStats.value = true
}
const handleSchedule = async (a: Account) => {
  scheduleAcc.value = a
  scheduleModelOptions.value = []
  showSchedulePanel.value = true
  try {
    const models = await adminAPI.accounts.getAvailableModels(a.id)
    scheduleModelOptions.value = models.map((m: ClaudeModel) => ({ value: m.id, label: m.display_name || m.id }))
  } catch {
    scheduleModelOptions.value = []
  }
}
const closeSchedulePanel = () => { showSchedulePanel.value = false; scheduleAcc.value = null; scheduleModelOptions.value = [] }
const handleReAuth = (a: Account) => { reAuthAcc.value = a; showReAuth.value = true }
const duplicatingAccountIDs = new Set<number>()
const handleDuplicateAccount = async (a: Account) => {
  if (duplicatingAccountIDs.has(a.id)) return
  duplicatingAccountIDs.add(a.id)
  try {
    const duplicate = await adminAPI.accounts.duplicate(a.id)
    appStore.showSuccess(t('admin.accounts.duplicateSuccess', { name: duplicate.name }))
    reload()
  } catch (error: any) {
    console.error('Failed to duplicate account:', error)
    appStore.showError(error?.message || t('admin.accounts.duplicateFailed'))
  } finally {
    duplicatingAccountIDs.delete(a.id)
  }
}
const lastManualRefreshAt = new Map<number, number>()
const MANUAL_REFRESH_WARN_INTERVAL_MS = 60_000

const handleRefresh = async (a: Account) => {
  // 只提醒不阻拦：短时间内反复手动刷新可能与后台自动刷新竞争同一份轮换令牌
  const lastAt = lastManualRefreshAt.get(a.id) ?? 0
  if (Date.now() - lastAt < MANUAL_REFRESH_WARN_INTERVAL_MS) {
    appStore.showWarning(t('admin.accounts.refreshTokenFrequentWarning'))
  }
  lastManualRefreshAt.set(a.id, Date.now())
  try {
    const result = await adminAPI.accounts.refreshCredentials(a.id)
    patchAccountInList(result.account)
    enterAutoRefreshSilentWindow()
    if (result.warning) appStore.showWarning(result.message)
  } catch (error) {
    console.error('Failed to refresh credentials:', error)
  }
}
const handleRecoverState = async (a: Account) => {
  try {
    const updated = await adminAPI.accounts.recoverState(a.id)
    patchAccountInList(updated)
    enterAutoRefreshSilentWindow()
    appStore.showSuccess(t('admin.accounts.recoverStateSuccess'))
  } catch (error: any) {
    console.error('Failed to recover account state:', error)
    appStore.showError(error?.message || t('admin.accounts.recoverStateFailed'))
  }
}
const handleResetQuota = async (a: Account) => {
  try {
    const updated = await adminAPI.accounts.resetAccountQuota(a.id)
    patchAccountInList(updated)
    enterAutoRefreshSilentWindow()
    appStore.showSuccess(t('common.success'))
  } catch (error) {
    console.error('Failed to reset quota:', error)
  }
}

const handleSetPrivacy = async (a: Account) => {
  if (canSetTraining(a)) {
    trainingAccount.value = a
    return
  }
  if (a.platform !== 'antigravity') return
  try {
    const updated = await adminAPI.accounts.setPrivacy(a.id)
    handleAccountUpdated(updated)
    if (updated.extra?.privacy_mode === 'privacy_set') {
      appStore.showSuccess(t('admin.accounts.privacyAntigravitySet'))
    } else {
      appStore.showError(t('admin.accounts.privacyAntigravityFailed'))
    }
  } catch {
    appStore.showError(t('admin.accounts.privacyAntigravityFailed'))
  }
}
const handleCreateSparkShadow = (a: Account) => {
  creatingShadowAcc.value = a
  showCreateShadowDialog.value = true
}
const confirmCreateSparkShadow = async () => {
  const a = creatingShadowAcc.value
  if (!a) return
  try {
    await adminAPI.accounts.createSparkShadow(a.id, { name: `${a.name} (Spark)` })
    showCreateShadowDialog.value = false
    creatingShadowAcc.value = null
    appStore.showSuccess(t('admin.accounts.createSparkShadowSuccess'))
    reload()
  } catch (error: any) {
    console.error('Failed to create spark shadow:', error)
    appStore.showError(error?.response?.data?.message || t('admin.accounts.createSparkShadowFailed'))
  }
}
const handleDelete = (a: Account) => { deletingAcc.value = a; showDeleteDialog.value = true }
const confirmDelete = async () => { if(!deletingAcc.value) return; try { await adminAPI.accounts.delete(deletingAcc.value.id); showDeleteDialog.value = false; deletingAcc.value = null; reload() } catch (error) { console.error('Failed to delete account:', error) } }
const handleToggleSchedulable = async (a: Account) => {
  const nextSchedulable = !a.schedulable
  if (togglingSchedulable.has(a.id)) return
  togglingSchedulable.add(a.id)
  try {
    const updated = await adminAPI.accounts.setSchedulable(a.id, nextSchedulable)
    updateSchedulableInList([a.id], updated?.schedulable ?? nextSchedulable)
    enterAutoRefreshSilentWindow()
  } catch (error) {
    console.error('Failed to toggle schedulable:', error)
    appStore.showError(t('admin.accounts.failedToToggleSchedulable'))
  } finally {
    togglingSchedulable.delete(a.id)
  }
}
const handleShowTempUnsched = (a: Account) => { tempUnschedAcc.value = a; showTempUnsched.value = true }
const handleTempUnschedReset = async (updated: Account) => {
  showTempUnsched.value = false
  tempUnschedAcc.value = null
  patchAccountInList(updated)
  enterAutoRefreshSilentWindow()
}
const formatExpiresAt = (value: number | null) => {
  if (!value) return '-'
  return formatDateTime(
    new Date(value * 1000),
    {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      hour12: false
    },
    'sv-SE'
  )
}
// 表格滚动时关闭行操作菜单，并让顶部工具菜单继续贴紧触发按钮。
const handleScroll = (event: Event) => {
  if (event.target instanceof Element && event.target.closest('.action-menu-content')) return
  menu.show = false
  if (showAccountToolsDropdown.value) updateAccountToolsDropdownPosition()
}

const handleViewportResize = () => {
  if (showAccountToolsDropdown.value) updateAccountToolsDropdownPosition()
}

// 点击外部关闭顶部下拉菜单
const handleClickOutside = (event: MouseEvent) => {
  const target = event.target as HTMLElement
  if (accountToolsDropdownRef.value && !accountToolsDropdownRef.value.contains(target)) {
    showAccountToolsDropdown.value = false
  }
  if (autoRefreshDropdownRef.value && !autoRefreshDropdownRef.value.contains(target)) {
    showAutoRefreshDropdown.value = false
  }
}

onMounted(async () => {
  load()
  window.addEventListener('scroll', handleScroll, true)
  window.addEventListener('resize', handleViewportResize)
  document.addEventListener('click', handleClickOutside)

  void loadRefreshSettings()
})

onUnmounted(() => {
  audioController.abort()
  if (usageBatchFlushTimer !== null) {
    clearTimeout(usageBatchFlushTimer)
    usageBatchFlushTimer = null
  }
  pendingUsageBatch.clear()
  window.removeEventListener('scroll', handleScroll, true)
  window.removeEventListener('resize', handleViewportResize)
  document.removeEventListener('click', handleClickOutside)
})
</script>

<style scoped>
.account-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 265px), 1fr));
  gap: 12px;
}

.account-tools-menu-item {
  @apply flex w-full items-center gap-3 rounded-md px-3 py-2 text-sm text-gray-700 transition-colors hover:bg-gray-100 dark:text-gray-200 dark:hover:bg-dark-700;
}

.account-tools-menu-icon {
  @apply inline-flex h-8 w-8 flex-shrink-0 items-center justify-center rounded-md;
}
</style>
