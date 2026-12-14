import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent } from 'vue'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import UpstreamAccountEditorDialog from './UpstreamAccountEditorDialog.vue'

const api = vi.hoisted(() => ({ createUpstreamAccount: vi.fn(), updateUpstreamAccount: vi.fn() }))
vi.mock('@/api/aiAdmin', () => ({ aiAdminApi: api }))

const SlotStub = defineComponent({ template: '<div><slot/></div>' })
const DialogStub = defineComponent({
  props: { modelValue: Boolean, title: String },
  emits: ['update:modelValue'],
  template: '<section v-if="modelValue" :data-title="title"><slot/><slot name="footer"/></section>'
})
const InputStub = defineComponent({
  props: { modelValue: { type: String, default: '' }, placeholder: String }, emits: ['update:modelValue'],
  template: '<input :value="modelValue" :placeholder="placeholder" @input="$emit(\'update:modelValue\', $event.target.value)" />'
})

const global = { stubs: {
  ElDialog: DialogStub, ElForm: SlotStub, ElFormItem: SlotStub,
  ElInput: InputStub, ElSelect: SlotStub, ElOption: true, ElSwitch: true,
  ElButton: defineComponent({ emits: ['click'], template: '<button @click="$emit(\'click\')"><slot/></button>' }),
  ElAlert: true, KeyValueEditor: true, DsNumberInput: true
} }

describe('UpstreamAccountEditorDialog', () => {
  beforeEach(() => {
    api.createUpstreamAccount.mockReset().mockResolvedValue({ id: 'created', name: 'Created' })
    api.updateUpstreamAccount.mockReset().mockResolvedValue({ id: 'existing', name: 'Updated' })
  })

  it('creates an account with the default Responses endpoint and first active price book', async () => {
    const wrapper = mount(UpstreamAccountEditorDialog, { props: { modelValue: false, priceBooks: [{ id: 'disabled', name: 'Old', status: 'disabled' }, { id: 'active', name: 'Base', status: 'active' }] as any }, global })
    await wrapper.setProps({ modelValue: true })
    await wrapper.get('input[placeholder="如 OpenAI 官方 / 某中转"]').setValue('OpenAI')
    await wrapper.get('input[placeholder="https://api.example.com"]').setValue('https://api.openai.com')
    await wrapper.get('input[placeholder="输入上游 API Key（密文存储）"]').setValue('secret')
    await wrapper.findAll('button').find(button => button.text() === '创建并配置模型')!.trigger('click')
    await flushPromises()
    expect(api.createUpstreamAccount).toHaveBeenCalledWith(expect.objectContaining({
      name: 'OpenAI', tenant_display_name: 'OpenAI', price_book_id: 'active', tenant_multiplier: 1,
      endpoints: [expect.objectContaining({ api_format: 'openai_responses', base_url: 'https://api.openai.com' })]
    }))
  })

  it('edits the node URL and API key in one save while retaining endpoint identity and managed status', async () => {
    const existing = { id: 'existing', name: 'Existing', description: 'Before', tenant_display_name: 'Existing', tenant_access_mode: 'public', tenant_multiplier: 1, status: 'invalid', endpoints: [{ id: 'ep', api_format: 'openai_responses', base_url: 'https://example.com', status: 'active' }] }
    const wrapper = mount(UpstreamAccountEditorDialog, { props: { modelValue: false, account: existing as any, priceBooks: [] }, global })
    await wrapper.setProps({ modelValue: true })
    await wrapper.get('input[placeholder="给租户展示的一句话说明（可选）"]').setValue('After')
    await wrapper.get('input[placeholder="https://api.example.com"]').setValue('https://new.example.com')
    await wrapper.get('input[placeholder="留空不改；密文存储"]').setValue('new-secret')
    await wrapper.findAll('button').find(button => button.text() === '保存')!.trigger('click')
    await flushPromises()
    expect(api.updateUpstreamAccount).toHaveBeenCalledWith('existing', expect.objectContaining({ description: 'After' }))
    const body = api.updateUpstreamAccount.mock.calls[0]![1]
    expect(body).toMatchObject({
      api_key: 'new-secret',
      endpoints: [{ id: 'ep', api_format: 'openai_responses', base_url: 'https://new.example.com' }]
    })
    expect(body).not.toHaveProperty('status')
    expect(existing.endpoints[0]!.base_url).toBe('https://example.com')
  })

  it('preserves masked headers and omits a blank API key', async () => {
    const existing = { id: 'existing', name: 'Existing', status: 'disabled', endpoints: [{ id: 'ep', api_format: 'openai_responses', base_url: 'https://example.com', extra_headers: { Authorization: '***REDACTED***' }, status: 'active' }] }
    const wrapper = mount(UpstreamAccountEditorDialog, { props: { modelValue: true, account: existing as any }, global })
    await wrapper.findAll('button').find(button => button.text() === '保存')!.trigger('click')
    await flushPromises()
    const body = api.updateUpstreamAccount.mock.calls[0]![1]
    expect(body).not.toHaveProperty('api_key')
    expect(body.endpoints[0]).toMatchObject({ id: 'ep', extra_headers: { Authorization: '***REDACTED***' } })
  })

  it('offers exactly one connection without add or remove actions', async () => {
    const existing = { id: 'existing', name: 'Existing', status: 'disabled', endpoints: [{ id: 'ep', api_format: 'openai_responses', base_url: 'https://example.com', status: 'active' }] }
    const wrapper = mount(UpstreamAccountEditorDialog, { props: { modelValue: true, account: existing as any }, global })
    expect(wrapper.findAll('input[placeholder="https://api.example.com"]')).toHaveLength(1)
    expect(wrapper.findAll('button').map(button => button.text())).not.toEqual(expect.arrayContaining(['添加格式', '移除']))
    await wrapper.get('input[placeholder="https://api.example.com"]').setValue('https://new.example.com')
    expect(api.updateUpstreamAccount).not.toHaveBeenCalled()
    expect(existing.endpoints).toHaveLength(1)
    await wrapper.findAll('button').find(button => button.text() === '保存')!.trigger('click')
    await flushPromises()
    const body = api.updateUpstreamAccount.mock.calls[0]![1]
    expect(body.endpoints).toEqual([expect.objectContaining({ id: 'ep', api_format: 'openai_responses', base_url: 'https://new.example.com' })])
  })

  it('does not silently drop connections from an unexpected legacy account', async () => {
    const existing = { id: 'existing', name: 'Legacy', status: 'disabled', endpoints: [
      { id: 'ep-1', api_format: 'openai_responses', base_url: 'https://responses.example', status: 'active' },
      { id: 'ep-2', api_format: 'openai_chat', base_url: 'https://chat.example', status: 'active' }
    ] }
    const wrapper = mount(UpstreamAccountEditorDialog, { props: { modelValue: true, account: existing as any }, global })
    await wrapper.findAll('button').find(button => button.text() === '保存')!.trigger('click')
    expect(api.updateUpstreamAccount).not.toHaveBeenCalled()
    expect(existing.endpoints).toHaveLength(2)
  })

  it('keeps the dialog and edits available when the combined request fails', async () => {
    api.updateUpstreamAccount.mockRejectedValueOnce(new Error('保存失败'))
    const existing = { id: 'existing', name: 'Existing', status: 'disabled', endpoints: [{ id: 'ep', api_format: 'openai_responses', base_url: 'https://example.com', status: 'active' }] }
    const wrapper = mount(UpstreamAccountEditorDialog, { props: { modelValue: true, account: existing as any }, global })
    await wrapper.get('input[placeholder="https://api.example.com"]').setValue('https://retry.example.com')
    await wrapper.findAll('button').find(button => button.text() === '保存')!.trigger('click')
    await flushPromises()
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    expect(wrapper.emitted('saved')).toBeUndefined()
    expect((wrapper.get('input[placeholder="https://api.example.com"]').element as HTMLInputElement).value).toBe('https://retry.example.com')
  })
})
