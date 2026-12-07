import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import InputNumber from 'primevue/inputnumber'
import Select from 'primevue/select'
import NodeEditDialog from '@/components/pipelines/NodeEditDialog.vue'
import type { NodeType } from '@/lib/api/types'
import { toFlow } from '@/lib/pipelines'
import * as api from '@/lib/api/api'
import { nodeTypes, reencodeLike, userExample } from './pipelineFixtures'

vi.mock('@/lib/api/api')

const save = nodeTypes.find((t) => t.id === 'mock.save_folder') as NodeType
const saveNode = toFlow(userExample()).nodes.find((n) => n.id === 'save')!

// Real transitions: a PrimeVue Dialog binds its Escape listener when it enters.
function mountDialog() {
    return mount(NodeEditDialog, {
        props: {
            visible: true,
            node: saveNode,
            nodeType: save,
            title: 'Save to folder',
            wired: []
        },
        global: {
            plugins: [PrimeVue, [VueQueryPlugin, { queryClient: new QueryClient() }]],
            stubs: { transition: false }
        }
    })
}

function escape() {
    document.dispatchEvent(new KeyboardEvent('keydown', { code: 'Escape', key: 'Escape' }))
}

describe('NodeEditDialog', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        vi.mocked(api.listDirectories).mockResolvedValue({ path: '', parent: '', entries: [] })
    })

    it('closes on Escape', async () => {
        const w = mountDialog()
        await flushPromises()
        escape()
        expect(w.emitted('update:visible')).toEqual([[false]])
    })

    it('stays open when Escape closes its folder picker', async () => {
        const w = mountDialog()
        await flushPromises()
        document.body.querySelector<HTMLElement>('[data-test="input-folder-browse"]')!.click()
        await flushPromises()
        expect(document.body.querySelector('[data-test="folder-select"]')).not.toBeNull()
        escape()
        await flushPromises()
        expect(w.emitted('update:visible')).toBeUndefined()
    })

    describe('show-when rules', () => {
        function mountReencodeLike(settings: Record<string, unknown>) {
            const node = toFlow({
                version: 1,
                nodes: [
                    {
                        id: 'r',
                        type: reencodeLike.id,
                        position: { x: 0, y: 0 },
                        settings,
                        inputs: {}
                    }
                ],
                edges: []
            }).nodes[0]!
            return mount(NodeEditDialog, {
                props: { visible: true, node, nodeType: reencodeLike, title: 'R', wired: [] },
                global: { plugins: [PrimeVue], stubs: { transition: false } }
            })
        }

        type Dialog = ReturnType<typeof mountReencodeLike>

        function setMode(w: Dialog, mode: string) {
            w.findAllComponents(Select)
                .find((c) => c.props('inputId') === 'setting-mode')!
                .vm.$emit('update:modelValue', mode)
            return flushPromises()
        }

        function numberField(w: Dialog, name: string) {
            return w
                .findAllComponents(InputNumber)
                .find((c) => c.props('inputId') === `setting-${name}`)
        }

        function apply() {
            document.body.querySelector<HTMLElement>('[data-test="node-edit-apply"]')!.click()
        }

        it("switching the mode fills the new mode's defaults and keeps the old values while open", async () => {
            const w = mountReencodeLike({ mode: 'a', x: 3 })
            await flushPromises()
            expect(numberField(w, 'x')!.props('modelValue')).toBe(3)
            await setMode(w, 'b')
            expect(numberField(w, 'x')).toBeUndefined()
            expect(numberField(w, 'y')!.props('modelValue')).toBe(7)
            await setMode(w, 'a')
            expect(numberField(w, 'x')!.props('modelValue')).toBe(3)
        })

        it('clearing an active number keeps it empty', async () => {
            const w = mountReencodeLike({ mode: 'a', x: 3 })
            await flushPromises()
            numberField(w, 'x')!.vm.$emit('update:modelValue', null)
            await flushPromises()
            expect(numberField(w, 'x')!.props('modelValue')).toBeNull()
            apply()
            expect(w.emitted('apply')).toEqual([[{ mode: 'a' }, {}]])
        })

        it('Apply drops inactive settings', async () => {
            const w = mountReencodeLike({ mode: 'a', x: 3 })
            await flushPromises()
            await setMode(w, 'b')
            apply()
            expect(w.emitted('apply')).toEqual([[{ mode: 'b', y: 7 }, {}]])
        })

        it('opening an old node fills the active defaults and Apply drops stale keys', async () => {
            const w = mountReencodeLike({ quality: 'high' })
            await flushPromises()
            apply()
            expect(w.emitted('apply')).toEqual([[{ mode: 'a', x: 5 }, {}]])
        })

        function mountReencode(settings: Record<string, unknown>) {
            const reencode = nodeTypes.find((t) => t.id === 'mock.reencode') as NodeType
            const node = toFlow({
                version: 1,
                nodes: [
                    {
                        id: 're',
                        type: reencode.id,
                        position: { x: 0, y: 0 },
                        settings,
                        inputs: {}
                    }
                ],
                edges: []
            }).nodes[0]!
            return mount(NodeEditDialog, {
                props: { visible: true, node, nodeType: reencode, title: 'Re-encode', wired: [] },
                global: { plugins: [PrimeVue], stubs: { transition: false } }
            })
        }

        it('Apply on an old Re-encode node stores the defaults and its tag, without quality', async () => {
            const w = mountReencode({ quality: 'high', tag: 'hq' })
            await flushPromises()
            apply()
            expect(w.emitted('apply')).toEqual([
                [
                    {
                        encoder: 'vaapi',
                        codec: 'h265',
                        qualityMode: 'bitrate_by_height',
                        bitrateSmall: 1500,
                        bitrateMedium: 1900,
                        bitrateHigh: 2200,
                        h265Profile: 'auto',
                        tag: 'hq'
                    },
                    {}
                ]
            ])
        })

        it('Apply keeps a number typed out of range, for the server to report', async () => {
            const w = mountReencode({ qualityMode: 'quality_level', qualityLevel: 28 })
            await flushPromises()
            // Typed, then left: the input settles its value when it loses focus.
            const input = numberField(w, 'maxHeight')!.find<HTMLInputElement>('input').element
            input.value = '50'
            input.dispatchEvent(new Event('blur'))
            await flushPromises()
            apply()
            expect(w.emitted('apply')![0]![0]).toMatchObject({ maxHeight: 50 })
        })
    })

    it('applies a list default trimmed when the options field blurs before Apply', async () => {
        const property = nodeTypes.find((t) => t.id === 'property') as NodeType
        const node = toFlow({
            version: 1,
            nodes: [
                {
                    id: 'p',
                    type: 'property',
                    position: { x: 0, y: 0 },
                    settings: {
                        name: 'exts',
                        type: 'list',
                        options: ['mkv', 'mp4'],
                        default: ['mp4']
                    },
                    inputs: {}
                }
            ],
            edges: []
        }).nodes[0]!
        const w = mount(NodeEditDialog, {
            props: { visible: true, node, nodeType: property, title: 'Property', wired: [] },
            global: { plugins: [PrimeVue], stubs: { transition: false } }
        })
        await flushPromises()
        const options = document.body.querySelector<HTMLTextAreaElement>(
            '[data-test="setting-options"]'
        )!
        options.focus()
        options.value = 'mkv'
        options.dispatchEvent(new Event('input'))
        await flushPromises()
        // A click on Apply moves the focus first; jsdom does not, so the blur's
        // change event is sent here as the browser sends it.
        options.dispatchEvent(new Event('change'))
        options.blur()
        document.body.querySelector<HTMLElement>('[data-test="node-edit-apply"]')!.click()
        expect(w.emitted('apply')).toEqual([[{ name: 'exts', type: 'list', options: ['mkv'] }, {}]])
    })
})
