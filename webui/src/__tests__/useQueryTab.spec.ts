import { describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { useQueryTab } from '@/composables/useQueryTab'
import { mountWithApp } from './helpers'

// Shows the open tab, so a test can read it and set it through the exposed ref.
const Host = defineComponent({
    setup(_, { expose }) {
        const tab = useQueryTab(['a', 'b'] as const, 'a')
        expose({ tab })
        return () => h('span', { 'data-test': 'tab' }, tab.value)
    }
})

async function mountAt(path: string) {
    const w = await mountWithApp(Host, {}, { path })
    const vm = w.vm as unknown as { tab: 'a' | 'b' }
    return { w, vm, router: w.vm.$router }
}

describe('useQueryTab', () => {
    it('is the default when the URL names no tab', async () => {
        const { w } = await mountAt('/settings/jobs')
        expect(w.find('[data-test="tab"]').text()).toBe('a')
    })

    it('reads the tab from the URL', async () => {
        const { w } = await mountAt('/settings/jobs?tab=b')
        expect(w.find('[data-test="tab"]').text()).toBe('b')
    })

    it('falls back to the default on an unknown or repeated tab', async () => {
        const unknown = await mountAt('/settings/jobs?tab=nope')
        expect(unknown.w.find('[data-test="tab"]').text()).toBe('a')
        const repeated = await mountAt('/settings/jobs?tab=b&tab=b')
        expect(repeated.w.find('[data-test="tab"]').text()).toBe('a')
    })

    it('puts a new tab in the URL and keeps the other query keys', async () => {
        const { w, vm, router } = await mountAt('/settings/jobs?x=1')
        vm.tab = 'b'
        await flushPromises()
        expect(router.currentRoute.value.path).toBe('/settings/jobs')
        expect(router.currentRoute.value.query).toEqual({ x: '1', tab: 'b' })
        expect(w.find('[data-test="tab"]').text()).toBe('b')
    })

    it('does not navigate when the tab is already open', async () => {
        const { vm, router } = await mountAt('/settings/jobs?tab=b')
        const replace = vi.spyOn(router, 'replace')
        vm.tab = 'b'
        await flushPromises()
        expect(replace).not.toHaveBeenCalled()
    })
})
