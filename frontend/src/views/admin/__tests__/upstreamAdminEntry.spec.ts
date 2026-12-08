import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

describe('unified upstream admin entry', () => {
  it('keeps one sidebar item and redirects the old onboard route into the sync page', () => {
    const sidebar = readFileSync(resolve('src/components/layout/AppSidebar.vue'), 'utf8')
    const router = readFileSync(resolve('src/router/index.ts'), 'utf8')
    const page = readFileSync(resolve('src/views/admin/UpstreamSyncView.vue'), 'utf8')
    const dialog = readFileSync(resolve('src/components/admin/UpstreamOnboardDialog.vue'), 'utf8')

    expect(sidebar.match(/path: '\/admin\/upstream-sync'/g)).toHaveLength(1)
    expect(sidebar).not.toContain("path: '/admin/easy-upstream'")
    expect(router).toContain("redirect: '/admin/upstream-sync?onboard=1'")
    expect(router).not.toContain('EasyUpstreamView')
    expect(page).toContain("t('admin.upstreamSync.onboard.open')")
    expect(page).toContain('handleBackfill')
    expect(page).toContain("runSync('all')")
    expect(page).toContain('configForm.sync_mode')
    expect(page).toContain('configForm.auto_apply')
    expect(page).toContain('configForm.overwrite_group_names')
    expect(page).toContain('overwriteGroupNamesHint')
    expect(dialog).toContain('easyUpstreamAPI.onboard')
    expect(dialog).toContain('easyUpstreamAPI.confirm')
    expect(dialog).toContain('pricingPending')
    expect(dialog).toContain('plazaOff')
    expect(dialog).toContain('sync_mode')
    expect(dialog).toContain('api_keys')
    expect(dialog).toContain('baseUrlHint')
  })
})