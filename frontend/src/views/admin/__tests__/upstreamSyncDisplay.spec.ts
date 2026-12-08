import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { mappedGroupShowsPrefixBadge, preferredGroupClaim, unverifiedPlatformNames } from '@/views/admin/upstreamSyncDisplay'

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

  it('defaults to the only high-confidence local group', () => {
    const claim = preferredGroupClaim([
      { local_group_id: 8, name: 'DeepSeek 通道', score: 0.9, high_confidence: true },
      { local_group_id: 9, name: '其他', score: 0.3, high_confidence: false }
    ])
    expect(claim?.local_group_id).toBe(8)
  })

  it('does not pick when two high-confidence groups are too close', () => {
    expect(
      preferredGroupClaim([
        { local_group_id: 8, name: '甲', score: 0.9, high_confidence: true },
        { local_group_id: 9, name: '乙', score: 0.88, high_confidence: true }
      ])
    ).toBeNull()
  })

  it('lists inferred platforms and skips verified or unsupported groups', () => {
    expect(
      unverifiedPlatformNames([
        { action: 'update', platform_verified: false, upstream: { platform: 'kimi' } },
        { action: 'update', platform_verified: true, upstream: { platform: 'openai' } },
        { action: 'unsupported', platform_verified: false, upstream: { platform: 'unknown' } },
        { action: 'update', platform_verified: false, upstream: { platform: 'kimi' } }
      ])
    ).toEqual(['kimi'])
  })

  it('does not unconditionally paint the prefix in front of the stored group name', () => {
    const source = readFileSync(resolve('src/views/admin/UpstreamSyncView.vue'), 'utf8')
    expect(source).toContain('v-if="mappedGroupShowsPrefixBadge(link)">[{{ link.prefix }}]')
    expect(source).toContain("t('admin.upstreamSync.config.missingPrefix')")
  })
})
