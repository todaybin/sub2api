// Copyright (c) 2026 WorkMesh. 保留所有权利。
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub, type VueWrapper } from '@vue/test-utils'
import OpenPlatformView from '../OpenPlatformView.vue'

const { apiClient, route } = vi.hoisted(() => ({
  apiClient: { get: vi.fn(), post: vi.fn() },
  route: { path: '/user/open-platform', query: {} as Record<string, string> },
}))

vi.mock('@/api/client', () => ({ apiClient }))
vi.mock('vue-router', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-router')>(),
  useRoute: () => route,
}))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

let wrapper: VueWrapper
const application = (id: number, status = 'active') => ({ id, name: '应用 ' + id, owner_id: 3, mode: 'shared', status })

async function mountPage(admin = false, finance = false) {
  route.path = admin ? '/admin/open-platform' : finance ? '/open-platform/finance' : '/user/open-platform'
  wrapper = mount(OpenPlatformView, {
    attachTo: document.body,
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        DataTable: {
          props: ['data'],
          template: '<ul><li v-for="item in data" :key="item.id">{{ item.name }} {{ item.status }} <slot name="cell-actions" :row="item" /></li></ul>' ,
        },
        RouterLink: RouterLinkStub,
        Teleport: true,
      },
    },
  })
  await flushPromises()
}

const form = () => wrapper.get('#open-platform-create')
const button = (label: string) => wrapper.findAll('button').find(item => item.text() === label)!
const submitButton = () => wrapper.get('button[form="open-platform-create"]')

async function openDialog(admin = false) {
  await button(admin ? 'openPlatform.createApp' : 'openPlatform.apply').trigger('click')
}

beforeEach(() => {
  route.query = {}
  apiClient.get.mockReset().mockResolvedValue({ data: [] })
  apiClient.post.mockReset().mockResolvedValue({})
})

afterEach(() => wrapper?.unmount())

describe('开放平台新增应用弹窗', () => {
  it('普通用户自助开通，七项权限默认开启', async () => {
    await mountPage()
    expect(wrapper.find('#open-platform-create').exists()).toBe(false)
    await openDialog()
    expect(form().find('[name="owner_id"]').exists()).toBe(false)
    expect(form().text()).not.toContain('openPlatform.sharedModeHint')
    expect(form().find('select').exists()).toBe(false)
    expect(form().text()).not.toContain('openPlatform.mode')
    await form().get('[name="name"]').setValue('  示例应用  ')
    await form().get('[name="purpose"]').setValue('  测试用途  ')
    apiClient.get.mockResolvedValueOnce({ data: [application(10, 'active')] })
    await submitButton().trigger('click')
    await flushPromises()

    expect(apiClient.post).toHaveBeenCalledTimes(1)
    expect(apiClient.post).toHaveBeenCalledWith('/user/open-platform/applications', {
      name: '示例应用', purpose: '测试用途', permissions: expect.arrayContaining(['inference','app:read','usage:read','recharge','merchants:manage','points:transfer','webhook:manage']),
    }, expect.objectContaining({ headers: { 'Idempotency-Key': expect.any(String) } }))
    expect(wrapper.find('#open-platform-create').exists()).toBe(false)
    expect(wrapper.text()).toContain('应用 10 active')
  })

  it('管理员创建会校验归属用户、名称和用途，并聚焦错误字段', async () => {
    await mountPage(true)
    await openDialog(true)
    const owner = form().get('[name="owner_id"]')
    const name = form().get('[name="name"]')
    const purpose = form().get('[name="purpose"]')
    await owner.setValue('2.5')
    await submitButton().trigger('click')
    expect(form().get('[role="alert"]').text()).toBe('openPlatform.invalidApplicationOwner')
    expect(document.activeElement).toBe(owner.element)

    await owner.setValue('3')
    await submitButton().trigger('click')
    expect(form().get('[role="alert"]').text()).toBe('openPlatform.invalidApplicationName')
    expect(document.activeElement).toBe(name.element)
    await name.setValue('长'.repeat(101))
    await submitButton().trigger('click')
    expect(form().get('[role="alert"]').text()).toBe('openPlatform.invalidApplicationName')

    await name.setValue('测试')
    await purpose.setValue('长'.repeat(501))
    await submitButton().trigger('click')
    expect(form().get('[role="alert"]').text()).toBe('openPlatform.invalidApplicationPurpose')
    expect(document.activeElement).toBe(purpose.element)
    expect(apiClient.post).not.toHaveBeenCalled()

    await purpose.setValue('')
    apiClient.get.mockResolvedValueOnce({ data: [application(11)] })
    await submitButton().trigger('click')
    await flushPromises()
    expect(apiClient.post).toHaveBeenCalledTimes(1)
    expect(apiClient.post).toHaveBeenCalledWith('/admin/open-platform/applications', {
      owner_id: 3, name: '测试', purpose: '', mode: 'shared', permissions: expect.arrayContaining(['inference','app:read','usage:read','recharge','merchants:manage','points:transfer','webhook:manage']),
    }, expect.objectContaining({ headers: { 'Idempotency-Key': expect.any(String) } }))
    expect(wrapper.text()).toContain('应用 11 active')
  })

  it('取消后重新打开使用空草稿和默认模式', async () => {
    await mountPage()
    await openDialog()
    await form().get('[name="name"]').setValue('未提交')
    expect(form().find('select').exists()).toBe(false)
    await button('common.cancel').trigger('click')
    expect(wrapper.find('#open-platform-create').exists()).toBe(false)
    await openDialog()
    expect((form().get('[name="name"]').element as HTMLInputElement).value).toBe('')
    expect(form().find('select').exists()).toBe(false)
  })

  it('提交期间禁止关闭和重复提交，失败后可保留草稿重试', async () => {
    let rejectCreate: (cause: { message: string }) => void = () => {}
    apiClient.post.mockReturnValueOnce(new Promise((_resolve, reject) => { rejectCreate = reject }))
    await mountPage()
    await openDialog()
    const name = form().get('[name="name"]')
    await name.setValue('保留此草稿')
    await submitButton().trigger('click')
    expect(submitButton().text()).toBe('openPlatform.submittingApplication')
    expect(submitButton().attributes('disabled')).toBeDefined()
    expect(form().get('fieldset').attributes('disabled')).toBeDefined()
    await form().trigger('submit')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    expect(wrapper.find('#open-platform-create').exists()).toBe(true)
    expect(apiClient.post).toHaveBeenCalledTimes(1)
    rejectCreate({ message: '应用创建失败' })
    await flushPromises()
    expect(form().get('[role="alert"]').text()).toBe('应用创建失败')
    expect((name.element as HTMLInputElement).value).toBe('保留此草稿')
    await submitButton().trigger('click')
    await flushPromises()
    expect(wrapper.find('#open-platform-create').exists()).toBe(false)
    expect(apiClient.post).toHaveBeenCalledTimes(2)
  })

  it('从后续页创建成功后刷新第一页，刷新失败时可只重试读取', async () => {
    apiClient.get.mockResolvedValueOnce({ data: Array.from({ length: 100 }, (_, index) => application(200 - index)) })
    await mountPage(true)
    apiClient.get.mockResolvedValueOnce({ data: [application(99)] })
    await button('openPlatform.next').trigger('click')
    await flushPromises()
    expect(apiClient.get).toHaveBeenLastCalledWith('/admin/open-platform/applications', { params: { before: 101 } })
    await openDialog(true)
    await form().get('[name="owner_id"]').setValue('3')
    await form().get('[name="name"]').setValue('新应用')
    apiClient.get.mockRejectedValueOnce(new Error('list failed'))
    await submitButton().trigger('click')
    await flushPromises()
    expect(apiClient.get).toHaveBeenLastCalledWith('/admin/open-platform/applications', { params: { before: 0 } })
    expect(wrapper.find('#open-platform-create').exists()).toBe(false)
    expect(wrapper.get('[role="alert"]').text()).toBe('openPlatform.creationRefreshFailed')

    apiClient.get.mockResolvedValueOnce({ data: [application(201)] })
    await button('openPlatform.refresh').trigger('click')
    await flushPromises()
    expect(apiClient.post).toHaveBeenCalledTimes(1)
    expect(apiClient.get).toHaveBeenLastCalledWith('/admin/open-platform/applications', { params: { before: 0 } })
    expect(wrapper.text()).toContain('应用 201')
    expect(button('openPlatform.previous').attributes('disabled')).toBeDefined()
  })
})

describe('应用支付信息', () => {
  it('店铺跳转仅预选本人应用和在售套餐，无需创建订单', async () => {
    route.query = { app_id: '9', package_id: '12' }
    apiClient.get.mockImplementation(async (path: string) => {
      if (path.endsWith('/applications')) return { data: [application(9)] }
      if (path.endsWith('/wallet')) return { data: { available: '0', reserved: '0' } }
      if (path.endsWith('/recharge-packages')) return { data: [{ id: 12, name: '积分套餐', price: '10', currency: 'CNY', points: '1000' }] }
      return { data: [] }
    })
    await mountPage(false, true)
    expect(wrapper.get('select').element.value).toBe('12')
    expect(apiClient.get).toHaveBeenCalledWith('/user/open-platform/applications/9/payment-methods', { params: { package_id: 12 } })
    expect(apiClient.post).not.toHaveBeenCalled()
  })

  it('按后台套餐金额加载可用渠道并使用套餐 ID 创建订单', async () => {
    const pkg = { id: 12, name: '1,000 积分', price: '10.00', currency: 'CNY', points: '1000' }
    apiClient.get.mockImplementation((path: string, options?: { params?: { package_id?: number } }) => {
      if (path.endsWith('/applications')) return Promise.resolve({ data: [application(9)] })
      if (path.endsWith('/wallet')) return Promise.resolve({ data: { available: '0', reserved: '0' } })
      if (path.endsWith('/recharge-packages')) return Promise.resolve({ data: [pkg] })
      if (path.endsWith('/payment-methods')) return Promise.resolve({
        data: options?.params?.package_id ? [{ payment_method: 'wxpay', currency: 'CNY' }] : [
          { payment_method: 'wxpay', currency: 'CNY' }, { payment_method: 'alipay', currency: 'CNY' },
        ],
      })
      return Promise.resolve({ data: [] })
    })
    apiClient.post.mockResolvedValue({ data: { checkout_url: '/open-platform/checkout?ticket=test' } })
    await mountPage(false, true)
    await button('openPlatform.details').trigger('click')
    await flushPromises()
    await button('openPlatform.paymentInfo').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('1,000 积分')
    const [packages, methods] = wrapper.findAll('select')
    await packages.setValue('12')
    await flushPromises()
    expect(apiClient.get).toHaveBeenCalledWith('/user/open-platform/applications/9/payment-methods', { params: { package_id: 12 } })
    expect(methods.text()).not.toContain('alipay')
    await methods.setValue('wxpay')
    await methods.element.form?.dispatchEvent(new Event('submit', { cancelable: true }))
    await flushPromises()
    expect(apiClient.post).toHaveBeenCalledWith('/user/open-platform/applications/9/recharge-orders', {
      package_id: 12, payment_method: 'wxpay', merchant_order_no: expect.any(String),
    })
    expect(wrapper.get('a[href="/open-platform/checkout?ticket=test"]').exists()).toBe(true)
  })
})
