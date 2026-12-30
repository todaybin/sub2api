// 版权所有 (c) 2026 WorkMesh。保留所有权利。
import { afterEach, expect, it, vi } from 'vitest'
import { mount, flushPromises, RouterLinkStub } from '@vue/test-utils'
import LinkedWalletsView from '../LinkedWalletsView.vue'

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), delete: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: api }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isAuthenticated: true }) }))

afterEach(() => {
  sessionStorage.clear()
  history.replaceState(null, '', '/')
  vi.resetAllMocks()
})

const page = () => mount(LinkedWalletsView, { global: { stubs: { RouterLink: RouterLinkStub } } })

it('清除片段票据，用户输入限额并确认后才发出关联码', async () => {
  const ticket = 'wlt_' + 'a'.repeat(64)
  history.replaceState(null, '', '/open-platform/wallets#' + ticket)
  api.get.mockResolvedValue({ data: [] })
  const wallet = { app: '测试应用', delegated: true, account_no: '0123456789' }
  api.post.mockResolvedValueOnce({ data: wallet }).mockResolvedValueOnce({ data: { ...wallet, code: 'one-time' } })
  const wrapper = page()
  await flushPromises()
  expect(location.hash).toBe('')
  expect(api.post).toHaveBeenCalledWith('/user/open-platform/wallet-consent', { ticket, approve: false, cap: '' })
  expect(wrapper.text()).toContain('0123456789')
  expect(wrapper.get('button').attributes('disabled')).toBeDefined()
  await wrapper.get('input').setValue('5')
  await wrapper.get('button').trigger('click')
  await flushPromises()
  expect(api.post).toHaveBeenLastCalledWith('/user/open-platform/wallet-consent', { ticket, approve: true, cap: '5' })
  expect(sessionStorage.getItem('pendingWallet')).toBeNull()
  expect(wrapper.text()).toContain('one-time')
  wrapper.unmount()
})

it('撤销本人授权后保留原钱包', async () => {
  const wallet = { app_id: 5, app: '测试应用', account_no: '0123456789', available: '7', grant_id: 2, cap: '10', spent: '3' }
  api.get.mockResolvedValueOnce({ data: [wallet] }).mockResolvedValueOnce({ data: [{ ...wallet, grant_id: 0 }] })
  api.delete.mockResolvedValue({ data: { revoked: true } })
  const wrapper = page()
  await flushPromises()
  await wrapper.get('button').trigger('click')
  await flushPromises()
  expect(api.delete).toHaveBeenCalledWith('/user/open-platform/wallet-grants/2')
  expect(wrapper.text()).toContain('可用 7 积分')
  expect(wrapper.text()).not.toContain('撤销授权')
  wrapper.unmount()
})
