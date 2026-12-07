/**
 * Admin Easy Upstream API
 *
 * 上游快速接入：一次提交建好分组、渠道、定价、账号与主备关系。
 * 上游 Key 只写入，响应里永不回显。
 */

import { apiClient } from '../client'

export interface EasyUpstreamPlatformOption {
  id: string
  label: string
  supports_messages: boolean
  supports_image: boolean
}

/**
 * 单个模型的定价。
 *
 * 推荐填上游成本价（cost_*），卖价由分组 markup_multiplier 自动换算。
 * 单位：按量计费为「元 / 百万 token」，按次计费为「元 / 次」。
 *
 * input_price 等直填字段仍被后端接受（单位为每 1 个 token），
 * 但与 cost_* 互斥，同时填会被拒绝。
 */
export interface EasyUpstreamPricingInput {
  billing_mode: string
  cost_input: number | null
  cost_output: number | null
  cost_per_request: number | null
  cost_image_output: number | null
  /** 直填最终单价（每 token），与 cost_* 二选一 */
  input_price?: number | null
  output_price?: number | null
  per_request_price?: number | null
  image_output_price?: number | null
}

export interface EasyUpstreamAccountInput {
  name: string
  api_key: string
  base_url: string
  concurrency?: number
}

export interface EasyUpstreamGroupInput {
  name: string
  description: string
  channel_name: string
  platform: string
  models: string[]
  pricing: Record<string, EasyUpstreamPricingInput>
  allow_image_generation: boolean
  /** 加价倍率：卖价 = 上游成本 × 该值。未填或 0 按 1 处理。 */
  markup_multiplier?: number
  /**
   * 分组倍率：在最终价上再乘一次。
   * 用 markup_multiplier 时不要同时设这个，否则会连乘。
   */
  rate_multiplier?: number
  accounts: EasyUpstreamAccountInput[]
}

export interface EasyUpstreamInput {
  alias?: string
  groups: EasyUpstreamGroupInput[]
}

export interface EasyUpstreamPreviewItem {
  group_name: string
  action: string
  accounts: string[]
  warnings: string[]
  normalizations: string[]
}

export interface EasyUpstreamPreview {
  items: EasyUpstreamPreviewItem[]
  require_restart: boolean
  warnings: string[]
}

export interface EasyUpstreamResultItem {
  group_name: string
  group_id: number
  channel_id: number
  account_ids: number[]
  created: boolean
  warnings: string[]
}

export interface EasyUpstreamResult {
  items: EasyUpstreamResultItem[]
  warnings: string[]
}

export const easyUpstreamAPI = {
  async platforms(): Promise<EasyUpstreamPlatformOption[]> {
    const res = await apiClient.get('/admin/easy-upstream/platforms')
    return res.data?.data ?? res.data ?? []
  },

  async preview(input: EasyUpstreamInput): Promise<EasyUpstreamPreview> {
    const res = await apiClient.post('/admin/easy-upstream/preview', input)
    return res.data?.data ?? res.data
  },

  async apply(input: EasyUpstreamInput): Promise<EasyUpstreamResult> {
    const res = await apiClient.post('/admin/easy-upstream/apply', input)
    return res.data?.data ?? res.data
  },
}

export default easyUpstreamAPI
