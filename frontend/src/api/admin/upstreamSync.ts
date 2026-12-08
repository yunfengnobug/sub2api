/**
 * Admin Upstream Sync API
 *
 * 从另一个 Sub2API 上游站点同步分组、账号、模型和定价。发现不读取上游模型广场。
 * 密码只写入，永不回读。
 */

import { apiClient } from '../client'

export interface UpstreamSyncMarkupOverride {
  scope: 'platform' | 'model'
  match: string
  markup: number
}

export interface UpstreamSyncConfigView {
  id: string
  name: string
  prefix: string
  admin_label?: string
  base_url: string
  email: string
  has_password: boolean
  has_api_key?: boolean
  api_key_count?: number
  markup: number
  markup_overrides?: UpstreamSyncMarkupOverride[]
  updated_at: string
  sync_mode?: string
  auto_apply?: boolean
  overwrite_group_names?: boolean
  plaza_enabled?: boolean
  pricing_source?: string
  auth_ok?: boolean
  last_error?: string
  last_sync_at?: string
  next_run_at?: string
  pending_safe?: number
  pending_text?: number
  pending_manual?: number
  consecutive_failures?: number
  admin_notice?: string
  last_summary?: string
}

export interface UpstreamSyncConfigInput {
  id?: string
  name?: string
  prefix: string
  admin_label?: string
  base_url: string
  email: string
  password?: string
  api_keys?: string[]
  markup?: number
  markup_overrides?: UpstreamSyncMarkupOverride[]
  sync_mode?: 'manual' | 'daily' | 'hourly'
  auto_apply?: boolean
  overwrite_group_names?: boolean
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
  high_confidence?: boolean
}

/** 删除本地分组前的影响面。 */
export interface UpstreamSyncGroupImpact {
  api_key_count: number
  subscription_count: number
  requests_last_30d: number
  cost_last_30d: number
  requires_migration: boolean
}

export interface UpstreamSyncGroupItem {
  upstream_group_id: number
  /** create / update / unchanged / unmapped / missing / disable / delete / unsupported */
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
  impact?: UpstreamSyncGroupImpact
  warnings?: string[]
  platform_verified?: boolean
}

export interface UpstreamSyncAccountItem {
  upstream_key_id: number
  /** create / update / unchanged / disable / delete / skip */
  action: string
  upstream_key_name: string
  upstream_group_id: number
  upstream_status: string
  local_account_id: number | null
  local_account_name: string
  customer_name?: string
  source_label?: string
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
  id: string
  name: string
  prefix: string
  base_url: string
  user: UpstreamSyncUser
  key_count: number
  group_count: number
  model_count: number
}

/** 本地分组引用（删除分组时选择迁移目标用）。 */
export interface UpstreamSyncLocalGroupRef {
  id: number
  name: string
  platform: string
  status: string
}

export interface UpstreamSyncPlan {
  generated_at: string
  upstream_id: string
  prefix: string
  upstream: UpstreamSyncUpstreamInfo
  markup: number
  groups: UpstreamSyncGroupItem[]
  accounts: UpstreamSyncAccountItem[]
  models: UpstreamSyncModelItem[]
  pricing: UpstreamSyncPricingItem[]
  plaza: UpstreamSyncPlazaGroupPreview[]
  local_groups?: UpstreamSyncLocalGroupRef[]
  pending_models?: UpstreamSyncPendingModel[]
  warnings?: string[]
}

export interface UpstreamSyncPendingModel {
  model: string
  platform?: string
  upstream_group_id: number
  upstream_group_name?: string
  local_group_id?: number
  local_channel_id?: number
  local_group_name?: string
  writable: boolean
}

export interface UpstreamSyncPendingPriceList {
  upstream_id: string
  pricing_source?: string
  models: UpstreamSyncPendingModel[]
}

export interface UpstreamSyncPendingPriceRow {
  model: string
  platform?: string
  upstream_group_id?: number
  local_group_name?: string
  local_channel_id?: number
  status: string
  message?: string
  billing_mode?: string
  input_price?: number
  output_price?: number
  per_request_price?: number
}

export interface UpstreamSyncPendingPricePreview {
  rows: UpstreamSyncPendingPriceRow[]
  writable: number
  rejected: number
  applied?: number
}

export interface UpstreamSyncTestResult {
  ok: boolean
  message: string
  user?: UpstreamSyncUser
  key_count: number
  group_count: number
}

export interface UpstreamSyncGroupLink {
  upstream_id?: string
  upstream_group_id: number
  local_group_id: number
  local_channel_id: number
  upstream_name: string
  last_upstream_rate: number
  last_markup: number
  model_count: number
  missing_count?: number
  missing_since?: string
  updated_at: string
}

export interface UpstreamSyncAccountLink {
  upstream_id?: string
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
  /** create / update / skip / disable / unlink / delete */
  action: string
  local_group_id?: number | null
  name?: string
  description?: string
  is_exclusive?: boolean
  sync_models: boolean
  sync_pricing: boolean
  confirm_text: boolean
  /** 硬删分组前把 key 与订阅迁到哪个分组。 */
  migrate_to_group_id?: number | null
}

export interface UpstreamSyncAccountDecision {
  upstream_key_id: number
  /** create / update / skip / disable / delete */
  action: string
  local_account_id?: number | null
}

export interface UpstreamSyncApplyRequest {
  upstream_id?: string
  groups: UpstreamSyncGroupDecision[]
  accounts: UpstreamSyncAccountDecision[]
  dry_run?: boolean
  /** 未传时默认开启冒烟验证。 */
  smoke_test?: boolean
}

export interface UpstreamSyncApplyOutcome {
  id: string
  action: string
  status: string
  local_id?: number
  message?: string
}

export interface UpstreamSyncVerification {
  local_account_id: number
  account_name: string
  platform: string
  model: string
  ok: boolean
  http_status: number
  message?: string
  cost_usd: number
}

export interface UpstreamSyncApplyResult {
  dry_run: boolean
  groups: UpstreamSyncApplyOutcome[]
  accounts: UpstreamSyncApplyOutcome[]
  verifications?: UpstreamSyncVerification[]
  smoke_test_cost_usd: number
  warnings?: string[]
  errors?: string[]
}

// 上游拉取可能较慢，单独放宽超时。
const SYNC_TIMEOUT = 120000
// 冒烟验证要逐个账号打上游，超时再放宽一档。
const APPLY_TIMEOUT = 600000

export async function listUpstreams(): Promise<UpstreamSyncConfigView[]> {
  const { data } = await apiClient.get<UpstreamSyncConfigView[]>('/admin/upstream-sync/config')
  return data
}

export async function saveUpstream(input: UpstreamSyncConfigInput): Promise<UpstreamSyncConfigView> {
  const { data } = await apiClient.put<UpstreamSyncConfigView>('/admin/upstream-sync/config', input)
  return data
}

export async function deleteUpstream(id: string): Promise<void> {
  await apiClient.delete(`/admin/upstream-sync/config/${encodeURIComponent(id)}`)
}

export async function testConnection(upstreamId?: string): Promise<UpstreamSyncTestResult> {
  const { data } = await apiClient.post<UpstreamSyncTestResult>(
    '/admin/upstream-sync/test',
    { upstream_id: upstreamId },
    { timeout: SYNC_TIMEOUT }
  )
  return data
}

export async function getState(): Promise<UpstreamSyncState> {
  const { data } = await apiClient.get<UpstreamSyncState>('/admin/upstream-sync/state')
  return data
}

export interface UpstreamSyncLinkView {
  upstream_id: string
  prefix: string
  admin_label?: string
  local_group_id: number
  local_group_name?: string
  upstream_group_id: number
  has_prefix: boolean
}

export interface UpstreamSyncPrefixRename {
  upstream_id: string
  prefix: string
  local_group_id: number
  from: string
  to: string
  status: string
  message?: string
}

export async function listLinks(upstreamId?: string): Promise<UpstreamSyncLinkView[]> {
  const { data } = await apiClient.get<UpstreamSyncLinkView[]>('/admin/upstream-sync/links', {
    params: upstreamId ? { upstream_id: upstreamId } : undefined
  })
  return data
}

export async function backfillPrefixes(upstreamId?: string): Promise<UpstreamSyncPrefixRename[]> {
  const { data } = await apiClient.post<UpstreamSyncPrefixRename[]>('/admin/upstream-sync/backfill-prefix', {
    upstream_id: upstreamId
  })
  return data
}

export async function preview(upstreamId?: string): Promise<UpstreamSyncPlan> {
  const { data } = await apiClient.post<UpstreamSyncPlan>(
    '/admin/upstream-sync/preview',
    { upstream_id: upstreamId },
    { timeout: SYNC_TIMEOUT }
  )
  return data
}

export async function applySafe(upstreamId?: string): Promise<UpstreamSyncApplyResult> {
  const { data } = await apiClient.post<UpstreamSyncApplyResult>(
    '/admin/upstream-sync/apply-safe',
    { upstream_id: upstreamId },
    { timeout: APPLY_TIMEOUT }
  )
  return data
}

export async function apply(payload: UpstreamSyncApplyRequest): Promise<UpstreamSyncApplyResult> {
  const { data } = await apiClient.post<UpstreamSyncApplyResult>('/admin/upstream-sync/apply', payload, {
    timeout: APPLY_TIMEOUT
  })
  return data
}

export async function recalculate(
  upstreamId: string | undefined,
  markup: number,
  markupOverrides?: UpstreamSyncMarkupOverride[]
): Promise<UpstreamSyncPlan> {
  const { data } = await apiClient.post<UpstreamSyncPlan>(
    '/admin/upstream-sync/recalculate',
    { upstream_id: upstreamId, markup, markup_overrides: markupOverrides ?? [] },
    { timeout: SYNC_TIMEOUT }
  )
  return data
}

export async function generatePriceText(
  upstreamId: string | undefined,
  upstreamGroupId: number,
  markup?: number
): Promise<{ description: string }> {
  const { data } = await apiClient.post<{ description: string }>(
    '/admin/upstream-sync/price-text',
    { upstream_id: upstreamId, upstream_group_id: upstreamGroupId, markup },
    { timeout: SYNC_TIMEOUT }
  )
  return data
}

export async function listPendingPrices(upstreamId?: string): Promise<UpstreamSyncPendingPriceList> {
  const { data } = await apiClient.get<UpstreamSyncPendingPriceList>('/admin/upstream-sync/pending-prices', {
    params: upstreamId ? { upstream_id: upstreamId } : undefined
  })
  return data
}

export async function previewPendingPrices(
  upstreamId: string | undefined,
  document: string
): Promise<UpstreamSyncPendingPricePreview> {
  const { data } = await apiClient.post<UpstreamSyncPendingPricePreview>('/admin/upstream-sync/pending-prices/preview', {
    upstream_id: upstreamId,
    document
  })
  return data
}

export async function applyPendingPrices(
  upstreamId: string | undefined,
  document: string
): Promise<UpstreamSyncPendingPricePreview> {
  const { data } = await apiClient.post<UpstreamSyncPendingPricePreview>('/admin/upstream-sync/pending-prices/apply', {
    upstream_id: upstreamId,
    document
  })
  return data
}

const upstreamSyncAPI = {
  listUpstreams,
  saveUpstream,
  deleteUpstream,
  testConnection,
  getState,
  listLinks,
  backfillPrefixes,
  preview,
  recalculate,
  applySafe,
  apply,
  generatePriceText,
  listPendingPrices,
  previewPendingPrices,
  applyPendingPrices
}

export default upstreamSyncAPI
