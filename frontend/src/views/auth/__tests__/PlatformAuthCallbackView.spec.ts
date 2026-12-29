// 版权所有 (c) 2026 WorkMesh。保留所有权利。
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import PlatformAuthCallbackView from '../PlatformAuthCallbackView.vue'

const { apiClient, accept, replace } = vi.hoisted(() => ({
  apiClient: { get: vi.fn(), post: vi.fn() },
  accept: vi.fn(),
  replace: vi.fn()
}))
vi.mock('@/api/client', () => ({ apiClient }))
vi.mock('@/api', () => ({ isTotp2FARequired: () => false }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ acceptPlatformLogin: accept, user: { id: 7 } }) }))
vi.mock('vue-router', () => ({ useRouter: () => ({ replace }) }))

beforeEach(() => {
  vi.resetAllMocks()
  history.replaceState(null, '', '/auth/ucenter/callback?code=auth-code&state=pending')
})
afterEach(() => history.replaceState(null, '', '/'))
const page = () => mount(PlatformAuthCallbackView, { global: { stubs: { RouterLink: RouterLinkStub } } })

it('开通前必须确认，商城管理再单独授权', async () => {
  apiClient.post.mockResolvedValueOnce({ data: { access_token: 'fixture' } })
  apiClient.get.mockResolvedValueOnce({ data: { pending: true, store: '测试店铺', client: 'mall', csrf: 'proof' } })
  const wrapper = page()
  await flushPromises()
  expect(location.search).toBe('')
  expect(apiClient.post).not.toHaveBeenCalled()
  await wrapper.get('button').trigger('click')
  await flushPromises()
  expect(apiClient.post).toHaveBeenCalledWith('/auth/ucenter/complete', {code:'auth-code',state:'pending',accepted:true})
  expect(accept).toHaveBeenCalledTimes(1)
  expect(wrapper.text()).toContain('测试店铺')
  expect(wrapper.text()).toContain('划拨子账户积分')
  expect(replace).not.toHaveBeenCalled()
  apiClient.post.mockRejectedValueOnce(new Error('expired'))
  await wrapper.findAll('button')[1].trigger('click')
  await flushPromises()
  expect(apiClient.post).toHaveBeenLastCalledWith('/open-platform/oauth/consent',{approve:false,csrf:'proof'})
  expect(wrapper.text()).toContain('授权已失效')
  wrapper.unmount()
})

it('用户可取消开通，保留旧账号', async () => {
  apiClient.post.mockResolvedValueOnce({ data: {redirect:''} })
  const wrapper = page()
  await flushPromises()
  await wrapper.findAll('button')[1].trigger('click')
  await flushPromises()
  expect(apiClient.post).toHaveBeenCalledWith('/open-platform/oauth/cancel',{})
  expect(accept).not.toHaveBeenCalled()
  expect(wrapper.text()).toContain('已取消')
  wrapper.unmount()
})
