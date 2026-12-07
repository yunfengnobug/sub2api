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
export function mappedGroupShowsPrefixBadge(link: MappedGroupLinkDisplay): boolean {
  const prefix = (link.prefix ?? '').trim()
  if (!prefix) return false
  if (link.has_prefix) return false
  const name = (link.local_group_name ?? '').trim()
  return !name.startsWith(`[${prefix}]`)
}
