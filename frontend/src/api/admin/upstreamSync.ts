/**
 * Admin Upstream Sync API
 *
 * 从另一个 Sub2API 上游站点同步分组 / 账号 / 模型 / 定价 / 模型广场。
 * 密码只写入，永不回读。
 */

import { apiClient } from '../client'

export interface UpstreamSyncConfigView {
  base_url: string
  email: string
  has_password: boolean
  markup: number
  updated_at: string
}

export interface UpstreamSyncConfigInput {
  base_url: string
  email: string
  password?: string
  markup?: number
}

export interface UpstreamSyncUser {
  id: number
  email: string
  username: string
  role: string
  balance: number
  concurrency: number
}

export interface UpstreamSyncGroup {
  id: number
  name: string
  description: string
  platform: string
  rate_multiplier: number
  is_exclusive: boolean
  status: string
  subscription_type: string
  long_context_pricing_enabled: boolean
  allow_image_generation: boolean
  allow_batch_image_generation: boolean
  image_count_billing: boolean
  image_rate_independent: boolean
  image_rate_multiplier: number
  video_rate_independent: boolean
  video_rate_multiplier: number
}

export interface UpstreamSyncChange {
  field: string
  from?: unknown
  to?: unknown
}

export interface UpstreamSyncText {
  suggested_name: string
  suggested_description: string
  current_name: string
  current_description: string
  upstream_name: string
  upstream_description: string
  needs_confirm: boolean
}

export interface UpstreamSyncCandidate {
  local_group_id: number
  name: string
  score: number
  reason: string
  is_exclusive: boolean
  description: string
  rate_multiplier: number
}

export interface UpstreamSyncGroupItem {
  upstream_group_id: number
  action: string
  upstream: UpstreamSyncGroup
  markup: number
  target_rate: number
  current_rate: number | null
  local_group_id: number | null
  local_channel_id: number | null
  is_exclusive: boolean
  model_count: number
  key_count: number
  changes: UpstreamSyncChange[]
  candidates?: UpstreamSyncCandidate[]
  text: UpstreamSyncText
  warnings?: string[]
}

export interface UpstreamSyncAccountItem {
  upstream_key_id: number
  action: string
  upstream_key_name: string
  upstream_group_id: number
  upstream_status: string
  local_account_id: number | null
  local_account_name: string
  local_group_ids: number[] | null
  target_group_id: number | null
  matched_by: string
  changes: UpstreamSyncChange[]
  warnings?: string[]
}

export interface UpstreamSyncModelItem {
  upstream_group_id: number
  local_group_id: number | null
  local_group_name: string
  upstream_count: number
  current_count: number
  added: string[]
  removed: string[]
  unchanged: number
}

export interface UpstreamSyncPricingItem {
  upstream_group_id: number
  local_group_id: number | null
  local_group_name: string
  changed_models: number
  changes: UpstreamSyncChange[]
}

export interface UpstreamSyncPlazaGroupPreview {
  local_group_id: number
  name: string
  description: string
  is_exclusive: boolean
  rate_multiplier: number
  model_count: number
  visible_public: boolean
}

export interface UpstreamSyncUpstreamInfo {
  base_url: string
  user: UpstreamSyncUser
  key_count: number
  group_count: number
  model_count: number
}

export interface UpstreamSyncPlan {
  generated_at: string
  upstream: UpstreamSyncUpstreamInfo
  markup: number
  groups: UpstreamSyncGroupItem[]
  accounts: UpstreamSyncAccountItem[]
  models: UpstreamSyncModelItem[]
  pricing: UpstreamSyncPricingItem[]
  plaza: UpstreamSyncPlazaGroupPreview[]
  warnings?: string[]
}

export interface UpstreamSyncTestResult {
  ok: boolean
  message: string
  user?: UpstreamSyncUser
  key_count: number
  group_count: number
}

export interface UpstreamSyncGroupLink {
  upstream_group_id: number
  local_group_id: number
  local_channel_id: number
  upstream_name: string
  last_upstream_rate: number
  last_markup: number
  model_count: number
  updated_at: string
}

export interface UpstreamSyncAccountLink {
  upstream_key_id: number
  local_account_id: number
  upstream_group_id: number
  key_fingerprint: string
  updated_at: string
}

export interface UpstreamSyncState {
  last_sync_at: string
  groups: Record<string, UpstreamSyncGroupLink>
  accounts: Record<string, UpstreamSyncAccountLink>
}

export interface UpstreamSyncGroupDecision {
  upstream_group_id: number
  action: string
  local_group_id?: number | null
  name?: string
  description?: string
  is_exclusive?: boolean
  sync_models: boolean
  sync_pricing: boolean
  confirm_text: boolean
}

export interface UpstreamSyncAccountDecision {
  upstream_key_id: number
  action: string
  local_account_id?: number | null
}

export interface UpstreamSyncApplyRequest {
  groups: UpstreamSyncGroupDecision[]
  accounts: UpstreamSyncAccountDecision[]
  dry_run?: boolean
}

export interface UpstreamSyncApplyOutcome {
  id: string
  action: string
  status: string
  local_id?: number
  message?: string
}

export interface UpstreamSyncApplyResult {
  dry_run: boolean
  groups: UpstreamSyncApplyOutcome[]
  accounts: UpstreamSyncApplyOutcome[]
  warnings?: string[]
  errors?: string[]
}

// 上游拉取可能较慢，单独放宽超时。
const SYNC_TIMEOUT = 120000

export async function getConfig(): Promise<UpstreamSyncConfigView> {
  const { data } = await apiClient.get<UpstreamSyncConfigView>('/admin/upstream-sync/config')
  return data
}

export async function updateConfig(input: UpstreamSyncConfigInput): Promise<UpstreamSyncConfigView> {
  const { data } = await apiClient.put<UpstreamSyncConfigView>('/admin/upstream-sync/config', input)
  return data
}

export async function testConnection(): Promise<UpstreamSyncTestResult> {
  const { data } = await apiClient.post<UpstreamSyncTestResult>('/admin/upstream-sync/test', {}, { timeout: SYNC_TIMEOUT })
  return data
}

export async function getState(): Promise<UpstreamSyncState> {
  const { data } = await apiClient.get<UpstreamSyncState>('/admin/upstream-sync/state')
  return data
}

export async function preview(): Promise<UpstreamSyncPlan> {
  const { data } = await apiClient.post<UpstreamSyncPlan>('/admin/upstream-sync/preview', {}, { timeout: SYNC_TIMEOUT })
  return data
}

export async function apply(payload: UpstreamSyncApplyRequest): Promise<UpstreamSyncApplyResult> {
  const { data } = await apiClient.post<UpstreamSyncApplyResult>('/admin/upstream-sync/apply', payload, {
    timeout: SYNC_TIMEOUT
  })
  return data
}

export async function generatePriceText(upstreamGroupId: number, markup?: number): Promise<{ description: string }> {
  const { data } = await apiClient.post<{ description: string }>(
    '/admin/upstream-sync/price-text',
    { upstream_group_id: upstreamGroupId, markup },
    { timeout: SYNC_TIMEOUT }
  )
  return data
}

const upstreamSyncAPI = {
  getConfig,
  updateConfig,
  testConnection,
  getState,
  preview,
  apply,
  generatePriceText
}

export default upstreamSyncAPI
