import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import UpstreamOnboardDialog from '@/components/admin/UpstreamOnboardDialog.vue'
import zh from '@/i18n/locales/zh'

const mocks = vi.hoisted(() => ({
  onboard: vi.fn(),
  confirm: vi.fn()
}))

vi.mock('@/api/admin/easyUpstream', () => ({
  default: {
    onboard: mocks.onboard,
    confirm: mocks.confirm
  }
}))

function mountDialog() {
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh } })
  return mount(UpstreamOnboardDialog, {
    props: { show: true },
    global: {
      plugins: [i18n],
      stubs: {
        BaseDialog: { template: '<div><h2>{{ title }}</h2><slot /></div>', props: ['show', 'title'] }
      }
    }
  })
}

describe('UpstreamOnboardDialog', () => {
  it('discovers plaza-off groups and creates them after one confirmation', async () => {
    mocks.onboard.mockResolvedValue({
      config: { id: 'up1' },
      plan: {
        upstream_id: 'up1',
        prefix: 'UP1',
        markup: 1.5,
        warnings: [],
        upstream: {
          plaza_enabled: false,
          pricing_source: 'placeholder',
          key_count: 1,
          group_count: 1,
          model_count: 2
        },
        groups: [
          {
            upstream_group_id: 3,
            action: 'unmapped',
            model_count: 2,
            target_rate: 1.5,
            text: { suggested_name: '[UP1] 稳定通道', current_name: '' }
          }
        ],
        accounts: []
      }
    })
    mocks.confirm.mockResolvedValue({
      groups: [{ action: 'create', status: 'applied', message: '已创建' }],
      accounts: [],
      warnings: []
    })

    const wrapper = mountDialog()
    expect(wrapper.text()).toContain('接入上游')
    expect(wrapper.text()).toContain('各平台的接口路径会按平台自动补上')

    await wrapper.get('input').setValue('https://relay.example.test')
    await wrapper.get('button').trigger('click')
    await flushPromises()

    expect(mocks.onboard).toHaveBeenCalledWith(
      expect.objectContaining({
        base_url: 'https://relay.example.test',
        sync_mode: 'manual',
        auto_apply: false,
        markup: 1.5
      })
    )
    expect(wrapper.text()).toContain('[UP1] 稳定通道')
    expect(wrapper.text()).not.toContain('[UP1] [UP1]')
    expect(wrapper.text()).toContain('模型广场未开启')
    expect(wrapper.text()).toContain('价格待核价')

    const confirmButton = wrapper.findAll('button').find((button) => button.text() === '确认并创建')
    expect(confirmButton).toBeTruthy()
    await confirmButton!.trigger('click')
    await flushPromises()

    expect(mocks.confirm).toHaveBeenCalledWith('up1', false)
    expect(wrapper.text()).toContain('分组：已创建')
    expect(wrapper.emitted('connected')?.at(-1)).toEqual(['up1'])
  })
})