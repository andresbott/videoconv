import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import InputNumber from 'primevue/inputnumber'
import InputText from 'primevue/inputtext'
import MultiSelect from 'primevue/multiselect'
import Select from 'primevue/select'
import Textarea from 'primevue/textarea'
import NodeSettingsForm from '@/components/pipelines/NodeSettingsForm.vue'
import type { NodeSetting, NodeSettingKind, NodeType } from '@/lib/api/types'
import * as api from '@/lib/api/api'
import { mountWithApp } from './helpers'
import { nodeTypes, reencodeLike } from './pipelineFixtures'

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
    it('offers the five value types in one dropdown', () => {
        const sel = form({ name: 'p' }).findAllComponents(Select)[0]
        expect(sel.props('inputId')).toBe('setting-type')
        expect(sel.props('modelValue')).toBe('text')
        expect(sel.props('options')).toEqual([
            { label: 'Text', value: 'text' },
            { label: 'Number', value: 'number' },
            { label: 'Toggle', value: 'bool' },
            { label: 'Folder', value: 'path' },
            { label: 'List', value: 'list' }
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

describe('NodeSettingsForm list property', () => {
    const list = (extra: Record<string, unknown> = {}) => ({
        name: 'exts',
        type: 'list',
        options: ['mkv', 'mp4', 'avi'],
        ...extra
    })

    it('shows the options field only for a list', () => {
        expect(
            form({ name: 'p', type: 'text' }).find('[data-test="setting-options"]').exists()
        ).toBe(false)
        const w = form(list())
        const options = w.find('[data-test="setting-options"]')
        expect((options.element as HTMLTextAreaElement).value).toBe('mkv\nmp4\navi')
    })

    it('edits the default as a pick of the node’s options, in option order', () => {
        const w = form(list({ options: ['mkv', ' ', 'mp4', 'mkv', 'avi'], default: ['mp4'] }))
        const ms = w.findComponent(MultiSelect)
        expect(ms.props('inputId')).toBe('setting-default')
        expect(ms.props('options')).toEqual(['mkv', 'mp4', 'avi'])
        expect(ms.props('modelValue')).toEqual(['mp4'])
        expect(ms.props('placeholder')).toBe('Choose the default')
        expect(ms.props('display')).toBe('chip')
        ms.vm.$emit('update:modelValue', ['avi', 'mkv'])
        // an emptied pick drops the default, which is optional
        ms.vm.$emit('update:modelValue', [])
        expect(w.emitted('update')).toEqual([
            ['default', ['mkv', 'avi']],
            ['default', undefined]
        ])
    })

    it('drops repeated options and, on blur, the picks of removed ones', async () => {
        const w = form(list({ default: ['mkv', 'avi'] }))
        await w.findComponent(Textarea).vm.$emit('update:modelValue', 'avi\nmp4\nmp4\n')
        expect(w.emitted('update')).toEqual([['options', ['avi', 'mp4']]])
        await w.find('[data-test="setting-options"]').trigger('change')
        expect(w.emitted('update')).toEqual([
            ['options', ['avi', 'mp4']],
            ['default', ['avi']]
        ])
        // the text is kept as typed, the repeated line and the fresh empty one too
        await w.setProps({ settings: list({ options: ['avi', 'mp4'], default: ['avi'] }) })
        expect((w.find('[data-test="setting-options"]').element as HTMLTextAreaElement).value).toBe(
            'avi\nmp4\nmp4\n'
        )
    })

    it('keeps the default while an option is retyped', async () => {
        const w = form(list({ default: ['mp4'] }))
        const textarea = w.findComponent(Textarea)
        await textarea.vm.$emit('update:modelValue', 'mkv\nmp')
        await textarea.vm.$emit('update:modelValue', 'mkv\nmp4')
        await w.find('[data-test="setting-options"]').trigger('change')
        expect(w.emitted('update')).toEqual([
            ['options', ['mkv', 'mp']],
            ['options', ['mkv', 'mp4']]
        ])
    })

    it('drops the default on blur once no option is left of it', async () => {
        const w = form(list({ default: ['mp4'] }))
        await w.findComponent(Textarea).vm.$emit('update:modelValue', 'mkv')
        expect(w.emitted('update')).toEqual([['options', ['mkv']]])
        await w.find('[data-test="setting-options"]').trigger('change')
        expect(w.emitted('update')).toEqual([
            ['options', ['mkv']],
            ['default', undefined]
        ])
    })

    it('drops the options and the list default when the type leaves list', () => {
        const w = form(list({ default: ['mkv'] }))
        w.findAllComponents(Select)[0].vm.$emit('update:modelValue', 'text')
        expect(w.emitted('update')).toEqual([
            ['type', 'text'],
            ['default', undefined],
            ['options', undefined]
        ])
    })

    it('drops a text default when the type becomes list', () => {
        const w = form({ name: 'p', type: 'text', default: 'mkv' })
        w.findAllComponents(Select)[0].vm.$emit('update:modelValue', 'list')
        expect(w.emitted('update')).toEqual([
            ['type', 'list'],
            ['default', undefined]
        ])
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

describe('NodeSettingsForm show-when rules', () => {
    const numberOf = (w: ReturnType<typeof form>, name: string) =>
        w.findAllComponents(InputNumber).find((c) => c.props('inputId') === `setting-${name}`)

    it("shows only the active mode's fields", async () => {
        const w = form({ mode: 'a', x: 3, y: 7 }, reencodeLike)
        expect(numberOf(w, 'x')).toBeDefined()
        expect(numberOf(w, 'y')).toBeUndefined()

        await w.setProps({ settings: { mode: 'b', x: 3, y: 7 } })
        expect(numberOf(w, 'x')).toBeUndefined()
        expect(numberOf(w, 'y')).toBeDefined()
    })

    it('number fields get whole-number input but no bounds', () => {
        // The bounds are the server's to check: the input does not clamp to them.
        const w = form({ mode: 'a', x: 3 }, reencodeLike)
        const x = numberOf(w, 'x')!
        expect(x.props('min')).toBeNull()
        expect(x.props('max')).toBeNull()
        expect(x.props('maxFractionDigits')).toBe(0)

        // A number with no rules keeps the input's own defaults.
        const y = numberOf(form({ mode: 'b' }, reencodeLike), 'y')!
        expect(y.props('min')).toBeNull()
        expect(y.props('max')).toBeNull()
        expect(y.props('maxFractionDigits')).toBeUndefined()
    })

    it('shows a number without thousands separators', () => {
        const reencode = nodeTypes.find((t) => t.id === 'mock.reencode') as NodeType
        const w = form({ qualityMode: 'fixed_bitrate', bitrate: 25000 }, reencode)
        const input = numberOf(w, 'bitrate')!.find<HTMLInputElement>('input')
        expect(input.element.value).toBe('25000')
    })
})

describe('NodeSettingsForm option labels and help', () => {
    const reencode = nodeTypes.find((t) => t.id === 'mock.reencode') as NodeType
    const selectOf = (w: ReturnType<typeof form>, name: string) =>
        w.findAllComponents(Select).find((c) => c.props('inputId') === `setting-${name}`)!

    it('a select shows its option labels and stores the option', () => {
        const w = form({ encoder: 'vaapi' }, reencode)
        const encoder = selectOf(w, 'encoder')
        expect(encoder.props('options')).toEqual([
            { label: 'Software (libx265)', value: 'software' },
            { label: 'VAAPI', value: 'vaapi' },
            { label: 'NVENC', value: 'nvenc' }
        ])
        expect(encoder.props('optionLabel')).toBe('label')
        expect(encoder.props('optionValue')).toBe('value')
        expect(w.find('#setting-encoder').text()).toBe('VAAPI')
        encoder.vm.$emit('update:modelValue', 'nvenc')
        expect(w.emitted('update')).toEqual([['encoder', 'nvenc']])
    })

    it("a setting's help shows under its field", () => {
        const w = form({ qualityMode: 'bitrate_by_height' }, reencode)
        const help = w.find('[data-test="help-maxHeight"]')
        expect(help.text()).toBe(
            'Taller sources are downscaled (in a bitrate mode, a source that would be copied fails instead); empty keeps the source size.'
        )
        expect(help.attributes('id')).toBe('setting-maxHeight-help')
        // The number's own input carries both, not the InputNumber's wrapper.
        const input = w.find('[data-test="setting-maxHeight"]')
        expect(input.element.tagName).toBe('INPUT')
        expect(input.attributes('id')).toBe('setting-maxHeight')
        expect(input.attributes('aria-describedby')).toBe('setting-maxHeight-help')
    })

    it('a setting without help has no help line', () => {
        const w = form({}, reencode)
        expect(w.find('[data-test="help-tag"]').exists()).toBe(false)
        expect(w.find('#setting-tag').attributes('aria-describedby')).toBeUndefined()
        expect(w.find('#setting-encoder').attributes('aria-describedby')).toBeUndefined()
    })

    it('help of an inactive setting is hidden', () => {
        const w = form({ qualityMode: 'quality_level' }, reencode)
        expect(w.find('[data-test="help-bitrateSmall"]').exists()).toBe(false)
        expect(w.find('[data-test="help-qualityLevel"]').text()).toBe(
            'CRF/QP, 0–51. Lower is better quality and bigger files.'
        )
    })

    const helped = (
        name: string,
        kind: NodeSettingKind,
        extra: Partial<NodeSetting> = {}
    ): NodeSetting => ({
        name,
        label: name,
        kind,
        required: false,
        help: `About ${name}.`,
        ...extra
    })

    const everyKind: NodeType = {
        id: 'mock.every_kind',
        label: 'Every kind',
        category: 'Test',
        role: 'transform',
        inputs: [],
        outputs: [],
        settings: [
            helped('text', 'text'),
            helped('number', 'number'),
            helped('toggle', 'bool', { required: true }),
            helped('triState', 'bool'),
            helped('select', 'select', { options: ['a', 'b'] }),
            helped('multi', 'multiSelect', { options: ['a', 'b'] }),
            helped('lines', 'textList'),
            helped('folder', 'path')
        ]
    }

    // The id of each field is on its focusable element, so the help must be too.
    it.each(everyKind.settings.map((s) => s.name))(
        'the focusable element of a %s field is described by its help',
        (name) => {
            const w = form({}, everyKind)
            expect(w.find(`[data-test="help-${name}"]`).text()).toBe(`About ${name}.`)
            expect(w.find(`#setting-${name}`).attributes('aria-describedby')).toBe(
                `setting-${name}-help`
            )
        }
    )

    const helpedProperty: NodeType = {
        ...property,
        settings: property.settings.map((s) => ({ ...s, help: `About ${s.name}.` }))
    }

    it.each(helpedProperty.settings.map((s) => s.name))(
        "the focusable element of a list property's %s field is described by its help",
        (name) => {
            const w = form({ name: 'p', type: 'list', options: ['a'] }, helpedProperty)
            expect(w.find(`#setting-${name}`).attributes('aria-describedby')).toBe(
                `setting-${name}-help`
            )
        }
    )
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

    it('shows an unwired number input without thousands separators', () => {
        const numberIn: NodeType = {
            ...save,
            inputs: [
                {
                    name: 'n',
                    label: 'N',
                    type: 'number',
                    stream: false,
                    error: false,
                    repeat: false
                }
            ]
        }
        const w = form({}, numberIn, { inputs: { n: 25000 }, wired: [] })
        const input = w.find<HTMLInputElement>('#input-n')
        expect(input.element.value).toBe('25000')
        expect(input.attributes('data-test')).toBe('input-n')
    })

    it('has no field for a wired value input', () => {
        const w = form({}, save, { inputs: {}, wired: ['folder'] })
        expect(w.find('[data-test="input-folder"]').exists()).toBe(false)
    })

    it('hides the setting an optional input shadows while it is wired', async () => {
        const w = form({ extensions: ['mkv'] }, load, { inputs: {}, wired: [] })
        // Unwired: the setting is the input's value, so the input has no field.
        expect(w.find('[data-test="setting-extensions"]').exists()).toBe(true)
        expect(w.find('[data-test="input-extensions"]').exists()).toBe(false)

        await w.setProps({ wired: ['extensions'] })
        expect(w.find('[data-test="setting-extensions"]').exists()).toBe(false)
        expect(w.find('[data-test="input-extensions"]').exists()).toBe(false)

        // Unwired again: the field shows the stored value.
        await w.setProps({ wired: [] })
        expect(w.findComponent(MultiSelect).props('modelValue')).toEqual(['mkv'])
    })

    /** The control each field's label points at, in the order shown. */
    function fieldOrder(w: ReturnType<typeof form>) {
        return w.findAll('.field > label').map((l) => l.attributes('for'))
    }

    it('lists the fields in the order of the sockets', () => {
        const w = form({ extensions: ['mp4'] }, load, { inputs: {}, wired: [] })
        expect(fieldOrder(w)).toEqual(['setting-extensions', 'input-folder'])
        // The socket order decides, not the order of the settings.
        const reversed = { ...load, inputs: [...load.inputs].reverse() }
        const r = form({ extensions: ['mp4'] }, reversed, { inputs: {}, wired: [] })
        expect(fieldOrder(r)).toEqual(['input-folder', 'setting-extensions'])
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
