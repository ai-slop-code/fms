import { defineComponent, h, nextTick, onUnmounted } from 'vue'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import UiModal from './UiModal.vue'

describe('UiModal', () => {
  it('keeps teleported content mounted while closing', async () => {
    let unmounts = 0
    const ModalChild = defineComponent({
      setup() {
        onUnmounted(() => {
          unmounts += 1
        })
        return () => h('p', 'modal body')
      },
    })

    const wrapper = mount(UiModal, {
      props: { open: true, title: 'Test modal' },
      slots: { default: ModalChild },
    })

    expect(document.body.textContent).toContain('modal body')

    await wrapper.setProps({ open: false })
    await nextTick()

    expect(unmounts).toBe(0)

    wrapper.unmount()

    expect(unmounts).toBe(1)
  })
})
