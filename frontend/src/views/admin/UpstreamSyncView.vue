<template>
  <AppLayout>
    <div class="space-y-6">
      <!-- 页面标题 -->
      <div>
        <h1 class="text-xl font-semibold text-gray-900 dark:text-white">{{ t('admin.upstreamSync.title') }}</h1>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.upstreamSync.description') }}</p>
      </div>

      <!-- 上游配置 -->
      <section class="card p-5">
        <h2 class="mb-4 text-base font-medium text-gray-900 dark:text-white">
          {{ t('admin.upstreamSync.config.title') }}
        </h2>
        <div class="grid gap-4 md:grid-cols-2">
          <div>
            <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
              {{ t('admin.upstreamSync.config.baseUrl') }}
            </label>
            <input v-model="configForm.base_url" class="input w-full" placeholder="https://example.com" />
          </div>
          <div>
            <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
              {{ t('admin.upstreamSync.config.email') }}
            </label>
            <input v-model="configForm.email" class="input w-full" autocomplete="off" />
          </div>
          <div>
            <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
              {{ t('admin.upstreamSync.config.password') }}
              <span v-if="config.has_password" class="text-xs text-gray-400">
                （{{ t('admin.upstreamSync.config.passwordKept') }}）
              </span>
            </label>
            <input
              v-model="configForm.password"
              type="password"
              class="input w-full"
              autocomplete="new-password"
              :placeholder="t('admin.upstreamSync.config.passwordPlaceholder')"
            />
          </div>
          <div>
            <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
              {{ t('admin.upstreamSync.config.markup') }}
            </label>
            <input v-model.number="configForm.markup" type="number" step="0.01" min="1.01" class="input w-full" />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.upstreamSync.config.markupHint') }}
            </p>
          </div>
        </div>
        <div class="mt-4 flex flex-wrap items-center gap-2">
          <button class="btn btn-primary" :disabled="savingConfig" @click="handleSaveConfig">
            {{ savingConfig ? t('common.saving') : t('admin.upstreamSync.config.save') }}
          </button>
          <button class="btn btn-secondary" :disabled="testing" @click="handleTest">
            {{ testing ? t('admin.upstreamSync.config.testing') : t('admin.upstreamSync.config.test') }}
          </button>
          <span v-if="testResult" class="text-sm" :class="testResult.ok ? 'text-green-600' : 'text-red-600'">
            {{ testResult.ok ? t('admin.upstreamSync.config.testOk') : testResult.message }}
            <template v-if="testResult.ok && testResult.user">
              · {{ testResult.user.email }} · {{ t('admin.upstreamSync.config.balance') }} ${{
                testResult.user.balance.toFixed(2)
              }}
              · {{ testResult.key_count }} {{ t('admin.upstreamSync.config.keys') }} /
              {{ testResult.group_count }} {{ t('admin.upstreamSync.config.groups') }}
            </template>
          </span>
        </div>
      </section>

      <!-- 同步操作 -->
      <section class="card p-5">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 class="text-base font-medium text-gray-900 dark:text-white">
              {{ t('admin.upstreamSync.actions.title') }}
            </h2>
            <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
              {{ t('admin.upstreamSync.actions.hint') }}
            </p>
          </div>
          <div class="flex flex-wrap gap-2">
            <button class="btn btn-secondary" :disabled="loadingPlan" @click="loadPlan">
              {{ loadingPlan ? t('common.loading') : t('admin.upstreamSync.actions.preview') }}
            </button>
            <button class="btn btn-secondary" :disabled="applying" @click="runSync('groups')">
              {{ t('admin.upstreamSync.actions.syncGroups') }}
            </button>
            <button class="btn btn-secondary" :disabled="applying" @click="runSync('accounts')">
              {{ t('admin.upstreamSync.actions.syncAccounts') }}
            </button>
            <button class="btn btn-secondary" :disabled="applying" @click="runSync('models')">
              {{ t('admin.upstreamSync.actions.syncModels') }}
            </button>
            <button class="btn btn-secondary" :disabled="applying" @click="runSync('pricing')">
              {{ t('admin.upstreamSync.actions.syncPricing') }}
            </button>
            <button class="btn btn-secondary" :disabled="applying" @click="runSync('plaza')">
              {{ t('admin.upstreamSync.actions.refreshPlaza') }}
            </button>
            <button class="btn btn-primary" :disabled="applying" @click="runSync('all')">
              {{ applying ? t('admin.upstreamSync.actions.applying') : t('admin.upstreamSync.actions.syncAll') }}
            </button>
          </div>
        </div>

        <div v-if="plan" class="mt-4 rounded-lg bg-gray-50 p-3 text-sm dark:bg-dark-700">
          <span>{{ t('admin.upstreamSync.plan.upstream') }}: {{ plan.upstream.base_url }}</span>
          <span class="mx-2">·</span>
          <span>{{ plan.upstream.user.email }}</span>
          <span class="mx-2">·</span>
          <span>{{ plan.upstream.key_count }} {{ t('admin.upstreamSync.config.keys') }}</span>
          <span class="mx-2">·</span>
          <span>{{ plan.upstream.group_count }} {{ t('admin.upstreamSync.config.groups') }}</span>
          <span class="mx-2">·</span>
          <span>{{ plan.upstream.model_count }} {{ t('admin.upstreamSync.plan.models') }}</span>
          <span class="mx-2">·</span>
          <span>{{ t('admin.upstreamSync.config.markup') }} ×{{ plan.markup }}</span>
        </div>

        <ul v-if="plan?.warnings?.length" class="mt-3 space-y-1 text-sm text-amber-600 dark:text-amber-400">
          <li v-for="(w, i) in plan.warnings" :key="i">⚠ {{ w }}</li>
        </ul>
      </section>

      <!-- 差异明细 -->
      <section v-if="plan" class="card p-5">
        <div class="mb-4 flex flex-wrap gap-2 border-b border-gray-200 pb-3 dark:border-dark-600">
          <button
            v-for="tab in tabs"
            :key="tab.key"
            class="rounded-lg px-3 py-1.5 text-sm"
            :class="activeTab === tab.key ? 'bg-primary-50 text-primary-600 dark:bg-primary-900/30' : 'text-gray-600 dark:text-gray-300'"
            @click="activeTab = tab.key"
          >
            {{ tab.label }} ({{ tab.count }})
          </button>
        </div>

        <!-- 分组 -->
        <div v-if="activeTab === 'groups'" class="space-y-4">
          <div
            v-for="item in plan.groups"
            :key="item.upstream_group_id"
            class="rounded-lg border border-gray-200 p-4 dark:border-dark-600"
          >
            <div class="flex flex-wrap items-start justify-between gap-3">
              <div>
                <div class="flex items-center gap-2">
                  <span class="font-medium text-gray-900 dark:text-white">{{ item.text.upstream_name }}</span>
                  <span class="rounded px-2 py-0.5 text-xs" :class="actionBadgeClass(item.action)">
                    {{ actionLabel(item.action) }}
                  </span>
                  <span
                    v-if="item.text.needs_confirm"
                    class="rounded bg-amber-100 px-2 py-0.5 text-xs text-amber-700 dark:bg-amber-900/40 dark:text-amber-300"
                  >
                    {{ t('admin.upstreamSync.groups.needsConfirm') }}
                  </span>
                </div>
                <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                  {{ t('admin.upstreamSync.groups.rate') }}: {{ item.upstream.rate_multiplier }} × {{ item.markup }} =
                  <strong class="text-gray-800 dark:text-gray-100">{{ item.target_rate }}</strong>
                  <template v-if="item.current_rate !== null">
                    （{{ t('admin.upstreamSync.groups.current') }} {{ item.current_rate }}）
                  </template>
                  · {{ item.model_count }} {{ t('admin.upstreamSync.plan.models') }} · {{ item.key_count }}
                  {{ t('admin.upstreamSync.config.keys') }}
                </p>
              </div>
              <div class="flex items-center gap-2">
                <label class="flex items-center gap-1 text-sm text-gray-600 dark:text-gray-300">
                  <input type="checkbox" v-model="groupDecisions[item.upstream_group_id].selected" />
                  {{ t('admin.upstreamSync.groups.include') }}
                </label>
              </div>
            </div>

            <!-- 映射选择 -->
            <div v-if="item.action === 'unmapped'" class="mt-3 flex flex-wrap items-center gap-2 text-sm">
              <span class="text-gray-600 dark:text-gray-300">{{ t('admin.upstreamSync.groups.target') }}:</span>
              <select
                v-model="groupDecisions[item.upstream_group_id].action"
                class="input"
                @change="onGroupActionChange(item)"
              >
                <option value="skip">{{ t('admin.upstreamSync.groups.skip') }}</option>
                <option value="create">{{ t('admin.upstreamSync.groups.createNew') }}</option>
                <option
                  v-for="c in item.candidates || []"
                  :key="c.local_group_id"
                  :value="'bind:' + c.local_group_id"
                >
                  {{ t('admin.upstreamSync.groups.bindTo') }} {{ c.name }}（#{{ c.local_group_id }} · {{ c.reason }} ·
                  {{ c.score }}）
                </option>
              </select>
            </div>

            <!-- 变更明细 -->
            <ul v-if="item.changes.length" class="mt-3 space-y-1 text-sm text-gray-600 dark:text-gray-300">
              <li v-for="(c, idx) in item.changes" :key="idx">
                <code class="text-xs">{{ c.field }}</code>: {{ formatValue(c.from) }} →
                <strong>{{ formatValue(c.to) }}</strong>
              </li>
            </ul>

            <ul v-if="item.warnings?.length" class="mt-2 space-y-1 text-sm text-amber-600 dark:text-amber-400">
              <li v-for="(w, i) in item.warnings" :key="i">⚠ {{ w }}</li>
            </ul>

            <div class="mt-3 flex flex-wrap items-center gap-2">
              <button class="btn btn-secondary btn-sm" @click="openTextModal(item)">
                {{ t('admin.upstreamSync.groups.confirmText') }}
              </button>
              <span v-if="groupDecisions[item.upstream_group_id].confirmText" class="text-xs text-green-600">
                ✓ {{ t('admin.upstreamSync.groups.confirmed') }}
              </span>
            </div>
          </div>
          <p v-if="!plan.groups.length" class="text-sm text-gray-500">{{ t('admin.upstreamSync.plan.empty') }}</p>
        </div>

        <!-- 账号 -->
        <div v-else-if="activeTab === 'accounts'" class="space-y-3">
          <div
            v-for="item in plan.accounts"
            :key="item.upstream_key_id"
            class="rounded-lg border border-gray-200 p-3 dark:border-dark-600"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div>
                <span class="font-medium text-gray-900 dark:text-white">{{ item.upstream_key_name }}</span>
                <span class="ml-2 rounded px-2 py-0.5 text-xs" :class="actionBadgeClass(item.action)">
                  {{ actionLabel(item.action) }}
                </span>
                <span v-if="item.matched_by" class="ml-2 text-xs text-gray-500">
                  {{ t('admin.upstreamSync.accounts.matchedBy') }}: {{ item.matched_by }}
                </span>
              </div>
              <label class="flex items-center gap-1 text-sm text-gray-600 dark:text-gray-300">
                <input type="checkbox" v-model="accountDecisions[item.upstream_key_id].selected" />
                {{ t('admin.upstreamSync.groups.include') }}
              </label>
            </div>
            <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
              <template v-if="item.local_account_id">
                {{ t('admin.upstreamSync.accounts.local') }}: {{ item.local_account_name }}（#{{
                  item.local_account_id
                }}）
              </template>
              <template v-else>{{ t('admin.upstreamSync.accounts.notCreated') }}</template>
              <template v-if="item.target_group_id">
                · {{ t('admin.upstreamSync.accounts.targetGroup') }} #{{ item.target_group_id }}
              </template>
              · {{ t('admin.upstreamSync.accounts.upstreamStatus') }}: {{ item.upstream_status }}
            </p>
            <ul v-if="item.changes.length" class="mt-2 space-y-1 text-sm text-gray-600 dark:text-gray-300">
              <li v-for="(c, idx) in item.changes" :key="idx">
                <code class="text-xs">{{ c.field }}</code>: {{ formatValue(c.from) }} → {{ formatValue(c.to) }}
              </li>
            </ul>
            <ul v-if="item.warnings?.length" class="mt-2 space-y-1 text-sm text-amber-600 dark:text-amber-400">
              <li v-for="(w, i) in item.warnings" :key="i">⚠ {{ w }}</li>
            </ul>
          </div>
          <p v-if="!plan.accounts.length" class="text-sm text-gray-500">{{ t('admin.upstreamSync.plan.empty') }}</p>
        </div>

        <!-- 模型 -->
        <div v-else-if="activeTab === 'models'" class="space-y-3">
          <div
            v-for="item in plan.models"
            :key="item.upstream_group_id"
            class="rounded-lg border border-gray-200 p-3 dark:border-dark-600"
          >
            <div class="font-medium text-gray-900 dark:text-white">
              {{ item.local_group_name || '#' + item.upstream_group_id }}
            </div>
            <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
              {{ t('admin.upstreamSync.models.upstream') }} {{ item.upstream_count }} ·
              {{ t('admin.upstreamSync.models.current') }} {{ item.current_count }} ·
              {{ t('admin.upstreamSync.models.unchanged') }} {{ item.unchanged }}
            </p>
            <p v-if="item.added.length" class="mt-2 text-sm text-green-600">
              + {{ item.added.join(', ') }}
            </p>
            <p v-if="item.removed.length" class="mt-1 text-sm text-red-600">
              − {{ item.removed.join(', ') }}
            </p>
          </div>
        </div>

        <!-- 定价 -->
        <div v-else-if="activeTab === 'pricing'" class="space-y-3">
          <div
            v-for="item in plan.pricing"
            :key="item.upstream_group_id"
            class="rounded-lg border border-gray-200 p-3 dark:border-dark-600"
          >
            <div class="font-medium text-gray-900 dark:text-white">
              {{ item.local_group_name || '#' + item.upstream_group_id }}
              <span class="ml-2 text-sm text-gray-500">
                {{ item.changed_models }} {{ t('admin.upstreamSync.pricing.changedModels') }}
              </span>
            </div>
            <ul v-if="item.changes.length" class="mt-2 max-h-60 space-y-1 overflow-auto text-sm text-gray-600 dark:text-gray-300">
              <li v-for="(c, idx) in item.changes" :key="idx">
                <code class="text-xs">{{ c.field }}</code>: {{ formatValue(c.from) }} →
                <strong>{{ formatValue(c.to) }}</strong>
              </li>
            </ul>
            <p v-else class="mt-1 text-sm text-gray-500">{{ t('admin.upstreamSync.pricing.noChange') }}</p>
          </div>
        </div>

        <!-- 模型广场 -->
        <div v-else class="space-y-3">
          <div
            v-for="item in plan.plaza"
            :key="item.local_group_id + '-' + item.name"
            class="rounded-lg border border-gray-200 p-3 dark:border-dark-600"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="font-medium text-gray-900 dark:text-white">{{ item.name }}</span>
              <span
                class="rounded px-2 py-0.5 text-xs"
                :class="item.visible_public ? 'bg-green-100 text-green-700 dark:bg-green-900/40 dark:text-green-300' : 'bg-gray-100 text-gray-600 dark:bg-dark-600 dark:text-gray-300'"
              >
                {{ item.visible_public ? t('admin.upstreamSync.plaza.public') : t('admin.upstreamSync.plaza.hidden') }}
              </span>
            </div>
            <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ item.description }}</p>
            <p class="mt-1 text-xs text-gray-500">
              ×{{ item.rate_multiplier }} · {{ item.model_count }} {{ t('admin.upstreamSync.plan.models') }}
              <template v-if="item.is_exclusive"> · {{ t('admin.upstreamSync.plaza.exclusive') }}</template>
            </p>
          </div>
        </div>
      </section>

      <!-- 应用结果 -->
      <section v-if="applyResult" class="card p-5">
        <h2 class="mb-3 text-base font-medium text-gray-900 dark:text-white">
          {{ t('admin.upstreamSync.result.title') }}
        </h2>
        <ul class="space-y-1 text-sm">
          <li v-for="(o, i) in [...applyResult.groups, ...applyResult.accounts]" :key="i">
            <span :class="o.status === 'failed' ? 'text-red-600' : o.status === 'skipped' ? 'text-gray-500' : 'text-green-600'">
              [{{ o.status }}]
            </span>
            {{ o.id }} · {{ o.action }}
            <template v-if="o.message"> — {{ o.message }}</template>
          </li>
        </ul>
        <ul v-if="applyResult.errors?.length" class="mt-3 space-y-1 text-sm text-red-600">
          <li v-for="(e, i) in applyResult.errors" :key="i">✗ {{ e }}</li>
        </ul>
      </section>
    </div>

    <!-- 文案确认弹窗 -->
    <BaseDialog
      :show="textModal.show"
      :title="t('admin.upstreamSync.modal.title')"
      width="wide"
      @close="textModal.show = false"
    >
      <div v-if="textModal.item" class="space-y-4">
        <p class="text-sm text-amber-600 dark:text-amber-400">
          {{ t('admin.upstreamSync.modal.warning') }}
        </p>

        <div>
          <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
            {{ t('admin.upstreamSync.modal.name') }}
          </label>
          <input v-model="textModal.name" class="input w-full" />
        </div>

        <div>
          <div class="mb-1 flex items-center justify-between">
            <label class="text-sm text-gray-600 dark:text-gray-300">
              {{ t('admin.upstreamSync.modal.description') }}
            </label>
            <button class="btn btn-secondary btn-sm" :disabled="regenerating" @click="handleRegenerate">
              {{ regenerating ? t('common.loading') : t('admin.upstreamSync.modal.regenerate') }}
            </button>
          </div>
          <textarea v-model="textModal.description" rows="3" class="input w-full"></textarea>
        </div>

        <div class="rounded-lg bg-gray-50 p-3 text-xs text-gray-500 dark:bg-dark-700 dark:text-gray-400">
          <div>{{ t('admin.upstreamSync.modal.upstreamReference') }}</div>
          <div class="mt-1 font-medium">{{ textModal.item.text.upstream_name }}</div>
          <div class="mt-1">{{ textModal.item.text.upstream_description }}</div>
        </div>

        <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-200">
          <input type="checkbox" v-model="textModal.isExclusive" />
          {{ t('admin.upstreamSync.modal.exclusive') }}
        </label>

        <label class="flex items-center gap-2 text-sm font-medium text-gray-800 dark:text-gray-100">
          <input type="checkbox" v-model="textModal.confirmed" />
          {{ t('admin.upstreamSync.modal.confirmCheck') }}
        </label>
      </div>

      <template #footer>
        <div class="flex justify-end gap-2">
          <button class="btn btn-secondary" @click="textModal.show = false">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" :disabled="!textModal.confirmed" @click="saveTextModal">
            {{ t('common.confirm') }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useAppStore } from '@/stores/app'
import upstreamSyncAPI, {
  type UpstreamSyncApplyResult,
  type UpstreamSyncConfigView,
  type UpstreamSyncGroupItem,
  type UpstreamSyncPlan,
  type UpstreamSyncTestResult
} from '@/api/admin/upstreamSync'

const { t } = useI18n()
const appStore = useAppStore()

type Scope = 'all' | 'groups' | 'accounts' | 'models' | 'pricing' | 'plaza'

interface GroupDecisionState {
  selected: boolean
  action: string
  localGroupId: number | null
  name: string
  description: string
  isExclusive: boolean
  confirmText: boolean
}

interface AccountDecisionState {
  selected: boolean
  action: string
  localAccountId: number | null
}

const config = ref<UpstreamSyncConfigView>({
  base_url: '',
  email: '',
  has_password: false,
  markup: 1.5,
  updated_at: ''
})
const configForm = reactive({ base_url: '', email: '', password: '', markup: 1.5 })
const savingConfig = ref(false)
const testing = ref(false)
const testResult = ref<UpstreamSyncTestResult | null>(null)

const plan = ref<UpstreamSyncPlan | null>(null)
const loadingPlan = ref(false)
const applying = ref(false)
const applyResult = ref<UpstreamSyncApplyResult | null>(null)
const activeTab = ref<'groups' | 'accounts' | 'models' | 'pricing' | 'plaza'>('groups')

const groupDecisions = reactive<Record<number, GroupDecisionState>>({})
const accountDecisions = reactive<Record<number, AccountDecisionState>>({})

const textModal = reactive({
  show: false,
  item: null as UpstreamSyncGroupItem | null,
  name: '',
  description: '',
  isExclusive: false,
  confirmed: false
})
const regenerating = ref(false)

const tabs = computed(() => [
  { key: 'groups' as const, label: t('admin.upstreamSync.tabs.groups'), count: plan.value?.groups.length ?? 0 },
  { key: 'accounts' as const, label: t('admin.upstreamSync.tabs.accounts'), count: plan.value?.accounts.length ?? 0 },
  { key: 'models' as const, label: t('admin.upstreamSync.tabs.models'), count: plan.value?.models.length ?? 0 },
  { key: 'pricing' as const, label: t('admin.upstreamSync.tabs.pricing'), count: plan.value?.pricing.length ?? 0 },
  { key: 'plaza' as const, label: t('admin.upstreamSync.tabs.plaza'), count: plan.value?.plaza.length ?? 0 }
])

function actionLabel(action: string): string {
  const map: Record<string, string> = {
    create: t('admin.upstreamSync.actions.create'),
    update: t('admin.upstreamSync.actions.update'),
    unchanged: t('admin.upstreamSync.actions.unchanged'),
    unmapped: t('admin.upstreamSync.actions.unmapped'),
    disable: t('admin.upstreamSync.actions.disable')
  }
  return map[action] ?? action
}

function actionBadgeClass(action: string): string {
  switch (action) {
    case 'create':
      return 'bg-green-100 text-green-700 dark:bg-green-900/40 dark:text-green-300'
    case 'update':
      return 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300'
    case 'disable':
      return 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300'
    case 'unmapped':
      return 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300'
    default:
      return 'bg-gray-100 text-gray-600 dark:bg-dark-600 dark:text-gray-300'
  }
}

function formatValue(value: unknown): string {
  if (value === null || value === undefined) return '—'
  if (typeof value === 'object') return JSON.stringify(value)
  return String(value)
}

async function loadConfig() {
  try {
    const data = await upstreamSyncAPI.getConfig()
    config.value = data
    configForm.base_url = data.base_url
    configForm.email = data.email
    configForm.markup = data.markup
    configForm.password = ''
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.upstreamSync.config.loadFailed'))
  }
}

async function handleSaveConfig() {
  savingConfig.value = true
  try {
    const data = await upstreamSyncAPI.updateConfig({
      base_url: configForm.base_url,
      email: configForm.email,
      password: configForm.password || undefined,
      markup: configForm.markup
    })
    config.value = data
    configForm.password = ''
    appStore.showSuccess(t('admin.upstreamSync.config.saved'))
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.upstreamSync.config.saveFailed'))
  } finally {
    savingConfig.value = false
  }
}

async function handleTest() {
  testing.value = true
  try {
    testResult.value = await upstreamSyncAPI.testConnection()
  } catch (error: any) {
    testResult.value = { ok: false, message: error?.message || 'error', key_count: 0, group_count: 0 }
  } finally {
    testing.value = false
  }
}

function seedDecisions(data: UpstreamSyncPlan) {
  for (const key of Object.keys(groupDecisions)) delete groupDecisions[Number(key)]
  for (const key of Object.keys(accountDecisions)) delete accountDecisions[Number(key)]

  for (const item of data.groups) {
    // 未绑定的上游分组默认「跳过且不勾选」：直接新建会产生重复分组，
    // 必须由管理员显式选择「绑定到已有分组」或「新建分组」。
    const unmapped = item.action === 'unmapped'
    groupDecisions[item.upstream_group_id] = {
      selected: item.action === 'create' || item.action === 'update',
      action: unmapped ? 'skip' : item.action,
      localGroupId: item.local_group_id,
      name: item.text.suggested_name || item.text.current_name || item.text.upstream_name,
      description: item.text.suggested_description || item.text.current_description || '',
      isExclusive: item.is_exclusive,
      confirmText: false
    }
  }
  for (const item of data.accounts) {
    accountDecisions[item.upstream_key_id] = {
      selected: item.action === 'create' || item.action === 'update' || item.action === 'disable',
      action: item.action,
      localAccountId: item.local_account_id
    }
  }
}

// 绑定到已有分组时，默认沿用本地分组现成的名称、描述与专属状态，
// 避免把上游文案或上游的 is_exclusive=false 直接盖到我们自己的分组上。
function onGroupActionChange(item: UpstreamSyncGroupItem) {
  const decision = groupDecisions[item.upstream_group_id]
  if (!decision) return
  if (decision.action.startsWith('bind:')) {
    const localId = Number(decision.action.slice(5))
    const candidate = (item.candidates || []).find((c) => c.local_group_id === localId)
    decision.localGroupId = localId
    decision.selected = true
    decision.confirmText = false
    if (candidate) {
      decision.name = candidate.name
      decision.description = candidate.description || ''
      decision.isExclusive = candidate.is_exclusive
    }
    return
  }
  if (decision.action === 'create') {
    decision.localGroupId = null
    decision.name = item.text.suggested_name || item.text.upstream_name
    decision.description = item.text.suggested_description || ''
    decision.isExclusive = item.is_exclusive
    decision.confirmText = false
    return
  }
  if (decision.action === 'skip') {
    decision.selected = false
    decision.confirmText = false
  }
}

async function loadPlan() {
  loadingPlan.value = true
  try {
    const data = await upstreamSyncAPI.preview()
    plan.value = data
    seedDecisions(data)
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.upstreamSync.plan.loadFailed'))
  } finally {
    loadingPlan.value = false
  }
}

function openTextModal(item: UpstreamSyncGroupItem) {
  const decision = groupDecisions[item.upstream_group_id]
  textModal.item = item
  textModal.name = decision.name
  textModal.description = decision.description
  textModal.isExclusive = decision.isExclusive
  textModal.confirmed = decision.confirmText
  textModal.show = true
}

async function handleRegenerate() {
  if (!textModal.item) return
  regenerating.value = true
  try {
    const res = await upstreamSyncAPI.generatePriceText(textModal.item.upstream_group_id, configForm.markup)
    textModal.description = res.description
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.upstreamSync.modal.regenerateFailed'))
  } finally {
    regenerating.value = false
  }
}

function saveTextModal() {
  if (!textModal.item) return
  const decision = groupDecisions[textModal.item.upstream_group_id]
  decision.name = textModal.name
  decision.description = textModal.description
  decision.isExclusive = textModal.isExclusive
  decision.confirmText = textModal.confirmed
  textModal.show = false
}

function pendingTextItems(scope: Scope): UpstreamSyncGroupItem[] {
  if (!plan.value) return []
  if (scope === 'accounts' || scope === 'plaza') return []
  return plan.value.groups.filter((item) => {
    const decision = groupDecisions[item.upstream_group_id]
    if (!decision?.selected) return false
    if (item.action === 'disable') return false
    return item.text.needs_confirm && !decision.confirmText
  })
}

async function runSync(scope: Scope) {
  if (!plan.value) {
    await loadPlan()
  }
  if (!plan.value) return

  if (scope === 'plaza') {
    activeTab.value = 'plaza'
    appStore.showInfo(t('admin.upstreamSync.actions.plazaRefreshed'))
    return
  }

  const pending = pendingTextItems(scope)
  if (pending.length > 0) {
    openTextModal(pending[0])
    appStore.showInfo(t('admin.upstreamSync.modal.needConfirmFirst', { count: pending.length }))
    return
  }

  await applyScope(scope)
}

async function applyScope(scope: Scope) {
  if (!plan.value) return
  applying.value = true
  try {
    const groups = plan.value.groups
      .filter((item) => groupDecisions[item.upstream_group_id]?.selected)
      .filter(() => scope !== 'accounts')
      .map((item) => {
        const decision = groupDecisions[item.upstream_group_id]
        let action = decision.action
        let localGroupId = decision.localGroupId
        if (action.startsWith('bind:')) {
          localGroupId = Number(action.slice(5))
          action = 'update'
        }
        return {
          upstream_group_id: item.upstream_group_id,
          action,
          local_group_id: localGroupId,
          name: decision.name,
          description: decision.description,
          is_exclusive: decision.isExclusive,
          sync_models: scope === 'all' || scope === 'models',
          sync_pricing: scope === 'all' || scope === 'pricing',
          confirm_text: decision.confirmText
        }
      })

    const accounts = plan.value.accounts
      .filter((item) => accountDecisions[item.upstream_key_id]?.selected)
      .filter(() => scope === 'all' || scope === 'accounts')
      .map((item) => ({
        upstream_key_id: item.upstream_key_id,
        action: accountDecisions[item.upstream_key_id].action,
        local_account_id: accountDecisions[item.upstream_key_id].localAccountId
      }))

    applyResult.value = await upstreamSyncAPI.apply({ groups, accounts })
    const failed = [...applyResult.value.groups, ...applyResult.value.accounts].filter((o) => o.status === 'failed')
    if (failed.length > 0) {
      appStore.showError(t('admin.upstreamSync.result.partialFailed', { count: failed.length }))
    } else {
      appStore.showSuccess(t('admin.upstreamSync.result.done'))
    }
    await loadPlan()
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.upstreamSync.result.failed'))
  } finally {
    applying.value = false
  }
}

onMounted(() => {
  void loadConfig()
})
</script>
