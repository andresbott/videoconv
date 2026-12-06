import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import PathInput from '@/components/files/PathInput.vue'

function pathInput(props: Record<string, unknown> = {}) {
    return mount(PathInput, {
        props: { id: 'prop-in', modelValue: '/videos', label: 'in', dataTest: 'prop-in', ...props },
        global: { plugins: [PrimeVue] }
    })
}

describe('PathInput', () => {
    it('shows the folder in an input with the given id and a browse button named after the label', () => {
        const w = pathInput()
        const input = w.find('[data-test="prop-in"]')
        expect(input.attributes('id')).toBe('prop-in')
        expect(input.attributes('placeholder')).toBe('/path')
        expect((input.element as HTMLInputElement).value).toBe('/videos')
        expect(input.classes()).not.toContain('p-invalid')
        const browse = w.find('[data-test="prop-in-browse"]')
        expect(browse.attributes('aria-label')).toBe('Browse folders for in')
        expect(browse.find('.pi-folder-open').exists()).toBe(true)
    })

    it('marks the input invalid', () => {
        expect(pathInput({ invalid: true }).find('[data-test="prop-in"]').classes()).toContain(
            'p-invalid'
        )
    })

    it('emits the typed folder, the blur and a browse request', async () => {
        const w = pathInput()
        const input = w.find('[data-test="prop-in"]')
        await input.setValue('/data')
        await input.trigger('blur')
        await w.find('[data-test="prop-in-browse"]').trigger('click')
        expect(w.emitted('update:modelValue')).toEqual([['/data']])
        expect(w.emitted('blur')).toHaveLength(1)
        expect(w.emitted('browse')).toHaveLength(1)
    })
})
