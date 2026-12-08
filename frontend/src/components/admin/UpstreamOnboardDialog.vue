<template>
  <BaseDialog :show="show" :title="t('admin.upstreamSync.onboard.title')" width="extra-wide" @close="emit('close')">
    <div class="space-y-5">
      <p class="text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.upstreamSync.onboard.description') }}
      </p>

      <div class="grid gap-4 md:grid-cols-2">
        <div class="md:col-span-2">
          <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
            {{ t('admin.upstreamSync.config.baseUrl') }} <span class="text-red-500">*</span>
          </label>
          <input v-model="form.base_url" class="input w-full" placeholder="https://" autocomplete="off" />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.upstreamSync.config.baseUrlHint') }}
          </p>
        </div>
        <div>
          <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
            {{ t('admin.upstreamSync.config.email') }}
          </label>
          <input v-model="form.email" class="input w-full" autocomplete="off" />
        </div>
        <div>
          <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
            {{ t('admin.upstreamSync.config.password') }}
          </label>
          <input v-model="form.password" class="input w-full" type="password" autocomplete="new-password" />
        </div>
        <div class="md:col-span-2">
          <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
            {{ t('admin.upstreamSync.config.apiKeys') }}
          </label>
          <textarea v-model="form.api_keys" class="input min-h-[6rem] w-full" autocomplete="off" />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.upstreamSync.onboard.apiKeysHint') }}
          </p>
        </div>
        <div>
          <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
            {{ t('admin.upstreamSync.config.prefix') }}
          </label>
          <input
            v-model="form.prefix"
            class="input w-full"
            maxlength="12"
            :placeholder="t('admin.upstreamSync.onboard.prefixPlaceholder')"
          />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.upstreamSync.onboard.prefixHint') }}
          </p>
        </div>
        <div>
          <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
            {{ t('admin.upstreamSync.config.adminLabel') }}
          </label>
          <input
            v-model="form.admin_label"
            class="input w-full"
            :placeholder="t('admin.upstreamSync.onboard.adminLabelPlaceholder')"
          />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.upstreamSync.config.adminLabelHint') }}
          </p>
        </div>
        <div>
          <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
            {{ t('admin.upstreamSync.config.markup') }}
          </label>
          <input v-model="form.markup" class="input w-full" type="number" min="1" step="0.01" />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.upstreamSync.config.markupHint') }}
          </p>
        </div>
        <div>
          <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
            {{ t('admin.upstreamSync.config.syncMode') }}
          </label>
          <select v-model="form.sync_mode" class="input w-full">
            <option value="manual">{{ t('admin.upstreamSync.config.syncManual') }}</option>
            <option value="daily">{{ t('admin.upstreamSync.config.syncDaily') }}</option>
            <option value="hourly">{{ t('admin.upstreamSync.config.syncHourly') }}</option>
          </select>
        </div>
      </div>

      <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
        <input v-model="form.auto_apply" type="checkbox" />
        {{ t('admin.upstreamSync.config.autoApply') }}
      </label>
      <p class="text-xs text-amber-800 dark:text-amber-200">
        {{ t('admin.upstreamSync.onboard.pendingAutoApplyHint') }}
      </p>

      <div>
        <button type="button" class="btn btn-secondary" :disabled="discovering || confirming" @click="handleDiscover">
          {{ discovering ? t('admin.upstreamSync.onboard.discovering') : t('admin.upstreamSync.onboard.discover') }}
        </button>
      </div>

      <p v-if="error" class="text-sm text-red-700 dark:text-red-300">{{ error }}</p>

      <section v-if="plan">
        <h3 class="text-sm font-medium text-gray-900 dark:text-white">
          {{ t('admin.upstreamSync.onboard.resultTitle') }}
        </h3>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
          {{
            t('admin.upstreamSync.onboard.summary', {
              prefix: plan.prefix,
              markup: plan.markup,
              groups: plan.upstream.group_count,
              models: plan.upstream.model_count,
              keys: plan.upstream.key_count
            })
          }}
          {{ plan.upstream.plaza_enabled ? t('admin.upstreamSync.onboard.plazaOn') : t('admin.upstreamSync.onboard.plazaOff') }}
          <template v-if="plan.upstream.pricing_source === 'placeholder'">
            {{ t('admin.upstreamSync.onboard.pricingPending') }}
          </template>
          <template v-else-if="plan.upstream.pricing_source === 'channels'">
            {{ t('admin.upstreamSync.onboard.pricingChannels') }}
          </template>
          <template v-else>{{ t('admin.upstreamSync.onboard.pricingPending') }}</template>
        </p>
        <div
          v-if="pendingPrices"
          class="mt-3 rounded-lg border border-amber-300 bg-amber-50 p-3 text-sm text-amber-950 dark:border-amber-700 dark:bg-amber-950/40 dark:text-amber-100"
        >
          <p>{{ t('admin.upstreamSync.onboard.pendingAutoApplyPrompt') }}</p>
          <label v-if="form.auto_apply" class="mt-2 flex items-center gap-2">
            <input v-model="pendingPriceAck" type="checkbox" />
            {{ t('admin.upstreamSync.onboard.pendingAutoApplyAck') }}
          </label>
        </div>
        <div
          v-if="unverifiedPlatforms.length"
          class="mt-3 rounded-lg border border-red-300 bg-red-50 p-3 text-sm text-red-800 dark:border-red-700 dark:bg-red-950/40 dark:text-red-100"
        >
          <p>{{ t('admin.upstreamSync.config.unverifiedPlatforms', { platforms: unverifiedPlatforms.join('、') }) }}</p>
          <label class="mt-2 flex items-center gap-2">
            <input v-model="unverifiedAck" type="checkbox" />
            {{ t('admin.upstreamSync.config.unverifiedAck') }}
          </label>
        </div>
        <ul v-if="plan.warnings?.length" class="mt-3 space-y-1 text-sm text-amber-700 dark:text-amber-300">
          <li v-for="(warning, i) in plan.warnings" :key="i">{{ warning }}</li>
        </ul>
        <div class="mt-4 overflow-x-auto">
          <table class="min-w-full text-left text-sm">
            <thead class="text-gray-500 dark:text-gray-400">
              <tr>
                <th class="py-2 pr-4">{{ t('admin.upstreamSync.onboard.groupColumn') }}</th>
                <th class="py-2 pr-4">{{ t('admin.upstreamSync.onboard.actionColumn') }}</th>
                <th class="py-2 pr-4">{{ t('admin.upstreamSync.onboard.modelsColumn') }}</th>
                <th class="py-2">{{ t('admin.upstreamSync.onboard.rateColumn') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="group in plan.groups"
                :key="group.upstream_group_id"
                class="border-t border-gray-100 dark:border-gray-800"
              >
                <td class="py-2 pr-4 text-gray-900 dark:text-white">
                  {{ group.text.suggested_name || group.text.current_name || t('admin.upstreamSync.onboard.unnamed') }}
                </td>
                <td class="py-2 pr-4">{{ decisionLabel(group) }}</td>
                <td class="py-2 pr-4">{{ group.model_count }}</td>
                <td class="py-2">{{ group.target_rate }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="mt-4 flex flex-wrap items-center gap-3">
          <button
            type="button"
            class="btn btn-primary"
            :disabled="confirming || discovering || !upstreamId || pendingAutoApplyBlocked || (unverifiedPlatforms.length > 0 && !unverifiedAck)"
            @click="handleConfirm"
          >
            {{ confirming ? t('admin.upstreamSync.onboard.confirming') : t('admin.upstreamSync.onboard.confirm') }}
          </button>
          <label class="flex items-center gap-2 text-sm text-gray-600 dark:text-gray-300">
            <input v-model="smokeTest" type="checkbox" />
            {{ t('admin.upstreamSync.onboard.smoke') }}
          </label>
        </div>
      </section>

      <section v-if="result">
        <h3 class="text-sm font-medium text-gray-900 dark:text-white">
          {{ t('admin.upstreamSync.onboard.createdTitle') }}
        </h3>
        <ul class="mt-3 space-y-1 text-sm text-gray-700 dark:text-gray-300">
          <li v-for="(item, i) in result.groups" :key="'g' + i">
            {{ t('admin.upstreamSync.onboard.groupLine', { message: item.message || item.status }) }}
          </li>
          <li v-for="(item, i) in result.accounts" :key="'a' + i">
            {{ t('admin.upstreamSync.onboard.accountLine', { message: item.message || item.status }) }}
          </li>
          <li v-for="(warning, i) in result.warnings || []" :key="'w' + i" class="text-amber-700 dark:text-amber-300">
            {{ warning }}
          </li>
        </ul>
      </section>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import easyUpstreamAPI, {
  type EasyUpstreamConfirmResult,
  type EasyUpstreamOnboardResult
} from '@/api/admin/easyUpstream'
import { unverifiedPlatformNames } from '@/views/admin/upstreamSyncDisplay'
import upstreamSyncAPI from '@/api/admin/upstreamSync'

const props = defineProps<{ show: boolean }>()
const emit = defineEmits<{
  close: []
  connected: [upstreamId: string]
}>()

const { t } = useI18n()

type SyncMode = 'manual' | 'daily' | 'hourly'

function emptyForm() {
  return {
    base_url: '',
    email: '',
    password: '',
    api_keys: '',
    prefix: '',
    admin_label: '',
    markup: '1.5',
    sync_mode: 'manual' as SyncMode,
    auto_apply: false
  }
}

const form = ref(emptyForm())
const discovering = ref(false)
const confirming = ref(false)
const smokeTest = ref(false)
const error = ref('')
const plan = ref<EasyUpstreamOnboardResult['plan'] | null>(null)
const decisions = ref<EasyUpstreamOnboardResult['decisions'] | null>(null)
const upstreamId = ref('')
const result = ref<EasyUpstreamConfirmResult | null>(null)
const unverifiedAck = ref(false)
const pendingPriceAck = ref(false)
const unverifiedPlatforms = computed(() => unverifiedPlatformNames(plan.value?.groups))
const pendingPrices = computed(() => plan.value?.upstream?.pricing_source === 'placeholder')
const pendingAutoApplyBlocked = computed(
  () => Boolean(pendingPrices.value && form.value.auto_apply && !pendingPriceAck.value)
)

watch(
  () => props.show,
  (open) => {
    if (!open && result.value) {
      form.value = emptyForm()
      plan.value = null
      decisions.value = null
      result.value = null
      error.value = ''
      upstreamId.value = ''
      smokeTest.value = false
    }
  }
)

function decisionLabel(group: EasyUpstreamOnboardResult['plan']['groups'][number]) {
  const decision = decisions.value?.groups?.find((item) => item.upstream_group_id === group.upstream_group_id)
  if (group.action === 'unmapped' && decision?.action === 'update' && decision.name) {
    return t('admin.upstreamSync.onboard.actionClaim', { name: decision.name })
  }
  return actionLabel(group.action)
}

function actionLabel(action: string) {
  switch (action) {
    case 'unmapped':
      return t('admin.upstreamSync.onboard.actionUnmapped')
    case 'update':
      return t('admin.upstreamSync.onboard.actionUpdate')
    case 'unchanged':
      return t('admin.upstreamSync.onboard.actionUnchanged')
    case 'unsupported':
      return t('admin.upstreamSync.onboard.actionUnsupported')
    case 'disable':
      return t('admin.upstreamSync.onboard.actionDisable')
    default:
      return action
  }
}

function errorMessage(e: unknown, fallback: string) {
  if (e && typeof e === 'object' && 'message' in e && typeof e.message === 'string' && e.message) {
    return e.message
  }
  return fallback
}

function listedAPIKeys(raw: string): string[] {
  return raw
    .split(/\r?\n/)
    .map((item) => item.trim())
    .filter(Boolean)
}

async function handleDiscover() {
  error.value = ''
  result.value = null
  discovering.value = true
  try {
    const markup = Number(form.value.markup)
    const out = await easyUpstreamAPI.onboard({
      id: upstreamId.value || undefined,
      base_url: form.value.base_url.trim(),
      email: form.value.email.trim(),
      password: form.value.password,
      api_keys: listedAPIKeys(form.value.api_keys),
      prefix: form.value.prefix.trim(),
      admin_label: form.value.admin_label.trim(),
      markup: Number.isFinite(markup) ? markup : 1.5,
      sync_mode: form.value.sync_mode,
      auto_apply: form.value.auto_apply
    })
    upstreamId.value = out.config?.id || out.plan?.upstream_id || ''
    plan.value = out.plan
    decisions.value = out.decisions
    if (!form.value.prefix.trim() && out.config?.prefix) {
      form.value.prefix = out.config.prefix
    }
    if (out.plan?.upstream?.pricing_source === 'placeholder' && form.value.auto_apply && !pendingPriceAck.value) {
      const turnedOff = await saveAutoApply(false)
      if (turnedOff) form.value.auto_apply = false
    }
    if (upstreamId.value) emit('connected', upstreamId.value)
  } catch (e: unknown) {
    plan.value = null
    error.value = errorMessage(e, t('admin.upstreamSync.onboard.discoverFailed'))
  } finally {
    discovering.value = false
  }
}

async function saveAutoApply(enabled: boolean): Promise<boolean> {
  if (!upstreamId.value) return false
  const markup = Number(form.value.markup)
  try {
    await upstreamSyncAPI.saveUpstream({
      id: upstreamId.value,
      base_url: form.value.base_url.trim(),
      email: form.value.email.trim(),
      prefix: form.value.prefix.trim(),
      admin_label: form.value.admin_label.trim(),
      markup: Number.isFinite(markup) ? markup : 1.5,
      sync_mode: form.value.sync_mode,
      auto_apply: enabled
    })
    return true
  } catch (e: unknown) {
    error.value = errorMessage(e, t('admin.upstreamSync.onboard.pendingAutoApplyAckRequired'))
    return false
  }
}

async function handleConfirm() {
  if (!upstreamId.value) return
  if (pendingAutoApplyBlocked.value) {
    error.value = t('admin.upstreamSync.onboard.pendingAutoApplyAckRequired')
    return
  }
  error.value = ''
  if (pendingPrices.value && form.value.auto_apply && pendingPriceAck.value) {
    const kept = await saveAutoApply(true)
    if (!kept) return
  }
  confirming.value = true
  try {
    result.value = await easyUpstreamAPI.confirm(upstreamId.value, smokeTest.value)
    emit('connected', upstreamId.value)
  } catch (e: unknown) {
    result.value = null
    error.value = errorMessage(e, t('admin.upstreamSync.onboard.confirmFailed'))
  } finally {
    confirming.value = false
  }
}
</script>
