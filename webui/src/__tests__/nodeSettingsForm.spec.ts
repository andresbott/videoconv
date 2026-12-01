import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import InputNumber from 'primevue/inputnumber'
import InputText from 'primevue/inputtext'
import Select from 'primevue/select'
import NodeSettingsForm from '@/components/pipelines/NodeSettingsForm.vue'
import type { NodeType } from '@/lib/api/types'
import { nodeTypes } from './pipelineFixtures'

const property = nodeTypes.find((t) => t.id === 'property') as NodeType
const save = nodeTypes.find((t) => t.id === 'mock.save_folder') as NodeType

function form(settings: Record<string, unknown>, nodeType = property, extra = {}) {
    return mount(NodeSettingsForm, {
        props: { nodeId: 'n1', nodeType, settings, ...extra },
        global: { plugins: [PrimeVue] }
    })
}

/** The Select of the default setting (the type setting is the first Select). */
function defaultSelect(w: ReturnType<typeof form>) {
    return w.findAllComponents(Select).find((s) => s.props('inputId') === 'setting-default')!
}

describe('NodeSettingsForm property', () => {
    it('offers the four value types in one dropdown', () => {
        const sel = form({ name: 'p' }).findAllComponents(Select)[0]
        expect(sel.props('inputId')).toBe('setting-type')
        expect(sel.props('modelValue')).toBe('text')
        expect((sel.props('options') as { value: string }[]).map((o) => o.value)).toEqual([
            'text',
            'number',
            'bool',
            'path'
        ])
    })

    it('edits the default as the chosen type', () => {
        expect(form({ type: 'number' }).findComponent(InputNumber).exists()).toBe(true)
        expect(defaultSelect(form({ type: 'bool' }))).toBeDefined()
        const path = form({ type: 'path' }).find('[data-test="setting-default"]')
        expect(path.attributes('placeholder')).toBe('/path')
    })

    it('drops a default the new type cannot hold', () => {
        const w = form({ name: 'p', type: 'text', default: 'abc' })
        w.findAllComponents(Select)[0].vm.$emit('update:modelValue', 'number')
        expect(w.emitted('update')).toEqual([
            ['type', 'number'],
            ['default', undefined]
        ])
    })

    it('keeps a default the new type can hold', () => {
        const w = form({ name: 'p', type: 'text', default: '/in' })
        w.findAllComponents(Select)[0].vm.$emit('update:modelValue', 'path')
        expect(w.emitted('update')).toEqual([['type', 'path']])
    })
})

describe('NodeSettingsForm optional toggle default', () => {
    it('shows no default, on and off as three states', () => {
        const states = [
            [{ type: 'bool' }, 'none'],
            [{ type: 'bool', default: true }, 'on'],
            [{ type: 'bool', default: false }, 'off']
        ] as const
        for (const [settings, want] of states) {
            expect(defaultSelect(form(settings)).props('modelValue')).toBe(want)
        }
    })

    it('can clear the default again', () => {
        const w = form({ type: 'bool', default: true })
        const sel = defaultSelect(w)
        sel.vm.$emit('update:modelValue', 'none')
        sel.vm.$emit('update:modelValue', 'off')
        sel.vm.$emit('update:modelValue', 'on')
        expect(w.emitted('update')).toEqual([
            ['default', undefined],
            ['default', false],
            ['default', true]
        ])
    })
})

describe('NodeSettingsForm value inputs', () => {
    it('edits an unwired value input', async () => {
        const w = form({}, save, { inputs: { folder: '/out' }, wired: [] })
        const input = w.find('[data-test="input-folder"]')
        expect((input.element as HTMLInputElement).value).toBe('/out')
        w.findAllComponents(InputText)
            .find((c) => c.attributes('data-test') === 'input-folder')!
            .vm.$emit('update:modelValue', '/new')
        expect(w.emitted('input')).toEqual([['folder', '/new']])
    })

    it('has no field for a wired value input', () => {
        const w = form({}, save, { inputs: {}, wired: ['folder'] })
        expect(w.find('[data-test="input-folder"]').exists()).toBe(false)
    })
})
