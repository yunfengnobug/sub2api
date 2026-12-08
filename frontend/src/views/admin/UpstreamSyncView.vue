<template>
  <AppLayout>
      <div class="space-y-6">
      <div
        v-if="(currentUpstream?.consecutive_failures || 0) >= 2"
        class="rounded-lg border border-red-300 bg-red-50 p-4 text-sm text-red-700 dark:border-red-800 dark:bg-red-950/40 dark:text-red-200"
      >
        {{
          t('admin.upstreamSync.config.failureNotice', {
            count: currentUpstream?.consecutive_failures || 0,
            error: currentUpstream?.last_error || ''
          })
        }}
      </div>
      <!-- 页面标题 -->
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 class="text-xl font-semibold text-gray-900 dark:text-white">{{ t('admin.upstreamSync.title') }}</h1>
          <p class="mt-1 max-w-3xl text-sm text-gray-500 dark:text-gray-400">{{ t('admin.upstreamSync.description') }}</p>
        </div>
        <button type="button" class="btn btn-primary" @click="openOnboard">
          {{ t('admin.upstreamSync.onboard.open') }}
        </button>
      </div>

      <!-- 上游配置 -->
      <section class="card p-5">
        <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
          <h2 class="text-base font-medium text-gray-900 dark:text-white">
            {{ t('admin.upstreamSync.config.title') }}
          </h2>
          <div class="flex flex-wrap items-center gap-2">
            <select
              v-if="upstreams.length"
              v-model="selectedUpstreamId"
              class="input"
              @change="onSelectUpstream"
            >
              <option v-for="u in upstreams" :key="u.id" :value="u.id">
                [{{ u.prefix }}] {{ u.admin_label || u.name || u.base_url }}
              </option>
            </select>
            <button class="btn btn-secondary" @click="startNewUpstream">
              {{ t('admin.upstreamSync.config.addUpstream') }}
            </button>
            <button
              v-if="selectedUpstreamId && upstreams.length"
              class="btn btn-secondary text-red-600"
              :disabled="deletingUpstream"
              @click="handleDeleteUpstream"
            >
              {{ t('admin.upstreamSync.config.deleteUpstream') }}
            </button>
            <span v-if="currentUpstream?.last_error" class="text-sm font-medium text-red-600 dark:text-red-400">
              {{ t('admin.upstreamSync.config.lastError') }}：{{ currentUpstream.last_error }}
            </span>
          </div>
        </div>
        <div class="grid gap-4 md:grid-cols-2">
          <div>
            <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
              {{ t('admin.upstreamSync.config.baseUrl') }}
            </label>
            <input v-model="configForm.base_url" class="input w-full" placeholder="https://" autocomplete="off" />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.upstreamSync.config.baseUrlHint') }}
            </p>
          </div>
          <div>
            <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
              {{ t('admin.upstreamSync.config.email') }}
            </label>
            <input v-model="configForm.email" class="input w-full" autocomplete="off" />
          </div>
          <div>
            <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
              {{ t('admin.upstreamSync.config.prefix') }}
            </label>
            <input v-model="configForm.prefix" class="input w-full" placeholder="UP1" maxlength="12" />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.upstreamSync.config.prefixHint') }}
            </p>
          </div>
          <div>
            <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
              {{ t('admin.upstreamSync.config.name') }}
            </label>
            <input v-model="configForm.name" class="input w-full" :placeholder="t('admin.upstreamSync.config.nameHint')" />
          </div>
          <div>
            <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
              {{ t('admin.upstreamSync.config.password') }}
              <span v-if="currentUpstream?.has_password" class="text-xs text-gray-400">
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
            <input v-model.number="configForm.markup" type="number" step="0.01" min="1" class="input w-full" />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.upstreamSync.config.markupHint') }}
            </p>
            <button class="btn btn-secondary mt-2" :disabled="recalculating" @click="handleRecalculate">
              {{ recalculating ? t('admin.upstreamSync.config.recalculating') : t('admin.upstreamSync.config.recalculate') }}
            </button>
          </div>
          <div class="md:col-span-2">
            <div class="mb-1 flex items-center justify-between gap-2">
              <span class="text-sm text-gray-600 dark:text-gray-300">{{ t('admin.upstreamSync.config.overrides') }}</span>
              <button type="button" class="btn btn-secondary" @click="addMarkupOverride">
                {{ t('admin.upstreamSync.config.addOverride') }}
              </button>
            </div>
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamSync.config.overridesHint') }}</p>
            <div
              v-for="(row, index) in configForm.markup_overrides"
              :key="index"
              class="mt-2 grid gap-2 md:grid-cols-[10rem_1fr_8rem_auto]"
            >
              <select v-model="row.scope" class="input">
                <option value="platform">{{ t('admin.upstreamSync.config.overridePlatform') }}</option>
                <option value="model">{{ t('admin.upstreamSync.config.overrideModel') }}</option>
              </select>
              <input v-model="row.match" class="input" :placeholder="t('admin.upstreamSync.config.overrideMatch')" />
              <input v-model.number="row.markup" type="number" min="1" step="0.01" class="input" />
              <button type="button" class="btn btn-secondary" @click="removeMarkupOverride(index)">
                {{ t('admin.upstreamSync.config.removeOverride') }}
              </button>
            </div>
          </div>
          <div>
            <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
              {{ t('admin.upstreamSync.config.adminLabel') }}
            </label>
            <input v-model="configForm.admin_label" class="input w-full" />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.upstreamSync.config.adminLabelHint') }}
            </p>
          </div>
          <div>
            <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
              {{ t('admin.upstreamSync.config.syncMode') }}
            </label>
            <select v-model="configForm.sync_mode" class="input w-full">
              <option value="manual">{{ t('admin.upstreamSync.config.syncManual') }}</option>
              <option value="daily">{{ t('admin.upstreamSync.config.syncDaily') }}</option>
              <option value="hourly">{{ t('admin.upstreamSync.config.syncHourly') }}</option>
            </select>
          </div>
          <div class="md:col-span-2">
            <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
              {{ t('admin.upstreamSync.config.apiKeys') }}
              <span v-if="currentUpstream?.api_key_count" class="text-xs text-gray-400">
                （{{ t('admin.upstreamSync.config.apiKeysKept', { count: currentUpstream.api_key_count }) }}）
              </span>
            </label>
            <textarea v-model="configForm.api_keys" class="input min-h-[6rem] w-full" autocomplete="off" />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.upstreamSync.config.apiKeysHint') }}
            </p>
          </div>
          <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300 md:col-span-2">
            <input v-model="configForm.auto_apply" type="checkbox" />
            {{ t('admin.upstreamSync.config.autoApply') }}
          </label>
          <div class="md:col-span-2">
            <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
              <input v-model="configForm.overwrite_group_names" type="checkbox" />
              {{ t('admin.upstreamSync.config.overwriteGroupNames') }}
            </label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.upstreamSync.config.overwriteGroupNamesHint') }}
            </p>
          </div>
          <div
            v-if="unverifiedPlatforms.length && enablingScheduledSync"
            class="md:col-span-2 rounded-lg border border-red-300 bg-red-50 p-3 text-sm text-red-800 dark:border-red-700 dark:bg-red-950/40 dark:text-red-100"
          >
            <p>{{ t('admin.upstreamSync.config.unverifiedPlatforms', { platforms: unverifiedPlatforms.join('、') }) }}</p>
            <label class="mt-2 flex items-center gap-2">
              <input v-model="unverifiedAck" type="checkbox" />
              {{ t('admin.upstreamSync.config.unverifiedAck') }}
            </label>
          </div>
        </div>
        <div class="mt-4 flex flex-wrap items-center gap-2">
          <button class="btn btn-primary" :disabled="savingConfig" @click="handleSaveUpstream">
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
        <p
          v-if="currentUpstream?.pricing_source === 'placeholder'"
          class="mt-3 text-sm text-amber-700 dark:text-amber-300"
        >
          {{ t('admin.upstreamSync.onboard.pricingPending') }}
        </p>
        <p
          v-else-if="currentUpstream && currentUpstream.plaza_enabled === false"
          class="mt-3 text-sm text-gray-600 dark:text-gray-300"
        >
          {{ t('admin.upstreamSync.onboard.plazaOff') }}
        </p>
      </section>

      <section class="card p-5">
        <div>
          <h2 class="text-base font-medium text-gray-900 dark:text-white">
            {{ t('admin.upstreamSync.pendingPrices.title') }}
          </h2>
          <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
            {{ t('admin.upstreamSync.pendingPrices.hint') }}
          </p>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.upstreamSync.pendingPrices.example') }}
          </p>
        </div>
        <p v-if="!pendingModels.length" class="mt-3 text-sm text-gray-500 dark:text-gray-400">
          {{ t('admin.upstreamSync.pendingPrices.empty') }}
        </p>
        <div v-else class="mt-3 overflow-x-auto">
          <table class="min-w-full text-left text-sm">
            <thead class="text-gray-500 dark:text-gray-400">
              <tr>
                <th class="py-2 pr-4">{{ t('admin.upstreamSync.pendingPrices.model') }}</th>
                <th class="py-2 pr-4">{{ t('admin.upstreamSync.pendingPrices.group') }}</th>
                <th class="py-2">{{ t('admin.upstreamSync.pendingPrices.channel') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="model in pendingModels"
                :key="model.upstream_group_id + ':' + model.model"
                class="border-t border-gray-100 dark:border-gray-800"
              >
                <td class="py-2 pr-4 text-gray-900 dark:text-white">{{ model.model }}</td>
                <td class="py-2 pr-4">{{ model.local_group_name || model.upstream_group_name || '—' }}</td>
                <td class="py-2">
                  <span v-if="model.writable" class="text-green-700 dark:text-green-300">
                    {{ t('admin.upstreamSync.pendingPrices.writable') }}
                  </span>
                  <span v-else class="text-amber-700 dark:text-amber-300">
                    {{ t('admin.upstreamSync.pendingPrices.notWritable') }}
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="mt-4">
          <label class="mb-1 block text-sm text-gray-600 dark:text-gray-300">
            {{ t('admin.upstreamSync.pendingPrices.document') }}
          </label>
          <textarea v-model="priceDocument" class="input min-h-[8rem] w-full font-mono text-xs" />
          <div class="mt-2 flex flex-wrap items-center gap-2">
            <label class="btn btn-secondary cursor-pointer">
              {{ t('admin.upstreamSync.pendingPrices.import') }}
              <input type="file" accept="application/json,.json,text/plain" class="hidden" @change="importPriceFile" />
            </label>
            <button class="btn btn-secondary" :disabled="previewingPrices" @click="handlePreviewPrices">
              {{ previewingPrices ? t('admin.upstreamSync.pendingPrices.previewing') : t('admin.upstreamSync.pendingPrices.preview') }}
            </button>
            <button class="btn btn-primary" :disabled="applyingPrices || !pricePreview?.writable" @click="handleApplyPrices">
              {{ applyingPrices ? t('admin.upstreamSync.pendingPrices.applying') : t('admin.upstreamSync.pendingPrices.apply') }}
            </button>
          </div>
        </div>
        <div v-if="pricePreview" class="mt-4 overflow-x-auto">
          <table class="min-w-full text-left text-sm">
            <thead class="text-gray-500 dark:text-gray-400">
              <tr>
                <th class="py-2 pr-4">{{ t('admin.upstreamSync.pendingPrices.model') }}</th>
                <th class="py-2 pr-4">{{ t('admin.upstreamSync.pendingPrices.group') }}</th>
                <th class="py-2 pr-4">{{ t('admin.upstreamSync.pendingPrices.input') }}</th>
                <th class="py-2 pr-4">{{ t('admin.upstreamSync.pendingPrices.output') }}</th>
                <th class="py-2 pr-4">{{ t('admin.upstreamSync.pendingPrices.perRequest') }}</th>
                <th class="py-2">{{ t('admin.upstreamSync.onboard.actionColumn') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="(row, index) in pricePreview.rows"
                :key="index"
                class="border-t border-gray-100 dark:border-gray-800"
              >
                <td class="py-2 pr-4 text-gray-900 dark:text-white">{{ row.model }}</td>
                <td class="py-2 pr-4">{{ row.local_group_name || '—' }}</td>
                <td class="py-2 pr-4">{{ formatPrice(row.input_price) }}</td>
                <td class="py-2 pr-4">{{ formatPrice(row.output_price) }}</td>
                <td class="py-2 pr-4">{{ formatPrice(row.per_request_price) }}</td>
                <td class="py-2" :class="row.status === 'invalid' || row.status === 'failed' ? 'text-red-700 dark:text-red-300' : ''">
                  {{ pendingPriceStatus(row.status) }}
                  <span v-if="row.message"> · {{ row.message }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <section class="card p-5">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 class="text-base font-medium text-gray-900 dark:text-white">
              {{ t('admin.upstreamSync.config.linksTitle') }}
            </h2>
            <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
              {{ t('admin.upstreamSync.config.linksHint') }}
            </p>
          </div>
          <button class="btn btn-secondary" :disabled="backfilling" @click="handleBackfill">
            {{ backfilling ? t('admin.upstreamSync.config.backfilling') : t('admin.upstreamSync.config.backfill') }}
          </button>
        </div>
        <div
          v-if="missingPrefixCount"
          class="mt-3 rounded-lg border border-amber-300 bg-amber-50 p-3 text-sm text-amber-900 dark:border-amber-700 dark:bg-amber-950/30 dark:text-amber-100"
        >
          <p>{{ t('admin.upstreamSync.config.prefixPrompt', { count: missingPrefixCount }) }}</p>
          <button class="btn btn-secondary mt-2" :disabled="backfilling" @click="handleBackfill">
            {{ backfilling ? t('admin.upstreamSync.config.backfilling') : t('admin.upstreamSync.config.backfill') }}
          </button>
        </div>
        <p v-if="!links.length" class="mt-3 text-sm text-gray-500 dark:text-gray-400">
          {{ t('admin.upstreamSync.config.noLinks') }}
        </p>
        <ul v-else class="mt-3 space-y-1 text-sm text-gray-700 dark:text-gray-300">
          <li v-for="link in links" :key="link.upstream_id + ':' + link.local_group_id">
            <template v-if="mappedGroupShowsPrefixBadge(link)">[{{ link.prefix }}] </template>
            <span v-if="link.admin_label">{{ link.admin_label }} · </span>
            {{ link.local_group_name || '#' + link.local_group_id }}
            <span v-if="!link.has_prefix" class="text-amber-700 dark:text-amber-300">
              · {{ t('admin.upstreamSync.config.missingPrefix') }}
            </span>
          </li>
        </ul>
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
          <div class="flex flex-wrap items-center gap-2">
            <label class="flex items-center gap-1 text-sm text-gray-600 dark:text-gray-300">
              <input type="checkbox" v-model="smokeTest" />
              {{ t('admin.upstreamSync.actions.smokeTest') }}
            </label>
            <button class="btn btn-secondary" :disabled="loadingPlan" @click="loadPlan">
              {{ loadingPlan ? t('common.loading') : t('admin.upstreamSync.actions.preview') }}
            </button>
            <button class="btn btn-primary" :disabled="applying" @click="handleApplySafe">
              {{ applying ? t('admin.upstreamSync.actions.applyingSafe') : t('admin.upstreamSync.actions.applySafe') }}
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
            <button class="btn btn-secondary" :disabled="applying" @click="runSync('all')">
              {{ applying ? t('admin.upstreamSync.actions.applying') : t('admin.upstreamSync.actions.syncAll') }}
            </button>
          </div>
        </div>

        <div v-if="currentUpstream" class="mt-3 space-y-1 text-sm text-gray-600 dark:text-gray-300">
          <p>
            {{
              t('admin.upstreamSync.config.statusLine', {
                last: currentUpstream.last_sync_at || '—',
                next: formatNextRun(currentUpstream)
              })
            }}
          </p>
          <p>
            {{
              t(
                currentUpstream.auto_apply
                  ? 'admin.upstreamSync.config.autoPriceApplied'
                  : 'admin.upstreamSync.config.autoPriceReady',
                { count: currentUpstream.pending_safe || 0 }
              )
            }}
          </p>
          <p>{{ t('admin.upstreamSync.config.pendingTextLine', { count: currentUpstream.pending_text || 0 }) }}</p>
          <p v-if="currentUpstream.pending_manual">
            {{ t('admin.upstreamSync.config.manualRemaining', { count: currentUpstream.pending_manual }) }}
          </p>
          <p v-if="currentUpstream.auto_apply" class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.upstreamSync.config.pricePolicy') }}
          </p>
          <p class="text-xs text-gray-500 dark:text-gray-400">
            {{
              t(
                currentUpstream.overwrite_group_names
                  ? 'admin.upstreamSync.config.overwriteNamesOn'
                  : 'admin.upstreamSync.config.overwriteNamesOff'
              )
            }}
          </p>
        </div>
        <p v-if="currentUpstream?.last_summary" class="mt-1 text-sm text-gray-700 dark:text-gray-200">
          {{ currentUpstream.last_summary }}
        </p>

        <div v-if="plan" class="mt-4 rounded-lg bg-gray-50 p-3 text-sm dark:bg-dark-700">
          <span>[{{ plan.prefix }}] {{ plan.upstream.name || plan.upstream.base_url }}</span>
          <span class="mx-2">·</span>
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
              <div v-if="isSelectableGroup(item)" class="flex items-center gap-2">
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
              <span
                v-if="groupDecisions[item.upstream_group_id]?.action.startsWith('bind:')"
                class="text-xs text-gray-500 dark:text-gray-400"
              >
                {{ t('admin.upstreamSync.groups.claimDefault') }}
              </span>
            </div>

            <!-- 上游已消失：选择停用或删除 -->
            <div v-if="item.action === 'disable'" class="mt-3 flex flex-wrap items-center gap-2 text-sm">
              <span class="text-gray-600 dark:text-gray-300">{{ t('admin.upstreamSync.groups.target') }}:</span>
              <select
                v-model="groupDecisions[item.upstream_group_id].action"
                class="input"
                @change="onGroupActionChange(item)"
              >
                <option value="skip">{{ t('admin.upstreamSync.groups.skip') }}</option>
                <option value="disable">{{ t('admin.upstreamSync.actions.disable') }}</option>
                <option value="delete">{{ t('admin.upstreamSync.actions.delete') }}</option>
              </select>
            </div>

            <!-- 删除影响面与迁移目标 -->
            <div
              v-if="groupDecisions[item.upstream_group_id].action === 'delete' && item.impact"
              class="mt-3 rounded-lg bg-red-50 p-3 text-sm dark:bg-red-900/20"
            >
              <p class="text-red-700 dark:text-red-300">
                {{
                  t('admin.upstreamSync.groups.impact', {
                    keys: item.impact.api_key_count,
                    subs: item.impact.subscription_count,
                    requests: item.impact.requests_last_30d
                  })
                }}
              </p>
              <div v-if="item.impact.requires_migration" class="mt-2 flex flex-wrap items-center gap-2">
                <span class="text-gray-700 dark:text-gray-200">{{ t('admin.upstreamSync.groups.migrateTo') }}:</span>
                <select v-model.number="groupDecisions[item.upstream_group_id].migrateToGroupId" class="input">
                  <option :value="null">{{ t('admin.upstreamSync.groups.migrateNone') }}</option>
                  <option v-for="g in migrationTargets(item)" :key="g.id" :value="g.id">
                    {{ g.name }}（#{{ g.id }} · {{ g.platform }}）
                  </option>
                </select>
              </div>
              <p v-else class="mt-2 text-xs text-gray-600 dark:text-gray-300">
                {{ t('admin.upstreamSync.groups.noBinding') }}
              </p>
            </div>

            <!-- 变更明细：定价和文案分开显示 -->
            <div v-if="splitChanges(item.changes).price.length" class="mt-3 rounded-lg border border-sky-200 bg-sky-50/70 p-2 dark:border-sky-800 dark:bg-sky-950/30">
              <p class="text-xs font-medium text-sky-800 dark:text-sky-200">{{ t('admin.upstreamSync.groups.priceChanges') }}</p>
              <ul class="mt-1 space-y-1 text-sm text-gray-700 dark:text-gray-200">
                <li v-for="(c, idx) in splitChanges(item.changes).price" :key="'price-' + idx">
                  <code class="text-xs">{{ c.field }}</code>: {{ formatValue(c.from) }} →
                  <strong>{{ formatValue(c.to) }}</strong>
                </li>
              </ul>
            </div>
            <div v-if="textChangeRows(item).length" class="mt-3 rounded-lg border border-amber-200 bg-amber-50/80 p-2 dark:border-amber-800 dark:bg-amber-950/30">
              <p class="text-xs font-medium text-amber-800 dark:text-amber-200">{{ t('admin.upstreamSync.groups.textChanges') }}</p>
              <ul class="mt-1 space-y-1 text-sm text-gray-700 dark:text-gray-200">
                <li v-for="(c, idx) in textChangeRows(item)" :key="'text-' + idx">
                  <code class="text-xs">{{ c.field }}</code>: {{ formatValue(c.from) }} →
                  <strong>{{ formatValue(c.to) }}</strong>
                </li>
              </ul>
            </div>
            <div v-if="splitChanges(item.changes).other.length" class="mt-3 rounded-lg border border-gray-200 p-2 dark:border-dark-500">
              <p class="text-xs font-medium text-gray-600 dark:text-gray-300">{{ t('admin.upstreamSync.groups.otherChanges') }}</p>
              <ul class="mt-1 space-y-1 text-sm text-gray-600 dark:text-gray-300">
                <li v-for="(c, idx) in splitChanges(item.changes).other" :key="'other-' + idx">
                  <code class="text-xs">{{ c.field }}</code>: {{ formatValue(c.from) }} →
                  <strong>{{ formatValue(c.to) }}</strong>
                </li>
              </ul>
            </div>

            <ul v-if="item.warnings?.length" class="mt-2 space-y-1 text-sm text-amber-600 dark:text-amber-400">
              <li v-for="(w, i) in item.warnings" :key="i">⚠ {{ w }}</li>
            </ul>

            <div v-if="needsTextConfirm(item)" class="mt-3 flex flex-wrap items-center gap-2">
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
                <span class="font-medium text-gray-900 dark:text-white">{{ item.customer_name || item.local_account_name || '—' }}</span>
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
            <p v-if="item.source_label" class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.upstreamSync.accounts.sourceLabel') }}: {{ item.source_label }}
              · {{ t('admin.upstreamSync.accounts.sourceLabelHint') }}
            </p>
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
            <div v-if="item.changes.length" class="mt-2 max-h-60 overflow-auto rounded-lg border border-sky-200 bg-sky-50/70 p-2 dark:border-sky-800 dark:bg-sky-950/30">
              <p class="text-xs font-medium text-sky-800 dark:text-sky-200">{{ t('admin.upstreamSync.groups.priceChanges') }}</p>
              <ul class="mt-1 space-y-1 text-sm text-gray-700 dark:text-gray-200">
                <li v-for="(c, idx) in item.changes" :key="idx">
                  <code class="text-xs">{{ c.field }}</code>: {{ formatValue(c.from) }} →
                  <strong>{{ formatValue(c.to) }}</strong>
                </li>
              </ul>
            </div>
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

        <!-- 冒烟验证结果 -->
        <div v-if="applyResult.verifications?.length" class="mt-4">
          <h3 class="mb-2 text-sm font-medium text-gray-900 dark:text-white">
            {{ t('admin.upstreamSync.result.smokeTitle') }}
            <span class="text-xs font-normal text-gray-500">
              （{{ t('admin.upstreamSync.result.smokeCost', { cost: applyResult.smoke_test_cost_usd.toFixed(4) }) }}）
            </span>
          </h3>
          <ul class="space-y-1 text-sm">
            <li v-for="(v, i) in applyResult.verifications" :key="i">
              <span :class="v.ok ? 'text-green-600' : 'text-red-600'">
                [{{ v.ok ? t('admin.upstreamSync.result.smokeOk') : 'HTTP ' + v.http_status }}]
              </span>
              {{ v.account_name }} · {{ v.platform }} · {{ v.model }}
              <template v-if="v.message"> — {{ v.message }}</template>
            </li>
          </ul>
        </div>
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

    <UpstreamOnboardDialog :show="showOnboard" @close="closeOnboard" @connected="handleOnboarded" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import UpstreamOnboardDialog from '@/components/admin/UpstreamOnboardDialog.vue'
import { useAppStore } from '@/stores/app'
import upstreamSyncAPI, {
  type UpstreamSyncApplyResult,
  type UpstreamSyncConfigView,
  type UpstreamSyncGroupItem,
  type UpstreamSyncLinkView,
  type UpstreamSyncMarkupOverride,
  type UpstreamSyncPendingModel,
  type UpstreamSyncPendingPricePreview,
  type UpstreamSyncPlan,
  type UpstreamSyncTestResult
} from '@/api/admin/upstreamSync'
import { mappedGroupShowsPrefixBadge, preferredGroupClaim, unverifiedPlatformNames } from '@/views/admin/upstreamSyncDisplay'

const { t } = useI18n()
const appStore = useAppStore()
const route = useRoute()
const router = useRouter()

type Scope = 'all' | 'groups' | 'accounts' | 'models' | 'pricing' | 'plaza'
type SyncMode = 'manual' | 'daily' | 'hourly'

function asSyncMode(value: string | undefined): SyncMode {
  if (value === 'daily' || value === 'hourly') return value
  return 'manual'
}

function listedAPIKeys(raw: string): string[] {
  return raw
    .split(/\r?\n/)
    .map((item) => item.trim())
    .filter(Boolean)
}

function onboardQueryOpen(value: unknown): boolean {
  const flag = Array.isArray(value) ? value[0] : value
  return flag === '1' || flag === 'true'
}

interface GroupDecisionState {
  selected: boolean
  action: string
  localGroupId: number | null
  name: string
  description: string
  isExclusive: boolean
  confirmText: boolean
  migrateToGroupId: number | null
}

interface AccountDecisionState {
  selected: boolean
  action: string
  localAccountId: number | null
}

const upstreams = ref<UpstreamSyncConfigView[]>([])
const selectedUpstreamId = ref('')
const currentUpstream = computed(() => upstreams.value.find((u) => u.id === selectedUpstreamId.value) ?? null)
const configForm = reactive({
  id: '',
  name: '',
  admin_label: '',
  prefix: '',
  base_url: '',
  email: '',
  password: '',
  api_keys: '',
  markup: 1.5,
  markup_overrides: [] as UpstreamSyncMarkupOverride[],
  sync_mode: 'manual' as SyncMode,
  auto_apply: false,
  overwrite_group_names: false
})
const showOnboard = ref(false)
const savingConfig = ref(false)
const recalculating = ref(false)
const backfilling = ref(false)
const links = ref<UpstreamSyncLinkView[]>([])
const missingPrefixCount = computed(() => links.value.filter((link) => !link.has_prefix).length)
const pendingModels = ref<UpstreamSyncPendingModel[]>([])
const priceDocument = ref('')
const pricePreview = ref<UpstreamSyncPendingPricePreview | null>(null)
const previewingPrices = ref(false)
const applyingPrices = ref(false)
const deletingUpstream = ref(false)
const testing = ref(false)
const testResult = ref<UpstreamSyncTestResult | null>(null)
const smokeTest = ref(true)

const plan = ref<UpstreamSyncPlan | null>(null)
const unverifiedAck = ref(false)
const unverifiedPlatforms = computed(() => unverifiedPlatformNames(plan.value?.groups))
const enablingScheduledSync = computed(() => configForm.sync_mode !== 'manual' || configForm.auto_apply)
watch([unverifiedPlatforms, () => configForm.sync_mode, () => configForm.auto_apply], () => {
  unverifiedAck.value = false
})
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
    disable: t('admin.upstreamSync.actions.disable'),
    delete: t('admin.upstreamSync.actions.delete'),
    missing: t('admin.upstreamSync.actions.missing'),
    unsupported: t('admin.upstreamSync.actions.unsupported'),
    skip: t('admin.upstreamSync.actions.skip')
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
    case 'delete':
      return 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300'
    case 'unmapped':
    case 'missing':
      return 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300'
    case 'unsupported':
      return 'bg-purple-100 text-purple-700 dark:bg-purple-900/40 dark:text-purple-300'
    default:
      return 'bg-gray-100 text-gray-600 dark:bg-dark-600 dark:text-gray-300'
  }
}

// 未适配平台与「尚未确认消失」的分组只读展示，不允许勾选执行。
function isSelectableGroup(item: UpstreamSyncGroupItem): boolean {
  return item.action !== 'unsupported' && item.action !== 'missing'
}

// 只有会写入名称 / 描述的分组才需要文案确认。
function needsTextConfirm(item: UpstreamSyncGroupItem): boolean {
  if (!isSelectableGroup(item)) return false
  const decision = groupDecisions[item.upstream_group_id]
  if (!decision) return false
  return decision.action === 'create' || decision.action === 'update' || decision.action.startsWith('bind:')
}

// 删除分组时可选的迁移目标：启用状态、且不是分组本身。
function migrationTargets(item: UpstreamSyncGroupItem) {
  return (plan.value?.local_groups || []).filter(
    (g) => g.status === 'active' && g.id !== item.local_group_id
  )
}

function isPriceField(field: string): boolean {
  const leaf = field.includes('.') ? field.slice(field.lastIndexOf('.') + 1) : field
  return leaf.includes('price') || leaf === 'rate_multiplier' || leaf === 'billing_mode' || leaf === 'intervals'
}

function splitChanges(changes: Array<{ field: string; from?: unknown; to?: unknown }>) {
  const price: typeof changes = []
  const other: typeof changes = []
  for (const change of changes || []) {
    if (isPriceField(change.field)) price.push(change)
    else other.push(change)
  }
  return { price, other }
}

function textChangeRows(item: UpstreamSyncGroupItem) {
  const text = item.text
  if (!text) return []
  const rows: Array<{ field: string; from: string; to: string }> = []
  if ((text.current_name || '') !== (text.suggested_name || '') && (text.needs_confirm || text.suggested_name)) {
    rows.push({ field: 'name', from: text.current_name, to: text.suggested_name })
  }
  if (
    (text.current_description || '') !== (text.suggested_description || '') &&
    (text.needs_confirm || text.suggested_description)
  ) {
    rows.push({ field: 'description', from: text.current_description, to: text.suggested_description })
  }
  return rows
}

function formatNextRun(upstream: { next_run_at?: string; sync_mode?: string } | null | undefined): string {
  if (!upstream?.next_run_at) return '—'
  if (upstream.sync_mode !== 'daily') return upstream.next_run_at
  const date = new Date(upstream.next_run_at)
  if (Number.isNaN(date.getTime())) return upstream.next_run_at
  const formatted = new Intl.DateTimeFormat('sv-SE', {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23'
  }).format(date)
  return t('admin.upstreamSync.config.nextRunShanghai', { time: formatted })
}

function formatValue(value: unknown): string {
  if (value === null || value === undefined) return '—'
  if (typeof value === 'object') return JSON.stringify(value)
  return String(value)
}

async function loadUpstreams() {
  try {
    const list = await upstreamSyncAPI.listUpstreams()
    upstreams.value = list
    if (!selectedUpstreamId.value || !list.some((u) => u.id === selectedUpstreamId.value)) {
      selectedUpstreamId.value = list[0]?.id ?? ''
    }
    fillConfigForm()
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.upstreamSync.config.loadFailed'))
  }
}

function fillConfigForm() {
  const current = currentUpstream.value
  configForm.id = current?.id ?? ''
  configForm.name = current?.name ?? ''
  configForm.admin_label = current?.admin_label ?? ''
  configForm.prefix = current?.prefix ?? ''
  configForm.base_url = current?.base_url ?? ''
  configForm.email = current?.email ?? ''
  configForm.markup = current?.markup ?? 1.5
  configForm.markup_overrides = (current?.markup_overrides || []).map((row) => ({ ...row }))
  configForm.password = ''
  configForm.api_keys = ''
  configForm.sync_mode = asSyncMode(current?.sync_mode)
  configForm.auto_apply = current?.auto_apply ?? false
  configForm.overwrite_group_names = current?.overwrite_group_names ?? false
}

async function loadLinks() {
  try {
    links.value = await upstreamSyncAPI.listLinks(selectedUpstreamId.value || undefined)
  } catch {
    links.value = []
  }
}

function addMarkupOverride() {
  configForm.markup_overrides.push({ scope: 'platform', match: '', markup: configForm.markup || 1.5 })
}

function removeMarkupOverride(index: number) {
  configForm.markup_overrides.splice(index, 1)
}

function onSelectUpstream() {
  fillConfigForm()
  plan.value = null
  applyResult.value = null
  testResult.value = null
  pricePreview.value = null
  void loadLinks()
  void loadPendingPrices()
}

async function loadPendingPrices() {
  if (!selectedUpstreamId.value) {
    pendingModels.value = []
    return
  }
  try {
    const list = await upstreamSyncAPI.listPendingPrices(selectedUpstreamId.value)
    pendingModels.value = list.models || []
  } catch {
    pendingModels.value = []
  }
}

function formatPrice(value: number | undefined) {
  if (value === null || value === undefined || Number.isNaN(value)) return '—'
  return String(value)
}

function pendingPriceStatus(status: string) {
  switch (status) {
    case 'write':
      return t('admin.upstreamSync.pendingPrices.statusWrite')
    case 'applied':
      return t('admin.upstreamSync.pendingPrices.statusApplied')
    case 'invalid':
      return t('admin.upstreamSync.pendingPrices.statusInvalid')
    case 'missing_channel':
      return t('admin.upstreamSync.pendingPrices.statusMissing')
    case 'unknown_model':
      return t('admin.upstreamSync.pendingPrices.statusUnknown')
    case 'failed':
      return t('admin.upstreamSync.pendingPrices.statusFailed')
    default:
      return status
  }
}

function importPriceFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  const reader = new FileReader()
  reader.onload = () => {
    priceDocument.value = String(reader.result || '')
    pricePreview.value = null
  }
  reader.readAsText(file)
}

async function handlePreviewPrices() {
  previewingPrices.value = true
  try {
    pricePreview.value = await upstreamSyncAPI.previewPendingPrices(selectedUpstreamId.value || undefined, priceDocument.value)
  } catch (error: any) {
    pricePreview.value = null
    appStore.showError(error?.message || t('admin.upstreamSync.pendingPrices.previewFailed'))
  } finally {
    previewingPrices.value = false
  }
}

async function handleApplyPrices() {
  if (!pricePreview.value?.writable) {
    appStore.showError(t('admin.upstreamSync.pendingPrices.nothingToWrite'))
    return
  }
  applyingPrices.value = true
  try {
    pricePreview.value = await upstreamSyncAPI.applyPendingPrices(selectedUpstreamId.value || undefined, priceDocument.value)
    appStore.showSuccess(t('admin.upstreamSync.pendingPrices.applied', { count: pricePreview.value.applied || 0 }))
    await loadPendingPrices()
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.upstreamSync.pendingPrices.applyFailed'))
  } finally {
    applyingPrices.value = false
  }
}

async function handleBackfill() {
  backfilling.value = true
  try {
    const result = await upstreamSyncAPI.backfillPrefixes(selectedUpstreamId.value || undefined)
    const failed = result.filter((item) => item.status === 'failed' || item.status === 'skipped')
    if (failed.length) {
      appStore.showError(failed.map((item) => item.message || item.status).join('；'))
    }
    await loadLinks()
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.upstreamSync.result.failed'))
  } finally {
    backfilling.value = false
  }
}

function startNewUpstream() {
  selectedUpstreamId.value = ''
  configForm.id = ''
  configForm.name = ''
  configForm.admin_label = ''
  configForm.prefix = ''
  configForm.base_url = ''
  configForm.email = ''
  configForm.markup = 1.5
  configForm.markup_overrides = []
  configForm.password = ''
  configForm.api_keys = ''
  configForm.sync_mode = 'manual'
  configForm.auto_apply = false
  configForm.overwrite_group_names = false
  plan.value = null
  applyResult.value = null
  testResult.value = null
}

function openOnboard() {
  showOnboard.value = true
}

function closeOnboard() {
  showOnboard.value = false
  if (route.query.onboard == null) return
  const query = { ...route.query }
  delete query.onboard
  void router.replace({ path: route.path, query })
}

async function handleOnboarded(upstreamId: string) {
  if (upstreamId) selectedUpstreamId.value = upstreamId
  await loadUpstreams()
  await loadLinks()
}

async function handleSaveUpstream() {
  if (enablingScheduledSync.value && unverifiedPlatforms.value.length && !unverifiedAck.value) {
    appStore.showError(t('admin.upstreamSync.config.unverifiedAckRequired'))
    return
  }
  savingConfig.value = true
  try {
    const apiKeys = listedAPIKeys(configForm.api_keys)
    const data = await upstreamSyncAPI.saveUpstream({
      id: configForm.id || undefined,
      name: configForm.name || undefined,
      admin_label: configForm.admin_label,
      prefix: configForm.prefix,
      base_url: configForm.base_url,
      email: configForm.email,
      password: configForm.password || undefined,
      ...(apiKeys.length ? { api_keys: apiKeys } : {}),
      markup: configForm.markup,
      markup_overrides: configForm.markup_overrides,
      sync_mode: configForm.sync_mode,
      auto_apply: configForm.auto_apply,
      overwrite_group_names: configForm.overwrite_group_names
    })
    configForm.password = ''
    configForm.api_keys = ''
    selectedUpstreamId.value = data.id
    await loadUpstreams()
    appStore.showSuccess(t('admin.upstreamSync.config.saved'))
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.upstreamSync.config.saveFailed'))
  } finally {
    savingConfig.value = false
  }
}

async function handleDeleteUpstream() {
  if (!selectedUpstreamId.value) return
  deletingUpstream.value = true
  try {
    await upstreamSyncAPI.deleteUpstream(selectedUpstreamId.value)
    selectedUpstreamId.value = ''
    plan.value = null
    applyResult.value = null
    await loadUpstreams()
    appStore.showSuccess(t('admin.upstreamSync.config.deleted'))
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.upstreamSync.config.deleteFailed'))
  } finally {
    deletingUpstream.value = false
  }
}

async function handleTest() {
  testing.value = true
  try {
    testResult.value = await upstreamSyncAPI.testConnection(selectedUpstreamId.value || undefined)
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
    // 删除类动作默认不勾选：破坏性操作必须显式确认。
    const unmapped = item.action === 'unmapped'
    const readOnly = item.action === 'unsupported' || item.action === 'missing'
    const claim = unmapped ? preferredGroupClaim(item.candidates) : null
    groupDecisions[item.upstream_group_id] = {
      selected: !readOnly && (item.action === 'create' || item.action === 'update' || !!claim),
      action: claim ? 'bind:' + claim.local_group_id : unmapped ? 'skip' : readOnly ? 'skip' : item.action,
      localGroupId: claim ? claim.local_group_id : item.local_group_id,
      name: claim
        ? claim.name
        : unmapped
          ? item.text.suggested_name || item.text.upstream_name
          : item.text.suggested_name || item.text.current_name || '',
      description: claim
        ? claim.description || ''
        : item.text.suggested_description || item.text.current_description || '',
      isExclusive: claim ? !!claim.is_exclusive : item.is_exclusive,
      confirmText: false,
      migrateToGroupId: null
    }
  }
  for (const item of data.accounts) {
    // 软删账号默认不勾选：需要管理员显式确认。
    accountDecisions[item.upstream_key_id] = {
      selected:
        item.action === 'create' || item.action === 'update' || item.action === 'disable',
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
  if (decision.action === 'disable' || decision.action === 'delete') {
    // 破坏性动作必须由管理员显式勾选。
    decision.selected = true
    decision.confirmText = false
    decision.migrateToGroupId = null
  }
}

async function handleRecalculate() {
  recalculating.value = true
  try {
    const data = await upstreamSyncAPI.recalculate(
      selectedUpstreamId.value || undefined,
      configForm.markup,
      configForm.markup_overrides
    )
    plan.value = data
    if (data.pending_models) pendingModels.value = data.pending_models
    seedDecisions(data)
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.upstreamSync.plan.loadFailed'))
  } finally {
    recalculating.value = false
  }
}

async function loadPlan() {
  loadingPlan.value = true
  try {
    const data = await upstreamSyncAPI.preview(selectedUpstreamId.value || undefined)
    plan.value = data
    if (data.pending_models) pendingModels.value = data.pending_models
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
    const res = await upstreamSyncAPI.generatePriceText(
      selectedUpstreamId.value || undefined,
      textModal.item.upstream_group_id,
      configForm.markup
    )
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
    if (!needsTextConfirm(item)) return false
    return item.text.needs_confirm && !decision.confirmText
  })
}

async function handleApplySafe() {
  applying.value = true
  try {
    applyResult.value = await upstreamSyncAPI.applySafe(selectedUpstreamId.value || undefined)
    await loadUpstreams()
    await loadLinks()
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.upstreamSync.result.failed'))
  } finally {
    applying.value = false
  }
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
      .filter((item) => isSelectableGroup(item))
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
          confirm_text: decision.confirmText,
          migrate_to_group_id: decision.migrateToGroupId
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

    applyResult.value = await upstreamSyncAPI.apply({
      upstream_id: selectedUpstreamId.value || undefined,
      groups,
      accounts,
      smoke_test: smokeTest.value
    })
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

watch(
  () => route.query.onboard,
  (value) => {
    if (onboardQueryOpen(value)) showOnboard.value = true
  },
  { immediate: true }
)

onMounted(() => {
  void loadUpstreams().then(() => {
    void loadLinks()
    void loadPendingPrices()
  })
})
</script>
