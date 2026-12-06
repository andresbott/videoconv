import { beforeEach, describe, expect, it } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import MultiSelect from 'primevue/multiselect'
import MultiSelectAll from '@/components/forms/MultiSelectAll.vue'

const OPTIONS = ['mkv', 'mp4', 'avi']

function multiSelect(props: Record<string, unknown> = {}, attrs: Record<string, unknown> = {}) {
    return mount(MultiSelectAll, {
        props: { modelValue: [], options: OPTIONS, ...props },
        attrs,
        attachTo: document.body,
        global: { plugins: [PrimeVue] }
    })
}

/** Opens the overlay and returns its "All" checkbox and label. */
async function openAll(w: ReturnType<typeof multiSelect>) {
    await w.find('.p-multiselect').trigger('click')
    await flushPromises()
    const box = document.body.querySelector<HTMLInputElement>('[data-test="multiselect-all"] input')
    const label = document.body.querySelector<HTMLLabelElement>(
        '[data-test="multiselect-all"] label'
    )
    return { box: box!, label: label! }
}

beforeEach(() => {
    document.body.innerHTML = ''
})

describe('MultiSelectAll', () => {
    it('passes the options, the value, the placeholder and other attributes to the MultiSelect', () => {
        const w = multiSelect(
            { modelValue: ['mp4'], placeholder: 'Choose extensions' },
            { inputId: 'ext', display: 'chip', 'data-test': 'ext' }
        )
        const ms = w.findComponent(MultiSelect)
        expect(ms.props('options')).toEqual(OPTIONS)
        expect(ms.props('modelValue')).toEqual(['mp4'])
        expect(ms.props('placeholder')).toBe('Choose extensions')
        expect(ms.props('inputId')).toBe('ext')
        expect(ms.props('display')).toBe('chip')
        expect(ms.props('showToggleAll')).toBe(false)
        expect(ms.attributes('data-test')).toBe('ext')
    })

    it('passes the picked values on', () => {
        const w = multiSelect()
        w.findComponent(MultiSelect).vm.$emit('update:modelValue', ['avi', 'mkv'])
        expect(w.emitted('update:modelValue')).toEqual([[['avi', 'mkv']]])
    })

    it('labels the select-all checkbox "All"', async () => {
        const { box, label } = await openAll(multiSelect())
        expect(label.textContent?.trim()).toBe('All')
        expect(label.htmlFor).toBe(box.id)
        expect(box.id).not.toBe('')
        expect(box.checked).toBe(false)
    })

    it('selects every option in option order, from the checkbox or its label', async () => {
        const w = multiSelect({ modelValue: ['avi'] })
        const { box, label } = await openAll(w)
        box.click()
        label.click()
        expect(w.emitted('update:modelValue')).toEqual([[OPTIONS], [OPTIONS]])
    })

    it('is checked when every option is picked, and then selects none', async () => {
        const w = multiSelect({ modelValue: ['avi', 'mkv', 'mp4'] })
        const { box } = await openAll(w)
        expect(box.checked).toBe(true)
        box.click()
        expect(w.emitted('update:modelValue')).toEqual([[[]]])
    })

    it('is not checked when there is no option', async () => {
        const { box } = await openAll(multiSelect({ options: [] }))
        expect(box.checked).toBe(false)
    })
})
