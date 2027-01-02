import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { shallowReactive } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import LineStatusCards from './LineStatusCards.vue'
import type { Stability } from './api'

const { list, authStore } = vi.hoisted(() => ({ list: vi.fn(), authStore: vi.fn() }))
vi.mock('@/stores/auth', () => ({ useAuthStore: authStore }))
const session = shallowReactive({ userInfo: { sub: 'a' } as { sub: string } | null })
vi.mock('./api', () => ({ stabilityApi: { list } }))
enableAutoUnmount(afterEach)

const resources = [{ id: 'a', name: '主线' }, { id: 'b', name: '备用' }, { id: 'c', name: '未启用' }]
function metric(resource_id: string, window: string, samples: number, success_rate: number | null, last_success_at?: number, resource_kind = 'direct_upstream') {
  return { resource_id, resource_kind, window, samples, success_rate, last_success_at } satisfies Partial<Stability>
}
function mountCards(kind: 'direct_upstream' | 'oauth_pool' = 'direct_upstream') {
  return mount(LineStatusCards, { props: { kind, resources }, global: { stubs: { teleport: true } } })
}
const lastSuccess = Date.UTC(2027, 0, 1, 8)

describe('admin line status cards', () => {
  beforeEach(() => {
    localStorage.clear()
    session.userInfo = { sub: 'a' }
    authStore.mockReturnValue(session)
    list.mockReset().mockImplementation((_kind, w) => Promise.resolve({ items: w === '24h' ? [
      metric('a', w, 0, null, lastSuccess), metric('b', w, 1, 0), metric('c', w, 10, 100)
    ] : [
      metric('a', w, 10, 10, lastSuccess), metric('b', w, 5, 0), metric('c', w, 20, 95)
    ] }))
  })
  afterEach(() => { vi.restoreAllMocks(); vi.useRealTimers() })

  it('fetches only on opening and by window, not per resource; sorting, empty and zero are distinct', async () => {
    vi.useFakeTimers()
    const wrapper = mountCards()
    expect(list).not.toHaveBeenCalled()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(list.mock.calls.map(([kind, w]) => [kind, w])).toEqual([['direct_upstream', '24h'], ['direct_upstream', '7d']])
    const names = () => wrapper.findAll('article h3').map(el => el.text())
    expect(names()).toEqual(['备用', '未启用', '主线'])
    const cards = wrapper.findAll('article')
    expect(cards[0]!.text()).toContain('0.0%')
    expect(cards[0]!.text()).toContain('1 个有效样本 · 样本较少')
    expect(cards[1]!.text()).not.toContain('20 个有效样本 · 样本较少')
    expect(cards[2]!.text()).toContain('近 24 小时成功率暂无数据0 个有效样本')
    expect(cards[2]!.text()).toContain('近 7 天成功率10.0%10 个有效样本')
    expect(cards[2]!.get('time').attributes('datetime')).toBe(new Date(lastSuccess).toISOString())
    await wrapper.get('select').setValue('7d')
    expect(names()).toEqual(['备用', '主线', '未启用'])
    await vi.advanceTimersByTimeAsync(60_000)
    expect(list).toHaveBeenCalledTimes(2)
    wrapper.unmount()
    const again = mountCards()
    await again.get('button').trigger('click'); await flushPromises()
    expect((again.get('select').element as HTMLSelectElement).value).toBe('7d')
    expect(again.findAll('article h3').map(el => el.text())).toEqual(['备用', '主线', '未启用'])
  })

  it('keeps sort choices separate across admins and clears the old open view on session change', async () => {
    const wrapper = mountCards()
    const show = async () => { await wrapper.get('button').trigger('click'); await flushPromises() }
    const sort = () => (wrapper.get('select').element as HTMLSelectElement).value
    await show()
    await wrapper.get('select').setValue('name')
    session.userInfo = { sub: 'b' }
    await flushPromises()
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    await show(); expect(sort()).toBe('24h')
    await wrapper.get('select').setValue('recent')
    session.userInfo = { sub: 'a' }
    await flushPromises(); await show(); expect(sort()).toBe('name')
    session.userInfo = null
    await flushPromises(); await show()
    await wrapper.get('select').setValue('7d')
    expect(localStorage.length).toBe(2)
  })

  it('shows independent read failures, never treats wrong-window or another kind as this pool’s data', async () => {
    list.mockImplementation((_kind, w) => w === '7d' ? Promise.reject(new Error('offline')) : Promise.resolve({ items: [
      metric('a', w, 4, 25, lastSuccess, 'oauth_pool'),
      metric('b', w, 100, 99, lastSuccess, 'direct_upstream'), metric('c', '1h', 9, 77, lastSuccess, 'oauth_pool')
    ] }))
    const wrapper = mountCards('oauth_pool')
    await wrapper.get('button').trigger('click'); await flushPromises()
    expect(wrapper.get('h2').text()).toBe('账号池线路状态')
    expect(wrapper.get('[role=alert]').text()).toContain('近 7 天统计读取失败')
    const a = wrapper.findAll('article').find(el => el.get('h3').text() === '主线')!
    expect(a.text()).toContain('25.0%4 个有效样本')
    expect(a.text()).toContain('近 7 天成功率读取失败')
    expect(wrapper.text()).toContain('未返回统计')
    expect(wrapper.text()).not.toMatch(/99\.0%|77\.0%|暂无数据/)
    expect(list.mock.calls.every(([kind]) => kind === 'oauth_pool')).toBe(true)
  })

  it('aborts closed snapshots; late results cannot replace a successful reopen', async () => {
    let resolve!: (value: unknown) => void
    list.mockImplementationOnce(() => new Promise(done => { resolve = done }))
    const wrapper = mountCards()
    await wrapper.get('button').trigger('click')
    const signal = list.mock.calls[0]![2] as AbortSignal
    await wrapper.get('button[aria-label="关闭"]').trigger('click')
    expect(signal.aborted).toBe(true)
    await wrapper.get('button').trigger('click'); await flushPromises()
    const current = wrapper.get('.line-grid').text()
    resolve({ items: [metric('b', '24h', 7, 42)] }); await flushPromises()
    expect(wrapper.get('.line-grid').text()).toBe(current)
    expect(list).toHaveBeenCalledTimes(4)
  })

  it('keeps cards usable with unavailable storage and pages the locally sorted full set', async () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('restricted') })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('restricted') })
    const wrapper = mountCards()
    const lots = Array.from({ length: 18 }, (_, i) => ({ id: 'id' + i, name: 'Line' + i.toString().padStart(2, '0') }))
    await wrapper.setProps({ resources: lots })
    list.mockImplementation((_kind, w) => Promise.resolve({ items: lots.map(({ id }, i) => metric(id, w, 100, 100-i)) }))
    await wrapper.get('button').trigger('click'); await flushPromises()
    expect(wrapper.findAll('article')).toHaveLength(12)
    expect(wrapper.get('article h3').text()).toBe('Line17')
    await wrapper.get('button[aria-label="下一页"]').trigger('click')
    expect(wrapper.findAll('article')).toHaveLength(6)
    await wrapper.get('select[aria-label="线路状态排序"]').setValue('name')
    expect(wrapper.get('article h3').text()).toBe('Line00')
    expect(list).toHaveBeenCalledTimes(2)
  })
})
