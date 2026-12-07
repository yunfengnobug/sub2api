import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { mappedGroupShowsPrefixBadge } from '@/views/admin/upstreamSyncDisplay'

describe('mapped group prefix badge', () => {
  it('omits the badge when the stored name already starts with the prefix', () => {
    expect(
      mappedGroupShowsPrefixBadge({
        prefix: 'UP1',
        local_group_name: '[UP1] 稳定通道',
        has_prefix: true
      })
    ).toBe(false)
  })

  it('omits the badge when the name already contains the prefix even if the flag is stale', () => {
    expect(
      mappedGroupShowsPrefixBadge({
        prefix: 'UP1',
        local_group_name: '[UP1] 稳定通道',
        has_prefix: false
      })
    ).toBe(false)
  })

  it('shows the badge once when the stored name has no prefix', () => {
    expect(
      mappedGroupShowsPrefixBadge({
        prefix: 'UP1',
        local_group_name: '稳定通道',
        has_prefix: false
      })
    ).toBe(true)
  })

  it('does not paint an empty badge', () => {
    expect(
      mappedGroupShowsPrefixBadge({
        prefix: '  ',
        local_group_name: '稳定通道',
        has_prefix: false
      })
    ).toBe(false)
  })

  it('does not unconditionally paint the prefix in front of the stored group name', () => {
    const source = readFileSync(resolve('src/views/admin/UpstreamSyncView.vue'), 'utf8')
    expect(source).toContain('v-if="mappedGroupShowsPrefixBadge(link)">[{{ link.prefix }}]')
    expect(source).toContain("t('admin.upstreamSync.config.missingPrefix')")
  })
})
