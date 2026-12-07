<template>
  <AppLayout>
    <div class="space-y-6">
      <!-- 页面标题 -->
      <div>
        <h1 class="text-xl font-semibold text-gray-900 dark:text-white">上游快速接入</h1>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
          填好下面几项即可接通一个上游站点。分组、渠道、定价、账号与主备关系会自动建好，无需手动配置。
        </p>
      </div>

      <!-- 填写指引 -->
      <section class="card p-5">
        <h2 class="mb-3 text-base font-medium text-gray-900 dark:text-white">三步接入</h2>
        <ol class="space-y-2 text-sm text-gray-600 dark:text-gray-300">
          <li><span class="font-medium text-gray-900 dark:text-white">1.</span> 填写「对外分组名」和「上游地址」，选择平台。</li>
          <li><span class="font-medium text-gray-900 dark:text-white">2.</span> 填写要放行的模型，以及每个模型的定价。</li>
          <li><span class="font-medium text-gray-900 dark:text-white">3.</span> 填一条或多条上游 Key，点「先检查一遍」确认无误后保存。</li>
        </ol>
        <p class="mt-3 rounded bg-blue-50 px-3 py-2 text-xs text-blue-700 dark:bg-blue-900/20 dark:text-blue-300">
          多个上游重复以上步骤即可，每个上游各建一个分组，互不影响。
        </p>
      </section>

      <!-- 分组列表 -->
      <section v-for="(group, gi) in form.groups" :key="gi" class="card p-5">
        <div class="mb-4 flex items-center justify-between gap-2">
          <h2 class="text-base font-medium text-gray-900 dark:text-white">
            分组 {{ gi + 1 }}
            <span v-if="group.name" class="ml-2 text-sm font-normal text-gray-500">「{{ group.name }}」</span>
          </h2>
          <button
            v-if="form.groups.length > 1"
            class="btn btn-secondary text-red-600"
            @click="removeGroup(gi)"
          >
            删除这个分组
          </button>
        </div>

        <!-- 基本信息 -->
        <div class="grid gap-4 md:grid-cols-2">
          <div>
            <label class="input-label">对外分组名 <span class="text-red-500">*</span></label>
            <input
              v-model="group.name"
              class="input"
              placeholder="例如：DeepSeek 通道"
              @blur="touch"
            />
            <p class="input-hint">用户会看到这个名称。不要写上游域名或「上游 / 倍率 / 成本」等字样。</p>
            <p v-if="fieldError(gi, 'name')" class="mt-1 text-xs text-red-600">{{ fieldError(gi, 'name') }}</p>
          </div>

          <div>
            <label class="input-label">分组说明</label>
            <input v-model="group.description" class="input" placeholder="例如：DeepSeek 系列模型直连" />
            <p class="input-hint">选填。同样不要暴露上游信息。</p>
          </div>

          <div>
            <label class="input-label">平台 <span class="text-red-500">*</span></label>
            <select v-model="group.platform" class="input" @change="onPlatformChange(gi)">
              <option value="">请选择</option>
              <option v-for="p in platforms" :key="p.id" :value="p.id">
                {{ p.label }}{{ p.supports_messages ? '（支持 Claude Code）' : '（不支持 Claude Code）' }}
              </option>
            </select>
            <p class="input-hint">
              要让 Claude Code 等客户端能用，必须选国产平台；选 OpenAI 兼容则无法使用
              <code>/v1/messages</code>。
            </p>
            <p v-if="fieldError(gi, 'platform')" class="mt-1 text-xs text-red-600">{{ fieldError(gi, 'platform') }}</p>
          </div>

          <div>
            <label class="input-label">渠道名</label>
            <input v-model="group.channel_name" class="input" placeholder="留空则自动用「分组名 + 白名单」" />
            <p class="input-hint">选填，一般不用管。</p>
          </div>
        </div>

        <!-- 生图开关 -->
        <div class="mt-4">
          <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
            <input v-model="group.allow_image_generation" type="checkbox" />
            这个分组用于图像生成
          </label>
          <p class="input-hint">
            勾选后分组才允许调用 <code>/v1/images/generations</code>，不勾选会返回 403。图像生成通常要搭配 OpenAI 兼容平台。
          </p>
        </div>

        <!-- 模型与定价 -->
        <div class="mt-5">
          <div class="mb-2 flex items-center justify-between">
            <label class="input-label mb-0">模型与定价 <span class="text-red-500">*</span></label>
            <button class="btn btn-secondary text-sm" @click="addModel(gi)">添加模型</button>
          </div>
          <p class="input-hint mb-3">
            模型 ID 必须与上游完全一致。填<strong>上游成本价</strong>即可，卖价由下面的加价倍率自动算出，不用自己算小数。
          </p>

          <!-- 加价倍率 -->
          <div class="mb-3 rounded border border-blue-200 bg-blue-50/60 p-3 dark:border-blue-800 dark:bg-blue-900/20">
            <div class="grid gap-3 md:grid-cols-12">
              <div class="md:col-span-4">
                <label class="input-label text-xs">加价倍率（卖价 = 上游成本 × 该值）</label>
                <input
                  v-model="group.markup_multiplier"
                  class="input"
                  type="number"
                  step="0.1"
                  min="0"
                  placeholder="1.5"
                />
              </div>
              <div class="flex items-end md:col-span-8">
                <p class="input-hint mb-1">
                  例：上游 1 元、填 <code>1.5</code> → 你卖 1.5 元。填 <code>1</code> 即平价转售。
                  留空按 1 处理。倍率会直接算进单价，<strong>不要再额外设分组倍率</strong>，否则会乘两次。
                </p>
              </div>
            </div>
          </div>

          <div v-if="group.models.length === 0" class="rounded border border-dashed border-gray-300 p-4 text-center text-sm text-gray-500 dark:border-gray-600">
            还没有模型，点「添加模型」开始填写
          </div>

          <div v-for="(model, mi) in group.models" :key="mi" class="mb-3 rounded border border-gray-200 p-3 dark:border-gray-700">
            <div class="grid gap-3 md:grid-cols-12">
              <div class="md:col-span-4">
                <label class="input-label text-xs">模型 ID</label>
                <input v-model="model.id" class="input" placeholder="例如：deepseek-v4.1-flash" />
              </div>
              <div class="md:col-span-3">
                <label class="input-label text-xs">计费方式</label>
                <select v-model="model.billing_mode" class="input">
                  <option value="token">按 token 计费</option>
                  <option value="per_request">按次计费（图片常用）</option>
                </select>
              </div>
              <template v-if="model.billing_mode === 'token'">
                <div class="md:col-span-2">
                  <label class="input-label text-xs">上游输入成本</label>
                  <input v-model="model.cost_input" class="input" type="number" step="0.01" min="0" placeholder="2.8" />
                  <p class="input-hint text-[11px]">元 / 百万 token</p>
                </div>
                <div class="md:col-span-2">
                  <label class="input-label text-xs">上游输出成本</label>
                  <input v-model="model.cost_output" class="input" type="number" step="0.01" min="0" placeholder="4.2" />
                  <p class="input-hint text-[11px]">元 / 百万 token</p>
                </div>
              </template>
              <template v-else>
                <div class="md:col-span-2">
                  <label class="input-label text-xs">上游单次成本</label>
                  <input v-model="model.cost_per_request" class="input" type="number" step="0.001" min="0" placeholder="0.04" />
                  <p class="input-hint text-[11px]">元 / 次</p>
                </div>
                <div class="md:col-span-2">
                  <label class="input-label text-xs">上游图片输出成本</label>
                  <input v-model="model.cost_image_output" class="input" type="number" step="0.01" min="0" placeholder="30" />
                  <p class="input-hint text-[11px]">元 / 百万 token，可留空</p>
                </div>
              </template>
              <div class="flex items-end md:col-span-1">
                <button class="btn btn-secondary text-red-600" @click="removeModel(gi, mi)">删除</button>
              </div>
            </div>
            <!-- 实时换算预览 -->
            <p v-if="pricingPreview(group, model)" class="mt-2 rounded bg-gray-50 px-2 py-1 text-xs text-gray-600 dark:bg-gray-800 dark:text-gray-300">
              {{ pricingPreview(group, model) }}
            </p>
          </div>
          <p v-if="fieldError(gi, 'models')" class="mt-1 text-xs text-red-600">{{ fieldError(gi, 'models') }}</p>
        </div>

        <!-- 通道（上游 Key） -->
        <div class="mt-5">
          <div class="mb-2 flex items-center justify-between">
            <label class="input-label mb-0">通道（上游 Key） <span class="text-red-500">*</span></label>
            <button class="btn btn-secondary text-sm" @click="addAccount(gi)">再加一条备用通道</button>
          </div>
          <p class="input-hint mb-3">
            第一条是主通道，其余是备用。主通道出问题时会自动切到备用，备用平时不接流量。
          </p>

          <div v-for="(acc, ai) in group.accounts" :key="ai" class="mb-3 rounded border border-gray-200 p-3 dark:border-gray-700">
            <div class="mb-2 flex items-center justify-between">
              <span class="text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ ai === 0 ? '主通道' : `备用通道 ${ai}` }}
              </span>
              <button
                v-if="group.accounts.length > 1"
                class="btn btn-secondary text-sm text-red-600"
                @click="removeAccount(gi, ai)"
              >
                删除
              </button>
            </div>
            <div class="grid gap-3 md:grid-cols-3">
              <div>
                <label class="input-label text-xs">通道名</label>
                <input v-model="acc.name" class="input" placeholder="例如：国产模型通道 A" />
              </div>
              <div>
                <label class="input-label text-xs">上游地址</label>
                <input v-model="acc.base_url" class="input" placeholder="https://上游域名" />
                <p class="input-hint text-xs">填到域名即可，末尾的 /v1 会自动去掉。</p>
              </div>
              <div>
                <label class="input-label text-xs">上游 Key</label>
                <input v-model="acc.api_key" class="input" type="password" placeholder="sk-..." />
              </div>
            </div>
          </div>
          <p v-if="fieldError(gi, 'accounts')" class="mt-1 text-xs text-red-600">{{ fieldError(gi, 'accounts') }}</p>
        </div>
      </section>

      <div>
        <button class="btn btn-secondary" @click="addGroup">再加一个分组</button>
      </div>

      <!-- 检查结果 -->
      <section v-if="preview" class="card p-5">
        <h2 class="mb-3 text-base font-medium text-gray-900 dark:text-white">检查结果</h2>
        <div v-for="(item, i) in preview.items" :key="i" class="mb-3 rounded border border-gray-200 p-3 dark:border-gray-700">
          <div class="flex items-center gap-2">
            <span
              class="rounded px-2 py-0.5 text-xs font-medium"
              :class="item.action === 'create' ? 'bg-green-100 text-green-700 dark:bg-green-900/30 dark:text-green-300' : 'bg-blue-100 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300'"
            >
              {{ item.action === 'create' ? '将新建' : '将更新' }}
            </span>
            <span class="text-sm font-medium text-gray-900 dark:text-white">{{ item.group_name }}</span>
          </div>
          <ul v-if="item.normalizations?.length" class="mt-2 space-y-1 text-xs text-amber-700 dark:text-amber-300">
            <li v-for="(n, ni) in item.normalizations" :key="ni">· {{ n }}</li>
          </ul>
          <ul v-if="item.warnings?.length" class="mt-2 space-y-1 text-xs text-gray-600 dark:text-gray-400">
            <li v-for="(w, wi) in item.warnings" :key="wi">· {{ w }}</li>
          </ul>
        </div>

        <ul v-if="preview.warnings?.length" class="mt-3 space-y-1 rounded bg-amber-50 p-3 text-xs text-amber-700 dark:bg-amber-900/20 dark:text-amber-300">
          <li v-for="(w, i) in preview.warnings" :key="i">⚠ {{ w }}</li>
        </ul>
        <p v-if="preview.require_restart === false" class="mt-3 text-xs text-green-700 dark:text-green-400">
          保存后立即生效，不需要重启服务。
        </p>
      </section>

      <!-- 提交结果 -->
      <section v-if="result" class="card p-5">
        <h2 class="mb-3 text-base font-medium text-green-700 dark:text-green-400">已保存</h2>
        <div v-for="(item, i) in result.items" :key="i" class="mb-2 text-sm text-gray-700 dark:text-gray-300">
          <span class="font-medium">{{ item.group_name }}</span>
          —— 分组 #{{ item.group_id }}，渠道 #{{ item.channel_id }}，账号
          {{ item.account_ids.map((id: number) => '#' + id).join('、') }}
          <ul v-if="item.warnings?.length" class="mt-1 space-y-1 text-xs text-gray-500">
            <li v-for="(w, wi) in item.warnings" :key="wi">· {{ w }}</li>
          </ul>
        </div>
        <p class="mt-3 text-xs text-gray-500">
          接下来到「分组」页面为该分组创建用户密钥，即可对外提供访问。
        </p>
      </section>

      <!-- 错误提示 -->
      <div v-if="error" class="rounded border border-red-300 bg-red-50 p-4 text-sm text-red-700 dark:border-red-700 dark:bg-red-900/20 dark:text-red-300">
        {{ error }}
      </div>

      <!-- 操作按钮 -->
      <div class="flex flex-wrap items-center gap-3">
        <button class="btn btn-secondary" :disabled="checking || saving" @click="handlePreview">
          {{ checking ? '检查中...' : '先检查一遍' }}
        </button>
        <button class="btn btn-primary" :disabled="checking || saving" @click="handleApply">
          {{ saving ? '保存中...' : '保存并生效' }}
        </button>
        <span class="text-xs text-gray-500">建议先点「先检查一遍」，确认无误再保存。</span>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import easyUpstreamAPI from '@/api/admin/easyUpstream'

interface PlatformOption {
  id: string
  label: string
  supports_messages: boolean
  supports_image: boolean
}

interface ModelRow {
  id: string
  billing_mode: string
  // 上游成本价（推荐）：按量为「元/百万 token」，按次为「元/次」
  cost_input: string
  cost_output: string
  cost_per_request: string
  cost_image_output: string
}

interface AccountRow {
  name: string
  base_url: string
  api_key: string
}

interface GroupRow {
  name: string
  description: string
  channel_name: string
  platform: string
  allow_image_generation: boolean
  markup_multiplier: string
  models: ModelRow[]
  accounts: AccountRow[]
}

const platforms = ref<PlatformOption[]>([])
const checking = ref(false)
const saving = ref(false)
const error = ref('')
const preview = ref<any>(null)
const result = ref<any>(null)
const touched = ref(false)

const form = ref<{ groups: GroupRow[] }>({
  groups: [emptyGroup()],
})

function emptyModel(): ModelRow {
  return {
    id: '',
    billing_mode: 'token',
    cost_input: '',
    cost_output: '',
    cost_per_request: '',
    cost_image_output: '',
  }
}

function emptyAccount(): AccountRow {
  return { name: '', base_url: '', api_key: '' }
}

function emptyGroup(): GroupRow {
  return {
    name: '',
    description: '',
    channel_name: '',
    platform: '',
    allow_image_generation: false,
    markup_multiplier: '1.5',
    models: [emptyModel()],
    accounts: [emptyAccount()],
  }
}

onMounted(async () => {
  try {
    platforms.value = await easyUpstreamAPI.platforms()
  } catch {
    // 平台列表拉取失败不阻塞填写，后端仍会校验
  }
})

function touch() {
  touched.value = true
}

function addGroup() {
  form.value.groups.push(emptyGroup())
}

function removeGroup(gi: number) {
  form.value.groups.splice(gi, 1)
}

function addModel(gi: number) {
  form.value.groups[gi].models.push(emptyModel())
}

function removeModel(gi: number, mi: number) {
  form.value.groups[gi].models.splice(mi, 1)
}

function addAccount(gi: number) {
  form.value.groups[gi].accounts.push(emptyAccount())
}

function removeAccount(gi: number, ai: number) {
  form.value.groups[gi].accounts.splice(ai, 1)
}

function onPlatformChange(gi: number) {
  const g = form.value.groups[gi]
  // 生图分组默认按次计费，文本分组默认按 token
  const isImage = g.platform === 'openai'
  g.models.forEach((m) => {
    if (!m.id) m.billing_mode = isImage ? 'per_request' : 'token'
  })
}

// 前端只做轻量提示，真正的校验以后端为准
const fieldErrors = computed(() => {
  const map: Record<string, string> = {}
  form.value.groups.forEach((g, gi) => {
    if (!g.name.trim()) map[`${gi}.name`] = '请填写分组名'
    if (!g.platform) map[`${gi}.platform`] = '请选择平台'
    const validModels = g.models.filter((m) => m.id.trim())
    if (validModels.length === 0) map[`${gi}.models`] = '请至少填写一个模型'
    const validAccounts = g.accounts.filter((a) => a.name.trim() && a.base_url.trim() && a.api_key.trim())
    if (validAccounts.length === 0) map[`${gi}.accounts`] = '请至少完整填写一条通道'
  })
  return map
})

function fieldError(gi: number, field: string) {
  return touched.value ? fieldErrors.value[`${gi}.${field}`] : ''
}

function toNumberOrNull(v: string): number | null {
  const s = String(v ?? '').trim()
  if (!s) return null
  const n = Number(s)
  return Number.isFinite(n) ? n : null
}

function buildPayload() {
  return {
    groups: form.value.groups.map((g) => {
      const pricing: Record<string, any> = {}
      const models: string[] = []
      g.models.forEach((m) => {
        const id = m.id.trim()
        if (!id) return
        models.push(id)
        // 只发成本价，最终单价由后端按倍率换算，避免前后端各算一遍产生偏差。
        pricing[id] = {
          billing_mode: m.billing_mode,
          cost_input: toNumberOrNull(m.cost_input),
          cost_output: toNumberOrNull(m.cost_output),
          cost_per_request: toNumberOrNull(m.cost_per_request),
          cost_image_output: toNumberOrNull(m.cost_image_output),
        }
      })
      return {
        name: g.name.trim(),
        description: g.description.trim(),
        channel_name: g.channel_name.trim(),
        platform: g.platform,
        allow_image_generation: g.allow_image_generation,
        markup_multiplier: toNumberOrNull(g.markup_multiplier) ?? 1,
        models,
        pricing,
        accounts: g.accounts
          .filter((a) => a.name.trim() || a.base_url.trim() || a.api_key.trim())
          .map((a) => ({
            name: a.name.trim(),
            base_url: a.base_url.trim(),
            api_key: a.api_key.trim(),
          })),
      }
    }),
  }
}

// 实时算出「成本 × 倍率」后的卖价，让用户在提交前就能核对。
// 仅作提示，真正写入的数值以后端换算为准。
function pricingPreview(group: GroupRow, model: ModelRow): string {
  const markup = toNumberOrNull(group.markup_multiplier)
  const m = markup && markup > 0 ? markup : 1
  const fmt = (n: number) => {
    // 消掉浮点尾零，1e-6 量级要保留足够有效位
    const s = n.toFixed(12)
    return s.includes('.') ? s.replace(/0+$/, '').replace(/\.$/, '') : s
  }

  if (model.billing_mode === 'per_request') {
    const cost = toNumberOrNull(model.cost_per_request)
    if (cost === null) return ''
    const parts = [`卖 ${fmt(cost * m)} 元/次`]
    const img = toNumberOrNull(model.cost_image_output)
    if (img !== null) {
      parts.push(`图片输出 ${fmt((img * m) / 1_000_000)} 元/token`)
    }
    return `成本 ${fmt(cost)} 元/次 × 倍率 ${m} → ${parts.join('，')}`
  }

  const cin = toNumberOrNull(model.cost_input)
  const cout = toNumberOrNull(model.cost_output)
  if (cin === null && cout === null) return ''
  const parts: string[] = []
  if (cin !== null) parts.push(`输入 ${fmt((cin * m) / 1_000_000)}`)
  if (cout !== null) parts.push(`输出 ${fmt((cout * m) / 1_000_000)}`)
  return `成本（输入 ${cin ?? '未填'} / 输出 ${cout ?? '未填'}）元每百万 token × 倍率 ${m} → 卖 ${parts.join(' / ')} 元每 token`
}

async function handlePreview() {
  touched.value = true
  error.value = ''
  result.value = null
  checking.value = true
  try {
    preview.value = await easyUpstreamAPI.preview(buildPayload())
  } catch (e: any) {
    preview.value = null
    error.value = e?.response?.data?.message || e?.message || '检查失败'
  } finally {
    checking.value = false
  }
}

async function handleApply() {
  touched.value = true
  error.value = ''
  preview.value = null
  saving.value = true
  try {
    result.value = await easyUpstreamAPI.apply(buildPayload())
  } catch (e: any) {
    result.value = null
    error.value = e?.response?.data?.message || e?.message || '保存失败'
  } finally {
    saving.value = false
  }
}
</script>
