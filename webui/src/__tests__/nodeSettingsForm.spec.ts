import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import InputNumber from 'primevue/inputnumber'
import InputText from 'primevue/inputtext'
import MultiSelect from 'primevue/multiselect'
import Select from 'primevue/select'
import NodeSettingsForm from '@/components/pipelines/NodeSettingsForm.vue'
import type { NodeType } from '@/lib/api/types'
import * as api from '@/lib/api/api'
import { mountWithApp } from './helpers'
import { nodeTypes } from './pipelineFixtures'

vi.mock('@/lib/api/api')

const property = nodeTypes.find((t) => t.id === 'property') as NodeType
const save = nodeTypes.find((t) => t.id === 'mock.save_folder') as NodeType
const load = nodeTypes.find((t) => t.id === 'mock.load_folder') as NodeType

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

describe('NodeSettingsForm multi select', () => {
    function extensions(w: ReturnType<typeof form>) {
        return w.findComponent(MultiSelect)
    }

    it('offers the options and shows the stored values as chips', () => {
        const ms = extensions(form({ extensions: ['mkv', 'mp4'] }, load))
        expect(ms.props('inputId')).toBe('setting-extensions')
        expect(ms.props('options')).toEqual(load.settings[0]!.options)
        expect(ms.props('modelValue')).toEqual(['mkv', 'mp4'])
        expect(ms.props('display')).toBe('chip')
        expect(ms.props('placeholder')).toBe('Choose extensions')
        expect(ms.attributes('data-test')).toBe('setting-extensions')
    })

    it('shows no value when none is stored', () => {
        expect(extensions(form({}, load)).props('modelValue')).toEqual([])
    })

    it('emits the picked values in the order of the options', () => {
        const w = form({ extensions: ['mkv'] }, load)
        extensions(w).vm.$emit('update:modelValue', ['avi', 'mkv', 'mp4'])
        expect(w.emitted('update')).toEqual([['extensions', ['mkv', 'mp4', 'avi']]])
    })

    it('emits an empty list when a required selection is cleared', () => {
        const w = form({ extensions: ['mkv'] }, load)
        extensions(w).vm.$emit('update:modelValue', [])
        expect(w.emitted('update')).toEqual([['extensions', []]])
    })

    it('drops an optional selection that is cleared', () => {
        const optional: NodeType = {
            ...load,
            settings: [{ ...load.settings[0]!, required: false, default: undefined }]
        }
        const w = form({ extensions: ['mkv'] }, optional)
        extensions(w).vm.$emit('update:modelValue', [])
        expect(w.emitted('update')).toEqual([['extensions', undefined]])
    })

    it('labels the select-all checkbox "All", which selects every option, then none', async () => {
        document.body.innerHTML = ''
        const w = mount(NodeSettingsForm, {
            props: { nodeId: 'n1', nodeType: load, settings: { extensions: ['mkv'] } },
            attachTo: document.body,
            global: { plugins: [PrimeVue] }
        })
        await w.find('[data-test="setting-extensions"]').trigger('click')
        await flushPromises()
        const all = document.body.querySelector('[data-test="multiselect-all"]')!
        const box = all.querySelector<HTMLInputElement>('input[type="checkbox"]')!
        const label = all.querySelector('label')!
        expect(label.textContent?.trim()).toBe('All')
        expect(label.htmlFor).toBe(box.id)

        box.click()
        const options = load.settings[0]!.options
        await w.setProps({ settings: { extensions: options } })
        expect(box.checked).toBe(true)
        box.click()
        expect(w.emitted('update')).toEqual([
            ['extensions', options],
            ['extensions', []]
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

describe('NodeSettingsForm folder picker', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        // One root, /data, with no subfolders.
        vi.mocked(api.listDirectories).mockImplementation(async (path) =>
            path === ''
                ? { path: '', parent: '', entries: [{ name: '/data', path: '/data' }] }
                : { path, parent: '', entries: [] }
        )
    })

    function mountForm(nodeType: NodeType, settings = {}, extra = {}) {
        return mountWithApp(NodeSettingsForm, { nodeId: 'n1', nodeType, settings, ...extra })
    }

    /** Opens /data in the picker and selects it. */
    async function pickData() {
        document.body.querySelector<HTMLElement>('[data-test="folder-entry"]')!.click()
        await flushPromises()
        document.body.querySelector<HTMLElement>('[data-test="folder-select"]')!.click()
        await flushPromises()
    }

    it('opens at the folder typed in an unwired folder input', async () => {
        const w = await mountForm(save, {}, { inputs: { folder: '/videos' }, wired: [] })
        expect(api.listDirectories).not.toHaveBeenCalled()
        const browse = w.find('[data-test="input-folder-browse"]')
        expect(browse.attributes('aria-label')).toBe('Browse folders for Folder')
        await browse.trigger('click')
        await flushPromises()
        expect(api.listDirectories).toHaveBeenCalledWith('/videos', false)
    })

    it('puts the picked folder into the folder input', async () => {
        const w = await mountForm(save, {}, { inputs: {}, wired: [] })
        await w.find('[data-test="input-folder-browse"]').trigger('click')
        await flushPromises()
        expect(api.listDirectories).toHaveBeenCalledWith('', false)
        await pickData()
        expect(w.emitted('input')).toEqual([['folder', '/data']])
    })

    it('puts the picked folder into a folder property’s default', async () => {
        const w = await mountForm(property, { name: 'in', type: 'path' })
        await w.find('[data-test="setting-default-browse"]').trigger('click')
        await flushPromises()
        await pickData()
        expect(w.emitted('update')).toEqual([['default', '/data']])
    })

    it('tells the host while the picker is open', async () => {
        const w = await mountForm(save, {}, { inputs: {}, wired: [] })
        await w.find('[data-test="input-folder-browse"]').trigger('click')
        await flushPromises()
        await pickData()
        expect(w.emitted('picking')).toEqual([[true], [false]])
    })

    it('has no browse button on a wired folder or a field that is no folder', async () => {
        const wired = await mountForm(load, { extensions: ['mkv'] }, { wired: ['folder'] })
        expect(wired.find('[data-test="input-folder"]').exists()).toBe(false)
        expect(wired.find('[data-test="input-folder-browse"]').exists()).toBe(false)

        const text = await mountForm(property, { name: 'p', type: 'text' })
        expect(text.find('[data-test="setting-name-browse"]').exists()).toBe(false)
        expect(text.find('[data-test="setting-default-browse"]').exists()).toBe(false)

        const tag = await mountForm(save, {}, { inputs: {}, wired: [] })
        expect(tag.find('[data-test="setting-pattern-browse"]').exists()).toBe(false)
    })
})
