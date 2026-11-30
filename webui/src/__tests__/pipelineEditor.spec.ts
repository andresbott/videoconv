import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, type VueWrapper } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { RouterView } from 'vue-router'
import Toast from 'primevue/toast'
import ConfirmDialog from 'primevue/confirmdialog'
import PipelineEditorView from '@/views/PipelineEditorView.vue'
import type { Pipeline } from '@/lib/api/types'
import * as api from '@/lib/api/api'
import { fromFlow, toFlow } from '@/lib/pipelines'
import { mountWithApp, problem } from './helpers'
import { nodeTypes, userExample } from './pipelineFixtures'

vi.mock('@/lib/api/api')

// Vue Flow needs layout and pointer APIs jsdom lacks. The stub renders the
// custom node slot for each node, and the default slot.
vi.mock('@vue-flow/core', async () => {
    const { defineComponent, h } = await import('vue')
    const VueFlow = defineComponent({
        name: 'VueFlow',
        props: { nodes: { type: Array, default: () => [] }, edges: Array },
        emits: ['update:nodes', 'update:edges', 'connect', 'node-click', 'pane-click', 'init'],
        setup(props, { slots }) {
            return () =>
                h('div', { 'data-test': 'vue-flow' }, [
                    ...(props.nodes as { id: string; type: string; data: unknown }[]).map((n) =>
                        h(
                            'div',
                            { key: n.id, 'data-node': n.id },
                            slots[`node-${n.type}`]?.({
                                id: n.id,
                                type: n.type,
                                data: n.data,
                                selected: false
                            })
                        )
                    ),
                    slots.default?.()
                ])
        }
    })
    const Handle = defineComponent({
        props: { id: String, type: String, position: String },
        setup: (p) => () => h('span', { 'data-handle': `${p.type}:${p.id}` })
    })
    return {
        VueFlow,
        Handle,
        Position: { Left: 'left', Right: 'right', Top: 'top', Bottom: 'bottom' },
        ConnectionMode: { Strict: 'strict', Loose: 'loose' }
    }
})

function pipeline(over: Partial<Pipeline> = {}): Pipeline {
    return {
        id: 'p1',
        name: 'Example',
        description: 'Four outputs',
        graph: userExample(),
        valid: true,
        problems: [],
        createdAt: '2026-11-30T10:00:00Z',
        updatedAt: '2026-11-30T10:00:00Z',
        ...over
    }
}

const Host = defineComponent({
    render: () => [h(RouterView), h(Toast), h(ConfirmDialog)]
})

function mountEditor() {
    return mountWithApp(
        Host,
        {},
        { views: { 'pipeline-editor': PipelineEditorView }, path: '/pipelines/p1' }
    )
}

async function type(w: VueWrapper, selector: string, value: string) {
    await w.find(selector).setValue(value)
    await flushPromises()
}

describe('Pipeline editor', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        vi.mocked(api.listNodeTypes).mockResolvedValue(nodeTypes)
        vi.mocked(api.getPipeline).mockResolvedValue(pipeline())
    })

    it('shows the palette grouped by category', async () => {
        const w = await mountEditor()
        const groups = w.findAll('[data-test="palette-group"]')
        expect(groups.map((g) => g.find('h3').text())).toEqual([
            'Properties',
            'Sources',
            'Video',
            'Outputs'
        ])
        expect(groups[0]!.text()).toContain('Text property')
        expect(groups[0]!.text()).toContain('Number property')
        expect(groups[0]!.text()).toContain('Toggle property')
        expect(groups[0]!.text()).toContain('Folder property')
        expect(groups[1]!.text()).toContain('Load videos from folder')
        expect(groups[2]!.text()).toContain('Re-encode')
        expect(groups[2]!.text()).toContain('Container')
        expect(groups[3]!.text()).toContain('Save to folder')
        expect(w.findAll('[data-test^="palette-item-"]')).toHaveLength(8)
    })

    it('loads the pipeline into the header and the canvas', async () => {
        const w = await mountEditor()
        expect(api.getPipeline).toHaveBeenCalledWith('p1')
        expect((w.find('[data-test="pipeline-name"]').element as HTMLInputElement).value).toBe(
            'Example'
        )
        expect(w.findAll('[data-node]')).toHaveLength(9)
        expect(w.find('[data-node="high"]').text()).toContain('Re-encode · high')
        expect(w.find('[data-test="unsaved"]').exists()).toBe(false)
    })

    it('shows an inline field only for an unwired value input', async () => {
        const w = await mountEditor()
        // Save's folder is unwired: its field shows the inline value.
        const save = w.find('[data-node="save"] [data-test="inline-folder"]')
        expect(save.exists()).toBe(true)
        expect((save.element as HTMLInputElement).value).toBe('/out')
        // Load's folder is wired from the property: no field.
        expect(w.find('[data-node="load"] [data-test="inline-folder"]').exists()).toBe(false)
        expect(w.find('[data-node="load"] [data-handle="target:folder"]').exists()).toBe(true)
    })

    it('saves the graph from fromFlow', async () => {
        vi.mocked(api.updatePipeline).mockResolvedValue(pipeline({ name: 'Renamed' }))
        const w = await mountEditor()
        await type(w, '[data-test="pipeline-name"]', 'Renamed')
        expect(w.find('[data-test="unsaved"]').exists()).toBe(true)

        await w.find('[data-test="pipeline-save"]').trigger('click')
        await flushPromises()

        const flow = toFlow(userExample())
        expect(api.updatePipeline).toHaveBeenCalledWith('p1', {
            name: 'Renamed',
            description: 'Four outputs',
            graph: fromFlow(flow.nodes, flow.edges)
        })
        expect(w.find('[data-test="unsaved"]').exists()).toBe(false)
    })

    it('edits the selected node’s settings and inline values', async () => {
        vi.mocked(api.updatePipeline).mockResolvedValue(pipeline())
        const w = await mountEditor()
        w.findComponent({ name: 'VueFlow' }).vm.$emit('node-click', { node: { id: 'high' } })
        await flushPromises()
        const panel = w.find('[data-test="node-settings"]')
        expect(panel.text()).toContain('Quality')
        await type(w, '[data-test="setting-tag"]', 'hq')
        await type(w, '[data-node="save"] [data-test="inline-folder"]', '/elsewhere')
        expect(w.find('[data-test="unsaved"]').exists()).toBe(true)

        await w.find('[data-test="pipeline-save"]').trigger('click')
        await flushPromises()
        const graph = vi.mocked(api.updatePipeline).mock.calls[0]![1].graph!
        expect(graph.nodes.find((n) => n.id === 'high')!.settings).toEqual({
            quality: 'high',
            tag: 'hq'
        })
        expect(graph.nodes.find((n) => n.id === 'save')!.inputs).toEqual({ folder: '/elsewhere' })
    })

    it('adds a node from the palette', async () => {
        const w = await mountEditor()
        await w.find('[data-test="palette-item-property.path"]').trigger('click')
        await flushPromises()
        expect(w.findAll('[data-node]')).toHaveLength(10)
        expect(w.text()).toContain('Folder property · folder')
        expect(w.find('[data-test="unsaved"]').exists()).toBe(true)
    })

    it('lists the problems and outlines their nodes', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(
            pipeline({
                valid: false,
                problems: [
                    { pointer: '/graph', detail: 'the graph has no sink' },
                    { pointer: '/graph/nodes/8/inputs/folder', detail: 'folder is not set' },
                    { pointer: '/graph/edges/0', detail: 'socket types differ' }
                ]
            })
        )
        const w = await mountEditor()
        const panel = w.find('[data-test="problems"]')
        expect(panel.text()).toContain('the graph has no sink')
        expect(panel.text()).toContain('Save to folder')
        expect(panel.text()).toContain('folder is not set')
        expect(panel.text()).toContain('socket types differ')
        expect(w.find('[data-node="save"] .pipeline-node').classes()).toContain('has-problem')
        expect(w.find('[data-node="load"] .pipeline-node').classes()).not.toContain('has-problem')
    })

    it('shows a refused name under the field', async () => {
        vi.mocked(api.updatePipeline).mockRejectedValue(
            problem(422, {
                detail: 'invalid pipeline',
                errors: [{ pointer: '/name', detail: 'a pipeline with this name already exists' }]
            })
        )
        const w = await mountEditor()
        await w.find('[data-test="pipeline-save"]').trigger('click')
        await flushPromises()
        expect(w.find('[data-test="pipeline-name-error"]').text()).toContain(
            'a pipeline with this name already exists'
        )
        expect(document.body.textContent).toContain('invalid pipeline')
    })

    it('drops the old graph when the route id changes', async () => {
        let resolveB: (p: Pipeline) => void = () => {}
        vi.mocked(api.getPipeline).mockImplementation((id: string) =>
            id === 'p1'
                ? Promise.resolve(pipeline())
                : new Promise<Pipeline>((resolve) => (resolveB = resolve))
        )
        vi.mocked(api.updatePipeline).mockResolvedValue(pipeline())
        const w = await mountEditor()
        expect(w.findAll('[data-node]')).toHaveLength(9)

        await w.vm.$router.push('/pipelines/p2')
        await flushPromises()
        // p2 is still loading: nothing of p1 is left to edit or save.
        expect(w.findAll('[data-node]')).toHaveLength(0)
        expect(w.find('[data-test="pipeline-save"]').exists()).toBe(false)
        expect(api.updatePipeline).not.toHaveBeenCalled()

        resolveB(pipeline({ id: 'p2', name: 'Other', graph: { version: 1, nodes: [], edges: [] } }))
        await flushPromises()
        expect((w.find('[data-test="pipeline-name"]').element as HTMLInputElement).value).toBe(
            'Other'
        )
        expect(w.findAll('[data-node]')).toHaveLength(0)
    })

    it('loads fresher data for the same pipeline while nothing is edited', async () => {
        vi.mocked(api.updatePipeline).mockResolvedValue(pipeline())
        const w = await mountEditor()
        vi.mocked(api.getPipeline).mockResolvedValue(
            pipeline({ name: 'Server side', updatedAt: '2026-11-30T11:00:00Z' })
        )
        // A save refetches the pipeline; the server now answers with a newer version.
        await w.find('[data-test="pipeline-save"]').trigger('click')
        await flushPromises()
        expect((w.find('[data-test="pipeline-name"]').element as HTMLInputElement).value).toBe(
            'Server side'
        )
    })
})
