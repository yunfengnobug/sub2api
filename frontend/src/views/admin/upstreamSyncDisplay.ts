/** 已映射分组在列表里怎么展示前缀。 */
export interface MappedGroupLinkDisplay {
  prefix?: string
  local_group_name?: string
  has_prefix?: boolean
}

/**
 * 分组名已经以 [前缀] 开头时不再另画一枚徽章。
 * 还没有前缀的分组仍返回徽章，配合「缺少前缀」提示区分。
 */
export interface GroupClaimCandidate {
  local_group_id: number
  name: string
  score: number
  description?: string
  is_exclusive?: boolean
  high_confidence?: boolean
}

/** 与后端 upstreamSyncPickClaim 一致：唯一的高置信候选才默认绑定。 */
export function preferredGroupClaim(candidates?: GroupClaimCandidate[] | null): GroupClaimCandidate | null {
  if (!candidates?.length || !candidates[0].high_confidence) return null
  const next = candidates[1]
  if (next?.high_confidence && candidates[0].score - next.score < 0.15) return null
  return candidates[0]
}

export function unverifiedPlatformNames(
  groups?: Array<{ action?: string; platform_verified?: boolean; upstream?: { platform?: string } }> | null
): string[] {
  const names = new Set<string>()
  for (const group of groups || []) {
    if (group.action === 'unsupported' || group.platform_verified !== false) continue
    const platform = (group.upstream?.platform || '').trim()
    if (platform) names.add(platform)
  }
  return [...names]
}

export function mappedGroupShowsPrefixBadge(link: MappedGroupLinkDisplay): boolean {
  const prefix = (link.prefix ?? '').trim()
  if (!prefix) return false
  if (link.has_prefix) return false
  const name = (link.local_group_name ?? '').trim()
  return !name.startsWith(`[${prefix}]`)
}
