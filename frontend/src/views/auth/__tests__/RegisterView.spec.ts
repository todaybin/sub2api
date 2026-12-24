import { mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import RegisterView from '@/views/auth/RegisterView.vue'

it('只跳转到平台固定注册地址，不转发查询参数或展示本地注册表单', () => {
  const replace = vi.fn()
  vi.stubGlobal('location', { replace, search: '?redirect=https://untrusted.example' })
  try {
    const wrapper = mount(RegisterView)
    expect(replace).toHaveBeenCalledWith('https://platform.zoomtk.com/page/developer-platform.html#register')
    expect(wrapper.find('form').exists()).toBe(false)
    expect(wrapper.get('a').attributes('href')).toBe(replace.mock.calls[0][0])
    wrapper.unmount()
  } finally {
    vi.unstubAllGlobals()
  }
})
