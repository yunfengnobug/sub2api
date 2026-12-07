<template>
  <AppLayout>
    <div class="space-y-6">
      <div>
        <h1 class="text-xl font-semibold text-gray-900 dark:text-white">上游快速接入</h1>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
          填写站点地址和登录账号或 API Key。系统会发现分组、模型和价格，确认后一次创建带前缀的分组，并记入上游同步。
        </p>
      </div>

      <section class="card p-5">
        <h2 class="mb-4 text-base font-medium text-gray-900 dark:text-white">连接信息</h2>
        <div class="grid gap-4 md:grid-cols-2">
          <div class="md:col-span-2">
            <label class="input-label">上游站点地址 <span class="text-red-500">*</span></label>
            <input v-model="form.base_url" class="input" placeholder="https://relay.example.com" />
            <p class="input-hint">填站点根地址即可。各平台的接口路径会按平台自动补上，用户看到的分组名不会带这个地址。</p>
          </div>
          <div>
            <label class="input-label">登录邮箱</label>
            <input v-model="form.email" class="input" placeholder="operator@example.com" autocomplete="off" />
          </div>
          <div>
            <label class="input-label">登录密码</label>
            <input v-model="form.password" class="input" type="password" autocomplete="new-password" />
          </div>
          <div class="md:col-span-2">
            <label class="input-label">API Key</label>
            <textarea
              v-model="form.api_keys"
              class="input min-h-[6rem]"
              placeholder="每行一把。广场关闭时用它拉取模型列表。可与登录账号同时填写。"
            />
          </div>
          <div>
            <label class="input-label">前缀</label>
            <input v-model="form.prefix" class="input" placeholder="留空则按 UP1、UP2 自动生成" maxlength="12" />
            <p class="input-hint">会出现在用户可见的分组名前，例如 [UP1] DeepSeek 通道。不要写域名。</p>
          </div>
          <div>
            <label class="input-label">后台备注</label>
            <input v-model="form.admin_label" class="input" placeholder="只给管理员看，不会出现在用户侧" />
          </div>
          <div>
            <label class="input-label">加价倍率</label>
            <input v-model="form.markup" class="input" type="number" min="1" step="0.01" />
            <p class="input-hint">用户价格 = 上游标价 × 上游分组倍率 × 这里的加价。填 1 表示不加价，默认 1.5。</p>
          </div>
          <div>
            <label class="input-label">同步频率</label>
            <select v-model="form.sync_mode" class="input">
              <option value="manual">只手动同步</option>
              <option value="daily">每天同步</option>
              <option value="hourly">每小时同步</option>
            </select>
          </div>
        </div>
        <label class="mt-4 flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
          <input v-model="form.auto_apply" type="checkbox" />
          定时同步时自动应用安全的价格、模型和 Key 变更
        </label>
        <div class="mt-4">
          <button class="btn btn-secondary" :disabled="discovering || confirming" @click="handleDiscover">
            {{ discovering ? '正在发现…' : '发现分组和模型' }}
          </button>
        </div>
      </section>

      <section v-if="error" class="card border border-red-200 p-4 text-sm text-red-700 dark:border-red-900 dark:text-red-300">
        {{ error }}
      </section>

      <section v-if="plan" class="card p-5">
        <h2 class="text-base font-medium text-gray-900 dark:text-white">发现结果</h2>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
          前缀 [{{ plan.prefix }}]，加价 {{ plan.markup }}。
          {{ plan.upstream.plaza_enabled ? '模型广场已开启。' : '模型广场未开启，已改用 Key 和分组信息。' }}
          共 {{ plan.upstream.group_count }} 个分组、{{ plan.upstream.model_count }} 个模型、{{ plan.upstream.key_count }} 把 Key。
          <span v-if="plan.upstream.pricing_source === 'placeholder'">价格待核价，确认后不会把空价格写入渠道。</span>
          <span v-else-if="plan.upstream.pricing_source === 'channels'">价格来自可用渠道的标价。</span>
          <span v-else>价格来自模型广场标价。</span>
        </p>
        <ul v-if="plan.warnings?.length" class="mt-3 space-y-1 text-sm text-amber-700 dark:text-amber-300">
          <li v-for="(warning, i) in plan.warnings" :key="i">{{ warning }}</li>
        </ul>
        <div class="mt-4 overflow-x-auto">
          <table class="min-w-full text-left text-sm">
            <thead class="text-gray-500 dark:text-gray-400">
              <tr>
                <th class="py-2 pr-4">分组名</th>
                <th class="py-2 pr-4">处理</th>
                <th class="py-2 pr-4">模型</th>
                <th class="py-2">目标倍率</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="group in plan.groups" :key="group.upstream_group_id" class="border-t border-gray-100 dark:border-gray-800">
                <td class="py-2 pr-4 text-gray-900 dark:text-white">
                  {{ group.text.suggested_name || group.text.current_name || '未命名' }}
                </td>
                <td class="py-2 pr-4">{{ actionLabel(group.action) }}</td>
                <td class="py-2 pr-4">{{ group.model_count }}</td>
                <td class="py-2">{{ group.target_rate }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="mt-4 flex flex-wrap items-center gap-3">
          <button class="btn btn-primary" :disabled="confirming || discovering || !upstreamId" @click="handleConfirm">
            {{ confirming ? '正在创建…' : '确认并创建' }}
          </button>
          <label class="flex items-center gap-2 text-sm text-gray-600 dark:text-gray-300">
            <input v-model="smokeTest" type="checkbox" />
            创建后对新建账号做一次连通检查
          </label>
        </div>
      </section>

      <section v-if="result" class="card p-5">
        <h2 class="text-base font-medium text-gray-900 dark:text-white">创建结果</h2>
        <ul class="mt-3 space-y-1 text-sm text-gray-700 dark:text-gray-300">
          <li v-for="(item, i) in result.groups" :key="'g' + i">分组：{{ item.message || item.status }}</li>
          <li v-for="(item, i) in result.accounts" :key="'a' + i">账号：{{ item.message || item.status }}</li>
          <li v-for="(warning, i) in result.warnings || []" :key="'w' + i" class="text-amber-700 dark:text-amber-300">
            {{ warning }}
          </li>
        </ul>
      </section>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import easyUpstreamAPI, {
  type EasyUpstreamConfirmResult,
  type EasyUpstreamOnboardResult,
} from '@/api/admin/easyUpstream'

const form = ref({
  base_url: '',
  email: '',
  password: '',
  api_keys: '',
  prefix: '',
  admin_label: '',
  markup: '1.5',
  sync_mode: 'daily' as 'manual' | 'daily' | 'hourly',
  auto_apply: true,
})

const discovering = ref(false)
const confirming = ref(false)
const smokeTest = ref(false)
const error = ref('')
const plan = ref<EasyUpstreamOnboardResult['plan'] | null>(null)
const upstreamId = ref('')
const result = ref<EasyUpstreamConfirmResult | null>(null)

function actionLabel(action: string) {
  switch (action) {
    case 'unmapped':
      return '新建'
    case 'update':
      return '更新'
    case 'unchanged':
      return '保持并核对模型'
    case 'unsupported':
      return '跳过（平台未适配）'
    case 'disable':
      return '需人工确认后停用'
    default:
      return action
  }
}

function errorMessage(e: any, fallback: string) {
  return e?.message || e?.response?.data?.message || fallback
}

async function handleDiscover() {
  error.value = ''
  result.value = null
  discovering.value = true
  try {
    const markup = Number(form.value.markup)
    const out = await easyUpstreamAPI.onboard({
      base_url: form.value.base_url.trim(),
      email: form.value.email.trim(),
      password: form.value.password,
      api_keys: form.value.api_keys
        .split(/\r?\n/)
        .map((item) => item.trim())
        .filter(Boolean),
      prefix: form.value.prefix.trim(),
      admin_label: form.value.admin_label.trim(),
      markup: Number.isFinite(markup) ? markup : 1.5,
      sync_mode: form.value.sync_mode,
      auto_apply: form.value.auto_apply,
    })
    upstreamId.value = out.config?.id || out.plan?.upstream_id || ''
    plan.value = out.plan
  } catch (e: any) {
    plan.value = null
    error.value = errorMessage(e, '发现失败。如果站点地址已保存，可以到上游同步页重试。')
  } finally {
    discovering.value = false
  }
}

async function handleConfirm() {
  if (!upstreamId.value) return
  error.value = ''
  confirming.value = true
  try {
    result.value = await easyUpstreamAPI.confirm(upstreamId.value, smokeTest.value)
  } catch (e: any) {
    result.value = null
    error.value = errorMessage(e, '创建失败')
  } finally {
    confirming.value = false
  }
}
</script>
