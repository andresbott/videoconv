import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import NodeEditDialog from '@/components/pipelines/NodeEditDialog.vue'
import type { NodeType } from '@/lib/api/types'
import { toFlow } from '@/lib/pipelines'
import * as api from '@/lib/api/api'
import { nodeTypes, userExample } from './pipelineFixtures'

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
