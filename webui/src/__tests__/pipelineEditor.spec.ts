import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, type VueWrapper } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { RouterView } from 'vue-router'
import Toast from 'primevue/toast'
import ConfirmDialog from 'primevue/confirmdialog'
import Select from 'primevue/select'
import PipelineEditorView from '@/views/PipelineEditorView.vue'
import type { Graph, JobRun, Pipeline, PipelineValidation } from '@/lib/api/types'
import * as api from '@/lib/api/api'
import { fromFlow, toFlow, withoutPositions, type FlowEdge, type FlowNode } from '@/lib/pipelines'
import { APP_HEADER_CONTEXT_ID } from '@/lib/appHeader'
import type { QueryClient } from '@tanstack/vue-query'
import { queryKeys } from '@/composables/useApi'
import { mountWithApp, problem, testQueryClient } from './helpers'
import { nodeTypes, previewFixture, userExample } from './pipelineFixtures'

vi.mock('@/lib/api/api')

// The stub's viewport, which a test sets, and its setCenter and
// updateNodeInternals, which a test checks.
const flowView = vi.hoisted(() => ({
    viewport: { x: 0, y: 0, zoom: 1 },
    setCenter: vi.fn(),
    updateNodeInternals: vi.fn()
}))

// Every node of the stub measures this much, as Vue Flow would once rendered.
const NODE_SIZE = { width: 100, height: 40 }

// Vue Flow needs layout and pointer APIs jsdom lacks. The stub renders the
// custom node slot for each node, a bare element per edge (with the class
// selected while selected), and the default slot. On mount it hands the view
// a store with the parts the view uses; selecting answers with update:nodes
// and update:edges, as Vue Flow does outside multi-select: selecting a node
// deselects every wire, selecting a wire deselects every node. A found node
// has its position as computedPosition and NODE_SIZE as dimensions. A node
// reaches updateNodeInternals through useVueFlow.
vi.mock('@vue-flow/core', async () => {
    const { defineComponent, h, onMounted } = await import('vue')
    type StubEdge = { id: string; selected?: boolean }
    type StubNode = { id: string; position: { x: number; y: number }; selected?: boolean }
    const VueFlow = defineComponent({
        name: 'VueFlow',
        props: {
            nodes: { type: Array, default: () => [] },
            edges: { type: Array, default: () => [] }
        },
        emits: [
            'update:nodes',
            'update:edges',
            'connect',
            'node-click',
            'node-double-click',
            'edge-click',
            'pane-click',
            'init'
        ],
        setup(props, { slots, emit }) {
            const edges = () => props.edges as StubEdge[]
            const nodes = () => props.nodes as StubNode[]
            const select = (nodeIds: Set<string>, edgeIds: Set<string>) => {
                emit(
                    'update:nodes',
                    nodes().map((n) => ({ ...n, selected: nodeIds.has(n.id) }))
                )
                emit(
                    'update:edges',
                    edges().map((e) => ({ ...e, selected: edgeIds.has(e.id) }))
                )
            }
            onMounted(() =>
                emit('init', {
                    fitView: () => Promise.resolve(true),
                    screenToFlowCoordinate: (p: { x: number; y: number }) => p,
                    findNode: (id: string) => {
                        const n = nodes().find((n) => n.id === id)
                        return n && { ...n, computedPosition: n.position, dimensions: NODE_SIZE }
                    },
                    findEdge: (id: string) => edges().find((e) => e.id === id),
                    addSelectedNodes: (picked: StubNode[]) =>
                        select(new Set(picked.map((n) => n.id)), new Set()),
                    addSelectedEdges: (picked: StubEdge[]) =>
                        select(new Set(), new Set(picked.map((e) => e.id))),
                    getViewport: () => ({ ...flowView.viewport }),
                    setCenter: flowView.setCenter
                })
            )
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
                    ...edges().map((e) =>
                        h('div', { key: e.id, 'data-edge': e.id, class: { selected: e.selected } })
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
        // what a node asks of the store it renders in
        useVueFlow: () => ({ updateNodeInternals: flowView.updateNodeInternals }),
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

// Like App.vue, the host renders the top bar's context region the editor
// teleports its header controls into; Teleport finds it in the document.
const Host = defineComponent({
    render: () => [
        h('div', { id: APP_HEADER_CONTEXT_ID }),
        h(RouterView),
        h(Toast),
        h(ConfirmDialog)
    ]
})

// Every mounted editor, unmounted after its test, so no timer or poll of one
// test fires in the next.
const mounted: VueWrapper[] = []

async function mountEditor(queryClient?: QueryClient) {
    const w = await mountWithApp(
        Host,
        {},
        {
            views: { 'pipeline-editor': PipelineEditorView },
            path: '/pipelines/p1/edit',
            attachTo: document.body,
            queryClient
        }
    )
    mounted.push(w)
    return w
}

function invalidPipeline() {
    return pipeline({
        valid: false,
        problems: [
            { pointer: '/graph', detail: 'the graph has no sink' },
            { pointer: '/graph/nodes/8/inputs/folder', detail: 'folder is not set' },
            { pointer: '/graph/edges/0', detail: 'socket types differ' }
        ]
    })
}

// The problems dialog is teleported to the body.
function problemsDialog() {
    return document.body.querySelector<HTMLElement>('[data-test="problems-dialog"]')
}

// The link of the problem whose place names the given text, in the problems dialog.
function problemLink(text: string) {
    const link = Array.from(
        problemsDialog()?.querySelectorAll<HTMLButtonElement>('button.where') ?? []
    ).find((b) => b.textContent?.includes(text))
    if (!link) throw new Error(`no problem link ${text}`)
    return link
}

// jsdom lays nothing out: give the editor's canvas a size.
function canvasMeasures(w: VueWrapper, width: number, height: number) {
    vi.spyOn(w.find('.canvas').element, 'getBoundingClientRect').mockReturnValue(
        new DOMRect(0, 0, width, height)
    )
}

// The edit dialog is teleported to the body.
function typeIn(selector: string, value: string) {
    const input = document.body.querySelector<HTMLInputElement>(selector)
    if (!input) throw new Error(`no input ${selector}`)
    input.value = value
    input.dispatchEvent(new Event('input'))
}

function clickIn(selector: string) {
    const el = document.body.querySelector<HTMLElement>(selector)
    if (!el) throw new Error(`no element ${selector}`)
    el.click()
}

// The name button in the top bar, which opens the name and description dialog.
function infoButton() {
    const el = document.body.querySelector<HTMLButtonElement>(
        `#${APP_HEADER_CONTEXT_ID} [data-test="pipeline-info"]`
    )
    if (!el) throw new Error('no name button in the top bar')
    return el
}

// The name and description dialog is teleported to the body.
function infoDialog() {
    return document.body.querySelector<HTMLElement>('[data-test="pipeline-info-dialog"]')
}

function infoInput(field: 'name' | 'description') {
    return document.body.querySelector<HTMLInputElement>(
        `[data-test="pipeline-info-dialog"] [data-test="pipeline-${field}"]`
    )
}

async function openInfo() {
    infoButton().click()
    await flushPromises()
}

// Changes the name (and the description, if given) through the top bar's
// name button and its dialog, then applies.
async function rename(name: string, description?: string) {
    await openInfo()
    typeIn('[data-test="pipeline-info-dialog"] [data-test="pipeline-name"]', name)
    if (description !== undefined) {
        typeIn('[data-test="pipeline-info-dialog"] [data-test="pipeline-description"]', description)
    }
    await flushPromises()
    clickIn('[data-test="pipeline-info-apply"]')
    await flushPromises()
}

function nameRefused() {
    return problem(422, {
        detail: 'invalid pipeline',
        errors: [{ pointer: '/name', detail: 'a pipeline with this name already exists' }]
    })
}

describe('Pipeline editor', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        vi.mocked(api.listNodeTypes).mockResolvedValue(nodeTypes)
        vi.mocked(api.getPipeline).mockResolvedValue(pipeline())
        vi.mocked(api.validatePipelineGraph).mockResolvedValue({ valid: true, problems: [] })
        flowView.viewport = { x: 0, y: 0, zoom: 1 }
    })

    afterEach(() => {
        for (const w of mounted.splice(0)) w.unmount()
        vi.useRealTimers()
    })

    it('shows the palette grouped by category', async () => {
        const w = await mountEditor()
        const groups = w.findAll('[data-test="palette-group"]')
        expect(groups.map((g) => g.find('h3').text())).toEqual([
            'Properties',
            'Sources',
            'Video',
            'Flow',
            'Outputs'
        ])
        expect(groups[0]!.text()).toContain('Property')
        expect(groups[1]!.text()).toContain('Load videos from folder')
        expect(groups[2]!.text()).toContain('Re-encode H.265')
        expect(groups[2]!.text()).toContain('Re-encode H.264')
        expect(groups[2]!.text()).toContain('Re-encode AV1')
        expect(groups[2]!.text()).toContain('Container')
        expect(groups[3]!.text()).toContain('If')
        expect(groups[3]!.text()).toContain('Merge')
        expect(groups[4]!.text()).toContain('Save to folder')
        expect(w.findAll('[data-test^="palette-item-"]')).toHaveLength(9)
    })

    it('loads the pipeline into the header and the canvas', async () => {
        const w = await mountEditor()
        expect(api.getPipeline).toHaveBeenCalledWith('p1')
        // the name labels the top bar's button, the description is its tooltip
        expect(infoButton().textContent?.trim()).toBe('Example')
        expect(infoButton().getAttribute('title')).toBe('Four outputs')
        expect(w.findAll('[data-node]')).toHaveLength(9)
        expect(w.find('[data-node="high"]').text()).toContain('Re-encode H.265 · VAAPI')
        expect(w.find('[data-test="unsaved"]').exists()).toBe(false)

        // the dialog it opens starts from the loaded name and description
        expect(infoDialog()).toBeNull()
        await openInfo()
        expect(infoInput('name')?.value).toBe('Example')
        expect(infoInput('description')?.value).toBe('Four outputs')
    })

    // A pipeline already in the cache (opened from its page) loads during
    // setup, before the editor has declared everything the load reads.
    it('opens a pipeline with wires that is already in the cache', async () => {
        const qc = testQueryClient()
        qc.setQueryData(queryKeys.pipeline('p1'), pipeline())
        const w = await mountEditor(qc)
        expect(document.body.querySelector('[data-test="pipeline-save"]')).not.toBeNull()
        expect(w.find('.canvas').exists()).toBe(true)
        expect(w.findAll('[data-node]')).toHaveLength(9)
    })

    it('changes the name and description in the dialog of the name button, on Apply', async () => {
        const w = await mountEditor()
        await openInfo()
        typeIn('[data-test="pipeline-info-dialog"] [data-test="pipeline-name"]', 'Renamed')
        typeIn('[data-test="pipeline-info-dialog"] [data-test="pipeline-description"]', 'Two')
        await flushPromises()
        // nothing changes until Apply
        expect(infoButton().textContent?.trim()).toBe('Example')
        expect(w.find('[data-test="unsaved"]').exists()).toBe(false)

        clickIn('[data-test="pipeline-info-apply"]')
        await flushPromises()
        expect(infoDialog()).toBeNull()
        expect(infoButton().textContent?.trim()).toBe('Renamed')
        expect(infoButton().getAttribute('title')).toBe('Two')
        expect(w.find('[data-test="unsaved"]').exists()).toBe(true)
        expect(api.updatePipeline).not.toHaveBeenCalled()
    })

    it('drops the name dialog’s changes on Cancel and starts from the draft on the next opening', async () => {
        const w = await mountEditor()
        await openInfo()
        typeIn('[data-test="pipeline-info-dialog"] [data-test="pipeline-name"]', 'Renamed')
        await flushPromises()
        clickIn('[data-test="pipeline-info-cancel"]')
        await flushPromises()
        expect(infoDialog()).toBeNull()
        expect(infoButton().textContent?.trim()).toBe('Example')
        expect(w.find('[data-test="unsaved"]').exists()).toBe(false)

        await openInfo()
        expect(infoInput('name')?.value).toBe('Example')
    })

    it('shows the inline value only of an unwired value input, read only', async () => {
        const w = await mountEditor()
        // Save's folder is unwired: the node shows its inline value as text.
        const save = w.find('[data-node="save"] [data-test="inline-folder"]')
        expect(save.exists()).toBe(true)
        expect(save.element.tagName).toBe('SPAN')
        expect(save.text()).toBe('/out')
        // Load's folder is wired from the property: no field.
        expect(w.find('[data-node="load"] [data-test="inline-folder"]').exists()).toBe(false)
        expect(w.find('[data-node="load"] [data-handle="target:folder"]').exists()).toBe(true)
        // Load's extensions input is optional: unwired, its setting applies, so
        // it shows no inline value, only its list socket.
        expect(w.find('[data-node="load"] [data-test="inline-extensions"]').exists()).toBe(false)
        const socket = w.find('[data-node="load"] [data-handle="target:extensions"]')
        expect(socket.classes()).toContain('port-list')
    })

    describe('numbered inputs', () => {
        // The Container h-mp4 with its video wire (e4) removed.
        function withoutE4(): Pipeline {
            const g = userExample()
            return pipeline({ graph: { ...g, edges: g.edges.filter((e) => e.id !== 'e4') } })
        }

        // The target handles of a node, top to bottom, with their row's label.
        function inputsOf(w: VueWrapper, nodeId: string) {
            return w
                .findAll(`[data-node="${nodeId}"] .port.in`)
                .map((row) => [
                    row.find('[data-handle]').attributes('data-handle'),
                    row.find('.port-label').text()
                ])
        }

        it('shows a free Video 2 once Video 1 is wired, and has Vue Flow measure the node again', async () => {
            vi.mocked(api.getPipeline).mockResolvedValue(withoutE4())
            const w = await mountEditor()
            expect(inputsOf(w, 'h-mp4')).toEqual([
                ['target:video_1', 'Video 1'],
                ['target:audio_1', 'Audio 1'],
                ['target:subtitle_1', 'Subtitle 1']
            ])
            flowView.updateNodeInternals.mockClear()

            w.findComponent({ name: 'VueFlow' }).vm.$emit('connect', {
                source: 'high',
                sourceHandle: 'out',
                target: 'h-mp4',
                targetHandle: 'video_1'
            })
            await flushPromises()

            expect(inputsOf(w, 'h-mp4')).toEqual([
                ['target:video_1', 'Video 1'],
                ['target:video_2', 'Video 2'],
                ['target:audio_1', 'Audio 1'],
                ['target:subtitle_1', 'Subtitle 1']
            ])
            expect(flowView.updateNodeInternals).toHaveBeenCalledWith(['h-mp4'])
        })

        it('shows a free Merge In 2 once In 1 is wired, as for a Container', async () => {
            const g = userExample()
            g.nodes.push({
                id: 'merge',
                type: 'mock.merge',
                position: { x: 500, y: 0 },
                settings: { type: 'video' },
                inputs: {}
            })
            vi.mocked(api.getPipeline).mockResolvedValue(pipeline({ graph: g }))
            const w = await mountEditor()
            expect(inputsOf(w, 'merge')).toEqual([['target:in_1', 'In 1']])

            w.findComponent({ name: 'VueFlow' }).vm.$emit('connect', {
                source: 'high',
                sourceHandle: 'out',
                target: 'merge',
                targetHandle: 'in_1'
            })
            await flushPromises()

            expect(inputsOf(w, 'merge')).toEqual([
                ['target:in_1', 'In 1'],
                ['target:in_2', 'In 2']
            ])
        })

        it('relabels the numbered inputs by position when a middle wire is removed, as a reload shows them', async () => {
            const g = userExample()
            g.edges.push(
                {
                    id: 'v2',
                    from: { node: 'low', port: 'out' },
                    to: { node: 'h-mp4', port: 'video_2' }
                },
                {
                    id: 'v3',
                    from: { node: 'low', port: 'out' },
                    to: { node: 'h-mp4', port: 'video_3' }
                }
            )
            vi.mocked(api.getPipeline).mockResolvedValue(pipeline({ graph: g }))
            const w = await mountEditor()
            const flow = w.findComponent({ name: 'VueFlow' })
            const edges = flow.props('edges') as { id: string }[]
            flow.vm.$emit(
                'update:edges',
                edges.filter((e) => e.id !== 'v2')
            )
            await flushPromises()

            const relabelled = [
                ['target:video_1', 'Video 1'],
                ['target:video_3', 'Video 2'],
                ['target:video_4', 'Video 3'],
                ['target:audio_1', 'Audio 1'],
                ['target:subtitle_1', 'Subtitle 1']
            ]
            expect(inputsOf(w, 'h-mp4')).toEqual(relabelled)

            // the saved graph reads back the same
            const saved = fromFlow(
                flow.props('nodes') as FlowNode[],
                flow.props('edges') as FlowEdge[]
            )
            vi.mocked(api.getPipeline).mockResolvedValue(pipeline({ graph: saved }))
            for (const m of mounted.splice(0)) m.unmount()
            const reloaded = await mountEditor()
            expect(inputsOf(reloaded, 'h-mp4')).toEqual(relabelled)
        })

        it('leaves Vue Flow alone when no node’s inputs change', async () => {
            const w = await mountEditor()
            flowView.updateNodeInternals.mockClear()
            w.findComponent({ name: 'VueFlow' }).vm.$emit('connect', {
                source: 'load',
                sourceHandle: 'files',
                target: 'save',
                targetHandle: 'in'
            })
            await flushPromises()
            expect(flowView.updateNodeInternals).not.toHaveBeenCalled()
        })
    })

    it('saves the graph from fromFlow', async () => {
        vi.mocked(api.updatePipeline).mockResolvedValue(pipeline({ name: 'Renamed' }))
        const w = await mountEditor()
        await rename('Renamed')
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

    it('shows the selected node read only on the right', async () => {
        const w = await mountEditor()
        w.findComponent({ name: 'VueFlow' }).vm.$emit('node-click', { node: { id: 'load' } })
        await flushPromises()
        const panel = w.find('[data-test="node-details"]')
        expect(panel.text()).toContain('Load videos from folder')
        expect(panel.find('[data-test="field-Extensions"]').text()).toBe('mkv')
        // the folder comes from the property's wire
        expect(panel.find('[data-test="field-Folder"]').text()).toBe('← Property · in')
        expect(panel.find('input').exists()).toBe(false)
    })

    it('edits a node in the dialog from the panel’s Edit button', async () => {
        vi.mocked(api.updatePipeline).mockResolvedValue(pipeline())
        const w = await mountEditor()
        w.findComponent({ name: 'VueFlow' }).vm.$emit('node-click', { node: { id: 'high' } })
        await flushPromises()
        await w.find('[data-test="node-edit"]').trigger('click')
        await flushPromises()
        typeIn('[data-test="node-edit-dialog"] [data-test="setting-tag"]', 'hq')
        await flushPromises()
        // nothing changes until Apply
        expect(w.find('[data-test="unsaved"]').exists()).toBe(false)
        clickIn('[data-test="node-edit-apply"]')
        await flushPromises()
        expect(w.find('[data-test="unsaved"]').exists()).toBe(true)
        expect(w.find('[data-test="field-Tag"]').text()).toBe('hq')

        await w.find('[data-test="pipeline-save"]').trigger('click')
        await flushPromises()
        const graph = vi.mocked(api.updatePipeline).mock.calls[0]![1].graph!
        expect(graph.nodes.find((n) => n.id === 'high')!.settings).toEqual({
            encoder: 'vaapi',
            qualityMode: 'fixed_bitrate',
            bitrate: 5000,
            h265Profile: 'auto',
            tag: 'hq'
        })
    })

    it('edits a node’s inline values in the dialog opened by a double click', async () => {
        vi.mocked(api.updatePipeline).mockResolvedValue(pipeline())
        const w = await mountEditor()
        w.findComponent({ name: 'VueFlow' }).vm.$emit('node-double-click', { node: { id: 'save' } })
        await flushPromises()
        typeIn('[data-test="node-edit-dialog"] [data-test="input-folder"]', '/elsewhere')
        await flushPromises()
        clickIn('[data-test="node-edit-apply"]')
        await flushPromises()
        expect(w.find('[data-node="save"] [data-test="inline-folder"]').text()).toBe('/elsewhere')

        await w.find('[data-test="pipeline-save"]').trigger('click')
        await flushPromises()
        const graph = vi.mocked(api.updatePipeline).mock.calls[0]![1].graph!
        expect(graph.nodes.find((n) => n.id === 'save')!.inputs).toEqual({ folder: '/elsewhere' })
    })

    it('drops the dialog’s changes on Cancel', async () => {
        const w = await mountEditor()
        w.findComponent({ name: 'VueFlow' }).vm.$emit('node-double-click', { node: { id: 'high' } })
        await flushPromises()
        typeIn('[data-test="node-edit-dialog"] [data-test="setting-tag"]', 'hq')
        await flushPromises()
        const cancel = Array.from(document.body.querySelectorAll<HTMLElement>('button')).find(
            (b) => b.textContent?.trim() === 'Cancel'
        )
        cancel!.click()
        await flushPromises()
        expect(w.find('[data-test="unsaved"]').exists()).toBe(false)
    })

    describe('wires after a node edit', () => {
        // A graph saved before Re-encode output video: its out still wired
        // straight into Save's file input (edge 11), flagged by the server.
        function staleWire(): Pipeline {
            const g = userExample()
            g.edges.push({
                id: 'stale',
                from: { node: 'high', port: 'out' },
                to: { node: 'save', port: 'in' }
            })
            return pipeline({
                graph: g,
                valid: false,
                problems: [{ pointer: '/graph/edges/11', detail: 'socket types differ' }]
            })
        }

        function canvasEdge(w: VueWrapper, id: string) {
            const edges = w.findComponent({ name: 'VueFlow' }).props('edges') as (FlowEdge & {
                class?: string
            })[]
            return edges.find((e) => e.id === id)
        }

        async function editTag(w: VueWrapper, nodeId: string) {
            w.findComponent({ name: 'VueFlow' }).vm.$emit('node-double-click', {
                node: { id: nodeId }
            })
            await flushPromises()
            typeIn('[data-test="node-edit-dialog"] [data-test="setting-tag"]', 'hq')
            await flushPromises()
            clickIn('[data-test="node-edit-apply"]')
            await flushPromises()
        }

        it('keeps a wire that already did not fit, with its problem, when another node is edited', async () => {
            vi.mocked(api.getPipeline).mockResolvedValue(staleWire())
            const w = await mountEditor()
            expect(canvasEdge(w, 'stale')?.class).toContain('edge-problem')

            await editTag(w, 'low')
            expect(w.find('[data-test="unsaved"]').exists()).toBe(true)
            expect(canvasEdge(w, 'stale')?.class).toContain('edge-problem')
        })

        it('keeps a wire that already did not fit when its own node is edited', async () => {
            vi.mocked(api.getPipeline).mockResolvedValue(staleWire())
            const w = await mountEditor()
            await editTag(w, 'high')
            expect(w.find('[data-test="unsaved"]').exists()).toBe(true)
            expect(canvasEdge(w, 'stale')?.class).toContain('edge-problem')
        })

        it('drops the wires a property’s type change breaks', async () => {
            const w = await mountEditor()
            expect(canvasEdge(w, 'e1')).toBeDefined()
            w.findComponent({ name: 'VueFlow' }).vm.$emit('node-double-click', {
                node: { id: 'prop' }
            })
            await flushPromises()
            w.findAllComponents(Select)
                .find((s) => s.props('inputId') === 'setting-type')!
                .vm.$emit('update:modelValue', 'text')
            await flushPromises()
            clickIn('[data-test="node-edit-apply"]')
            await flushPromises()
            expect(canvasEdge(w, 'e1')).toBeUndefined()
            expect(canvasEdge(w, 'e2')).toBeDefined()
        })

        it('drops the wires a Merge’s type change breaks', async () => {
            const g = userExample()
            g.nodes.push({
                id: 'merge',
                type: 'mock.merge',
                position: { x: 500, y: 0 },
                settings: { type: 'video' },
                inputs: {}
            })
            g.edges.push(
                {
                    id: 'mh',
                    from: { node: 'high', port: 'out' },
                    to: { node: 'merge', port: 'in_1' }
                },
                {
                    id: 'ml',
                    from: { node: 'low', port: 'out' },
                    to: { node: 'merge', port: 'in_2' }
                }
            )
            vi.mocked(api.getPipeline).mockResolvedValue(pipeline({ graph: g }))
            const w = await mountEditor()
            expect(canvasEdge(w, 'mh')).toBeDefined()
            w.findComponent({ name: 'VueFlow' }).vm.$emit('node-double-click', {
                node: { id: 'merge' }
            })
            await flushPromises()
            w.findAllComponents(Select)
                .find((s) => s.props('inputId') === 'setting-type')!
                .vm.$emit('update:modelValue', 'audio')
            await flushPromises()
            clickIn('[data-test="node-edit-apply"]')
            await flushPromises()
            expect(canvasEdge(w, 'mh')).toBeUndefined()
            expect(canvasEdge(w, 'ml')).toBeUndefined()
            expect(canvasEdge(w, 'e4')).toBeDefined()
        })
    })

    it('adds a node from the palette', async () => {
        const w = await mountEditor()
        await w.find('[data-test="palette-item-property"]').trigger('click')
        await flushPromises()
        expect(w.findAll('[data-node]')).toHaveLength(10)
        expect(w.text()).toContain('Property · property')
        expect(w.find('[data-test="unsaved"]').exists()).toBe(true)
    })

    it('puts the back link, the name button, the status, Preview and Save in the top bar, in that order', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
        await mountEditor()
        await rename('Renamed')
        const header = document.getElementById(APP_HEADER_CONTEXT_ID)!
        const back = header.querySelector<HTMLAnchorElement>('[data-test="editor-back"]')
        expect(back?.getAttribute('href')).toBe('/pipelines/p1')
        const order = Array.from(header.querySelectorAll('[data-test]'))
            .map((el) => el.getAttribute('data-test'))
            .filter((t) =>
                [
                    'editor-back',
                    'pipeline-info',
                    'unsaved',
                    'pipeline-invalid',
                    'pipeline-preview',
                    'pipeline-save'
                ].includes(t ?? '')
            )
        expect(order).toEqual([
            'editor-back',
            'pipeline-info',
            'unsaved',
            'pipeline-invalid',
            'pipeline-preview',
            'pipeline-save'
        ])
        expect(infoButton().getAttribute('aria-haspopup')).toBe('dialog')
        // the name and description are edited in the dialog, not in the bar
        expect(header.querySelector('input')).toBeNull()
        // no toolbar row and no bottom rail left in the view
        expect(document.body.querySelector('.editor-head')).toBeNull()
        expect(document.body.querySelector('.editor .bottom')).toBeNull()
    })

    it('shows no Invalid button and no problems for a valid pipeline', async () => {
        await mountEditor()
        expect(document.body.querySelector('[data-test="pipeline-invalid"]')).toBeNull()
        expect(document.body.querySelector('[data-test="problems"]')).toBeNull()
    })

    it('lists the problems in the dialog of the Invalid button and outlines their nodes', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
        const w = await mountEditor()
        // the problems are not on the page until Invalid is clicked
        expect(problemsDialog()).toBeNull()
        expect(document.body.querySelector('[data-test="problems"]')).toBeNull()
        expect(w.find('[data-node="save"] .pipeline-node').classes()).toContain('has-problem')
        expect(w.find('[data-node="load"] .pipeline-node').classes()).not.toContain('has-problem')

        clickIn(`#${APP_HEADER_CONTEXT_ID} [data-test="pipeline-invalid"]`)
        await flushPromises()
        const panel = problemsDialog()!.querySelector('[data-test="problems"]')!
        expect(panel.textContent).toContain('the graph has no sink')
        expect(panel.textContent).toContain('Save to folder')
        expect(panel.textContent).toContain('folder is not set')
        expect(panel.textContent).toContain('socket types differ')
        expect(problemsDialog()!.querySelector('[data-test="problems-stale"]')).toBeNull()
    })

    it('titles the problems dialog with the count, its only heading', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
        await mountEditor()
        clickIn('[data-test="pipeline-invalid"]')
        await flushPromises()
        const dialog = problemsDialog()!
        const title = document.getElementById(dialog.getAttribute('aria-labelledby')!)
        expect(title?.textContent?.trim()).toBe('3 problems in the saved pipeline')
        expect(dialog.querySelector('h3')).toBeNull()
        expect(dialog.querySelector('[aria-label="Problems"]')).toBeNull()
    })

    it('selects a problem’s node and closes the dialog', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
        const w = await mountEditor()
        clickIn('[data-test="pipeline-invalid"]')
        await flushPromises()
        const link = Array.from(
            problemsDialog()!.querySelectorAll<HTMLButtonElement>('button.where')
        ).find((b) => b.textContent?.includes('Save to folder'))
        link!.click()
        await flushPromises()
        expect(problemsDialog()).toBeNull()
        expect(w.find('[data-test="node-details"]').text()).toContain('Save to folder')
    })

    it('selects a problem’s wire on the canvas and closes the dialog', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
        const w = await mountEditor()
        expect(w.find('[data-edge="e1"]').classes()).not.toContain('selected')
        clickIn('[data-test="pipeline-invalid"]')
        await flushPromises()
        const link = Array.from(
            problemsDialog()!.querySelectorAll<HTMLButtonElement>('button.where')
        ).find((b) => b.textContent?.includes('Wire'))
        link!.click()
        await flushPromises()
        expect(problemsDialog()).toBeNull()
        expect(w.find('[data-edge="e1"]').classes()).toContain('selected')
        expect(w.find('[data-edge="e2"]').classes()).not.toContain('selected')
    })

    it('drops the side panel’s node when a wire is clicked', async () => {
        const w = await mountEditor()
        const flow = w.findComponent({ name: 'VueFlow' })
        flow.vm.$emit('node-click', { node: { id: 'load' } })
        await flushPromises()
        expect(w.find('[data-test="node-details"]').exists()).toBe(true)
        flow.vm.$emit('edge-click', { edge: { id: 'e2' } })
        await flushPromises()
        expect(w.find('[data-test="node-details"]').exists()).toBe(false)
        expect(w.find('.hint').exists()).toBe(true)
    })

    it('clears the side panel when a wire’s problem is selected', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
        const w = await mountEditor()
        w.findComponent({ name: 'VueFlow' }).vm.$emit('node-click', { node: { id: 'load' } })
        await flushPromises()
        expect(w.find('[data-test="node-details"]').exists()).toBe(true)
        clickIn('[data-test="pipeline-invalid"]')
        await flushPromises()
        problemLink('Wire').click()
        await flushPromises()
        expect(w.find('[data-test="node-details"]').exists()).toBe(false)
        expect(w.find('[data-edge="e1"]').classes()).toContain('selected')
    })

    it('deselects a selected wire when a node’s problem is selected', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
        const w = await mountEditor()
        clickIn('[data-test="pipeline-invalid"]')
        await flushPromises()
        problemLink('Wire').click()
        await flushPromises()
        expect(w.find('[data-edge="e1"]').classes()).toContain('selected')
        clickIn('[data-test="pipeline-invalid"]')
        await flushPromises()
        problemLink('Save to folder').click()
        await flushPromises()
        expect(w.find('[data-edge="e1"]').classes()).not.toContain('selected')
        expect(w.find('[data-test="node-details"]').text()).toContain('Save to folder')
    })

    it('pans to the centre of an off-screen problem node, keeping the zoom', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
        const w = await mountEditor()
        canvasMeasures(w, 800, 600)
        // Save to folder sits at 800,0: its centre 850,20 is at 1600 on screen
        flowView.viewport = { x: -100, y: 0, zoom: 2 }
        clickIn('[data-test="pipeline-invalid"]')
        await flushPromises()
        problemLink('Save to folder').click()
        await flushPromises()
        expect(flowView.setCenter).toHaveBeenCalledOnce()
        expect(flowView.setCenter).toHaveBeenCalledWith(850, 20, { zoom: 2, duration: 300 })
    })

    it('pans to the middle of an off-screen problem wire, keeping the zoom', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
        const w = await mountEditor()
        canvasMeasures(w, 800, 600)
        // e1 joins prop (0,0) and load (200,0): between their centres is
        // 150,20, on screen at 150 * 0.5 - 200 = -125
        flowView.viewport = { x: -200, y: 0, zoom: 0.5 }
        clickIn('[data-test="pipeline-invalid"]')
        await flushPromises()
        problemLink('Wire').click()
        await flushPromises()
        expect(flowView.setCenter).toHaveBeenCalledOnce()
        expect(flowView.setCenter).toHaveBeenCalledWith(150, 20, { zoom: 0.5, duration: 300 })
    })

    it('does not pan to a problem already in view', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
        const w = await mountEditor()
        canvasMeasures(w, 800, 600)
        clickIn('[data-test="pipeline-invalid"]')
        await flushPromises()
        problemLink('Wire').click()
        await flushPromises()
        // Save to folder's centre 850,20 is on screen at 550,20
        flowView.viewport = { x: -300, y: 0, zoom: 1 }
        clickIn('[data-test="pipeline-invalid"]')
        await flushPromises()
        problemLink('Save to folder').click()
        await flushPromises()
        expect(w.find('[data-test="node-details"]').text()).toContain('Save to folder')
        expect(flowView.setCenter).not.toHaveBeenCalled()
    })

    it('lists the problem of a wire removed since the save as a deleted wire, not a link', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
        const w = await mountEditor()
        const flow = w.findComponent({ name: 'VueFlow' })
        const edges = flow.props('edges') as { id: string }[]
        flow.vm.$emit(
            'update:edges',
            edges.filter((e) => e.id !== 'e1')
        )
        await flushPromises()
        clickIn('[data-test="pipeline-invalid"]')
        await flushPromises()
        const panel = problemsDialog()!.querySelector('[data-test="problems"]')!
        const row = Array.from(panel.querySelectorAll('li')).find((li) =>
            li.textContent?.includes('socket types differ')
        )!
        expect(row.textContent).toContain('A deleted wire')
        expect(row.querySelector('button')).toBeNull()
    })

    it('keeps the saved version’s Invalid until the unsaved changes are checked, saying so', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
        const w = await mountEditor()
        await w.find('[data-test="palette-item-property"]').trigger('click')
        await flushPromises()
        expect(w.find('[data-test="unsaved"]').exists()).toBe(true)
        expect(api.validatePipelineGraph).not.toHaveBeenCalled()

        clickIn('[data-test="pipeline-invalid"]')
        await flushPromises()
        expect(
            problemsDialog()!.querySelector('[data-test="problems-stale"]')?.textContent
        ).toContain('saved version')
        expect(problemsDialog()!.textContent).toContain('folder is not set')
    })

    it('points a save with problems to the Invalid button', async () => {
        vi.mocked(api.updatePipeline).mockResolvedValue(invalidPipeline())
        const w = await mountEditor()
        await w.find('[data-test="pipeline-save"]').trigger('click')
        await flushPromises()
        const detail = document.body.querySelector('.p-toast-detail')?.textContent ?? ''
        expect(detail).toContain('Invalid')
        expect(detail).not.toContain('below the canvas')
        expect(w.find('[data-test="pipeline-invalid"]').exists()).toBe(true)
    })

    it('marks the name button on a refused name and shows the message in its dialog', async () => {
        vi.mocked(api.updatePipeline).mockRejectedValue(nameRefused())
        const w = await mountEditor()
        await rename('Taken')
        expect(document.body.querySelector('[data-test="pipeline-info-error"]')).toBeNull()

        await w.find('[data-test="pipeline-save"]').trigger('click')
        await flushPromises()
        // the toast, the mark on the button, and no dialog opening by itself
        expect(document.body.querySelector('.p-toast-detail')?.textContent).toContain(
            'invalid pipeline'
        )
        expect(infoButton().querySelector('[data-test="pipeline-info-error"]')).not.toBeNull()
        expect(infoButton().getAttribute('aria-label')).toContain('refused')
        expect(infoDialog()).toBeNull()

        await openInfo()
        expect(infoInput('name')?.value).toBe('Taken')
        expect(infoInput('name')?.getAttribute('aria-invalid')).toBe('true')
        expect(
            infoDialog()!.querySelector('[data-test="pipeline-name-error"]')?.textContent
        ).toContain('a pipeline with this name already exists')
        expect(infoDialog()!.querySelector('[data-test="pipeline-description-error"]')).toBeNull()
    })

    it('shows a refused description in the dialog of the name button', async () => {
        vi.mocked(api.updatePipeline).mockRejectedValue(
            problem(422, {
                detail: 'invalid pipeline',
                errors: [{ pointer: '/description', detail: 'the description is too long' }]
            })
        )
        const w = await mountEditor()
        await w.find('[data-test="pipeline-save"]').trigger('click')
        await flushPromises()
        expect(infoButton().querySelector('[data-test="pipeline-info-error"]')).not.toBeNull()
        await openInfo()
        expect(
            infoDialog()!.querySelector('[data-test="pipeline-description-error"]')?.textContent
        ).toContain('the description is too long')
        expect(infoDialog()!.querySelector('[data-test="pipeline-name-error"]')).toBeNull()
    })

    it('clears the name button’s mark and the dialog’s message on the next Save', async () => {
        vi.mocked(api.updatePipeline).mockRejectedValueOnce(nameRefused())
        vi.mocked(api.updatePipeline).mockResolvedValue(pipeline({ name: 'Free' }))
        const w = await mountEditor()
        await w.find('[data-test="pipeline-save"]').trigger('click')
        await flushPromises()
        expect(infoButton().querySelector('[data-test="pipeline-info-error"]')).not.toBeNull()

        await rename('Free')
        await w.find('[data-test="pipeline-save"]').trigger('click')
        await flushPromises()
        expect(infoButton().querySelector('[data-test="pipeline-info-error"]')).toBeNull()
        expect(infoButton().getAttribute('aria-label')).not.toContain('refused')
        await openInfo()
        expect(infoDialog()!.querySelector('[data-test="pipeline-name-error"]')).toBeNull()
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

        await w.vm.$router.push('/pipelines/p2/edit')
        await flushPromises()
        // p2 is still loading: nothing of p1 is left to edit or save.
        expect(w.findAll('[data-node]')).toHaveLength(0)
        expect(w.find('[data-test="pipeline-save"]').exists()).toBe(false)
        expect(api.updatePipeline).not.toHaveBeenCalled()

        resolveB(pipeline({ id: 'p2', name: 'Other', graph: { version: 1, nodes: [], edges: [] } }))
        await flushPromises()
        expect(infoButton().textContent?.trim()).toBe('Other')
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
        expect(infoButton().textContent?.trim()).toBe('Server side')
    })

    it('keeps the canvas when a refetch after a save differs only in key order', async () => {
        // The server stores settings and inputs as maps and answers with sorted
        // keys; a new property's settings are built as { type, name }.
        // A running pipeline is polled every second, so refetches keep coming.
        vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
        try {
            const running = { lastRun: { id: 'r1', status: 'running' as const } }
            vi.mocked(api.getPipeline).mockResolvedValue(pipeline(running))
            let stored: Pipeline | undefined
            const sorted = (r: Record<string, unknown>) =>
                Object.fromEntries(Object.entries(r).sort(([a], [b]) => a.localeCompare(b)))
            vi.mocked(api.updatePipeline).mockImplementation(async (_id, input) => {
                const graph = {
                    ...input.graph!,
                    nodes: input.graph!.nodes.map((n) => ({
                        ...n,
                        settings: sorted(n.settings),
                        inputs: sorted(n.inputs)
                    }))
                }
                stored = pipeline({ ...running, ...input, graph })
                vi.mocked(api.getPipeline).mockResolvedValue(stored)
                return stored
            })
            const w = await mountEditor()
            await w.find('[data-test="palette-item-property"]').trigger('click')
            await flushPromises()
            expect(w.find('[data-test="node-details"]').exists()).toBe(true)

            await w.find('[data-test="pipeline-save"]').trigger('click')
            await flushPromises()
            // The run ends: the next poll brings the same graph, in the server's order.
            vi.mocked(api.getPipeline).mockResolvedValue({
                ...stored!,
                lastRun: { id: 'r1', status: 'complete' }
            })
            await vi.advanceTimersByTimeAsync(1000)
            await flushPromises()
            expect(api.getPipeline).toHaveBeenCalledTimes(3)
            expect(w.find('[data-test="unsaved"]').exists()).toBe(false)
            // no reload: the new node is still selected
            expect(w.find('[data-test="node-details"]').exists()).toBe(true)
            expect(w.findAll('[data-node]')).toHaveLength(10)
        } finally {
            vi.useRealTimers()
        }
    })

    it('keeps the canvas and the unsaved changes when a refetch fails, with a notice', async () => {
        // setTimeout too: a failed refetch is retried once, a second later.
        vi.useFakeTimers({
            toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval']
        })
        try {
            const w = await mountEditor()
            await rename('Renamed')
            await w.find('[data-test="palette-item-property"]').trigger('click')
            await flushPromises()
            const canvas = w.find('[data-test="vue-flow"]').element
            expect(w.find('[data-test="refresh-error"]').exists()).toBe(false)

            vi.mocked(api.getPipeline).mockRejectedValue(
                problem(500, { detail: 'database is locked' })
            )
            await vi.advanceTimersByTimeAsync(16000)
            await flushPromises()
            expect(api.getPipeline).toHaveBeenCalledTimes(3)
            expect(w.find('[data-test="refresh-error"]').text()).toBe(
                'Could not refresh this pipeline: database is locked'
            )
            // the same canvas, with the edits and the selection
            expect(w.find('[data-test="vue-flow"]').element).toBe(canvas)
            expect(w.findAll('[data-node]')).toHaveLength(10)
            expect(w.find('[data-test="node-details"]').exists()).toBe(true)
            expect(w.find('[data-test="unsaved"]').exists()).toBe(true)
            expect(infoButton().textContent?.trim()).toBe('Renamed')
        } finally {
            vi.useRealTimers()
        }
    })

    it('says a pipeline that was deleted elsewhere no longer exists, keeping the canvas', async () => {
        vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
        try {
            const w = await mountEditor()
            vi.mocked(api.getPipeline).mockRejectedValue(problem(404))
            await vi.advanceTimersByTimeAsync(15000)
            await flushPromises()
            expect(w.find('[data-test="refresh-error"]').text()).toBe(
                'This pipeline no longer exists.'
            )
            expect(w.findAll('[data-node]')).toHaveLength(9)
        } finally {
            vi.useRealTimers()
        }
    })

    it('stops polling a deleted pipeline and disables Save', async () => {
        vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
        try {
            const w = await mountEditor()
            vi.mocked(api.getPipeline).mockRejectedValue(problem(404))
            await vi.advanceTimersByTimeAsync(15000)
            await flushPromises()
            expect(api.getPipeline).toHaveBeenCalledTimes(2)
            await vi.advanceTimersByTimeAsync(60000)
            await flushPromises()
            expect(api.getPipeline).toHaveBeenCalledTimes(2)
            expect(w.find('[data-test="refresh-error"]').text()).toBe(
                'This pipeline no longer exists.'
            )
            expect(w.find('[data-test="pipeline-save"]').attributes('disabled')).toBeDefined()
        } finally {
            vi.useRealTimers()
        }
    })

    it('shows the load error when the first load fails', async () => {
        vi.mocked(api.getPipeline).mockRejectedValue(problem(404))
        const w = await mountEditor()
        expect(w.find('[data-test="load-error"]').text()).toBe('This pipeline does not exist.')
        expect(w.find('[data-test="vue-flow"]').exists()).toBe(false)
        expect(w.find('[data-test="refresh-error"]').exists()).toBe(false)
    })

    it('loads a default changed elsewhere, which keeps updatedAt, and saves it', async () => {
        // A running pipeline is polled every second: the refetch brings the new default.
        vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
        try {
            const running = { lastRun: { id: 'r1', status: 'running' as const } }
            vi.mocked(api.getPipeline).mockResolvedValue(pipeline(running))
            vi.mocked(api.updatePipeline).mockImplementation(async (_id, input) =>
                pipeline({ ...input })
            )
            const w = await mountEditor()
            const changed = userExample()
            const prop = changed.nodes.find((n) => n.id === 'prop')!
            prop.settings = { ...prop.settings, default: '/videos' }
            vi.mocked(api.getPipeline).mockResolvedValue(pipeline({ ...running, graph: changed }))
            await vi.advanceTimersByTimeAsync(1000)
            await flushPromises()
            expect(w.find('[data-test="unsaved"]').exists()).toBe(false)

            await rename('Renamed')
            await w.find('[data-test="pipeline-save"]').trigger('click')
            await flushPromises()
            const sent = vi.mocked(api.updatePipeline).mock.calls[0][1]
            expect(sent.graph!.nodes.find((n) => n.id === 'prop')!.settings.default).toBe('/videos')
        } finally {
            vi.useRealTimers()
        }
    })

    describe('Preview', () => {
        const previewRun: JobRun = {
            id: 'v1',
            job: 'pipeline-preview',
            pipelineId: 'p1',
            status: 'waiting',
            queuedAt: '2026-11-30T10:00:00Z'
        }
        const ended: JobRun = {
            ...previewRun,
            status: 'complete',
            startedAt: '2026-11-30T10:00:01Z',
            endedAt: '2026-11-30T10:00:02Z'
        }

        beforeEach(() => {
            vi.mocked(api.listPipelineRuns).mockResolvedValue([])
            vi.mocked(api.getPipelinePreview).mockResolvedValue(previewFixture())
            vi.mocked(api.getJobRunLog).mockResolvedValue('')
        })

        function previewButton() {
            const el = document.body.querySelector<HTMLButtonElement>(
                `#${APP_HEADER_CONTEXT_ID} [data-test="pipeline-preview"]`
            )
            if (!el) throw new Error('no Preview button in the top bar')
            return el
        }

        // The hint of the Preview button: its wrapper's tooltip, which a
        // disabled button cannot show, and the text it is described by.
        function previewHint() {
            const b = previewButton()
            const described = document.getElementById(b.getAttribute('aria-describedby') ?? '')
            return {
                title: b.closest('[data-test="pipeline-preview-hint"]')?.getAttribute('title'),
                described: described?.textContent?.trim()
            }
        }

        function dialog() {
            return document.body.querySelector<HTMLElement>('[role="dialog"]')
        }

        it('is a small secondary eye button, enabled for a saved valid pipeline', async () => {
            await mountEditor()
            const b = previewButton()
            expect(b.textContent?.trim()).toBe('Preview')
            expect(b.querySelector('.pi-eye')).not.toBeNull()
            expect(b.disabled).toBe(false)
            expect(previewHint().title).toBe(previewHint().described)
            expect(previewHint().title).toContain('saved pipeline')
            // the runs are not read while no preview dialog is open
            expect(api.listPipelineRuns).not.toHaveBeenCalled()
        })

        it('is disabled while there are unsaved changes, with a hint to save first', async () => {
            await mountEditor()
            await rename('Renamed')
            expect(previewButton().disabled).toBe(true)
            expect(previewHint().title).toBe(previewHint().described)
            expect(previewHint().title).toContain('Save')
            previewButton().click()
            await flushPromises()
            expect(api.previewPipeline).not.toHaveBeenCalled()
        })

        it('is disabled for an invalid pipeline', async () => {
            vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
            await mountEditor()
            expect(previewButton().disabled).toBe(true)
            expect(previewHint().title).toContain('problems')
        })

        it('is disabled once the pipeline was deleted', async () => {
            vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
            try {
                await mountEditor()
                vi.mocked(api.getPipeline).mockRejectedValue(problem(404))
                await vi.advanceTimersByTimeAsync(15000)
                await flushPromises()
                expect(previewButton().disabled).toBe(true)
                expect(previewHint().title).toBe('This pipeline no longer exists.')
            } finally {
                vi.useRealTimers()
            }
        })

        it('previews the saved pipeline and opens the run dialog on Result, staying in the editor', async () => {
            vi.mocked(api.previewPipeline).mockResolvedValue({ run: previewRun, reused: false })
            const w = await mountEditor()
            previewButton().click()
            await flushPromises()
            // empty properties: the server uses the stored defaults
            expect(api.previewPipeline).toHaveBeenCalledWith('p1', {})
            expect(dialog()?.textContent).toContain('Preview run: Example')
            expect(
                document.body
                    .querySelector('[data-test="run-tab-result"]')
                    ?.getAttribute('aria-selected')
            ).toBe('true')
            expect(document.body.querySelector('[data-test="preview-waiting"]')).not.toBeNull()
            // the opening dialog is the feedback: no toast
            expect(document.body.textContent).not.toContain('Preview queued')
            expect(w.vm.$router.currentRoute.value.fullPath).toBe('/pipelines/p1/edit')
            // the runs are read while it is open, so it follows the run
            expect(api.listPipelineRuns).toHaveBeenCalledWith('p1', expect.anything())
        })

        it('follows the run in the open dialog and shows what the preview found', async () => {
            vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
            try {
                vi.mocked(api.previewPipeline).mockResolvedValue({
                    run: previewRun,
                    reused: false
                })
                vi.mocked(api.listPipelineRuns).mockResolvedValue([previewRun])
                await mountEditor()
                previewButton().click()
                await flushPromises()
                expect(document.body.querySelector('[data-test="preview-waiting"]')).not.toBeNull()

                vi.mocked(api.listPipelineRuns).mockResolvedValue([ended])
                await vi.advanceTimersByTimeAsync(1000)
                await flushPromises()
                expect(api.getPipelinePreview).toHaveBeenCalledWith('p1', 'v1', expect.anything())
                expect(document.body.querySelector('[data-test="preview-inputs"]')).not.toBeNull()
            } finally {
                vi.useRealTimers()
            }
        })

        it('opens the preview already running, saying so', async () => {
            vi.mocked(api.previewPipeline).mockResolvedValue({
                run: { ...previewRun, status: 'running' },
                reused: true
            })
            await mountEditor()
            previewButton().click()
            await flushPromises()
            expect(dialog()).not.toBeNull()
            expect(document.body.textContent).toContain('Preview already running')
            expect(document.body.textContent).toContain(
                'A preview of this pipeline is already waiting or running.'
            )
        })

        // The runs list cached from before the request still has the reused run
        // as waiting: the dialog shows the request's answer until a refetch made
        // after it lands, then follows the list.
        it('shows a reused run as the request answered it until the runs are refetched', async () => {
            const qc = testQueryClient()
            qc.setQueryData(queryKeys.pipelineRuns('p1'), [previewRun], {
                updatedAt: Date.now() - 60_000
            })
            vi.mocked(api.previewPipeline).mockResolvedValue({
                run: { ...previewRun, status: 'running', startedAt: '2026-11-30T10:00:01Z' },
                reused: true
            })
            let answerRuns: (runs: JobRun[]) => void = () => {}
            vi.mocked(api.listPipelineRuns).mockImplementation(
                () => new Promise((resolve) => (answerRuns = resolve))
            )
            await mountEditor(qc)
            previewButton().click()
            await flushPromises()
            const meta = () => document.body.querySelector('[data-test="run-log-meta"] .p-tag')
            expect(api.listPipelineRuns).toHaveBeenCalled()
            expect(meta()?.textContent?.trim()).toBe('running')

            answerRuns([ended])
            await flushPromises()
            expect(meta()?.textContent?.trim()).toBe('complete')
        })

        // A runs fetch still in flight when the dialog closed holds the run as
        // it was then: the next preview cancels it, so its late answer is not
        // taken for a fetch made after the request answered.
        it('ignores a runs fetch left in flight by the closed dialog', async () => {
            vi.mocked(api.previewPipeline).mockResolvedValue({ run: previewRun, reused: false })
            const answers: ((runs: JobRun[]) => void)[] = []
            vi.mocked(api.listPipelineRuns).mockImplementation(
                () => new Promise((resolve) => answers.push(resolve))
            )
            await mountEditor()
            previewButton().click()
            await flushPromises()
            expect(answers).toHaveLength(1)
            dialog()!.querySelector<HTMLButtonElement>('.p-dialog-close-button')!.click()
            await flushPromises()

            vi.mocked(api.previewPipeline).mockResolvedValue({
                run: { ...previewRun, status: 'running', startedAt: '2026-11-30T10:00:01Z' },
                reused: true
            })
            previewButton().click()
            await flushPromises()
            const meta = () => document.body.querySelector('[data-test="run-log-meta"] .p-tag')
            expect(meta()?.textContent?.trim()).toBe('running')

            answers[0]([previewRun])
            await flushPromises()
            expect(meta()?.textContent?.trim()).toBe('running')

            expect(answers).toHaveLength(2)
            answers[1]([ended])
            await flushPromises()
            expect(meta()?.textContent?.trim()).toBe('complete')
        })

        it('links to the Run tab when a property has no value', async () => {
            vi.mocked(api.previewPipeline).mockRejectedValue(
                problem(422, {
                    detail: 'invalid pipeline: properties/in: a value is required',
                    errors: [{ pointer: '/properties/in', detail: 'a value is required' }]
                })
            )
            const w = await mountEditor()
            previewButton().click()
            await flushPromises()
            expect(dialog()).toBeNull()
            const toast = document.body.querySelector('[data-test="run-missing-values"]')
            expect(toast?.textContent).toContain('Example needs values to preview')
            expect(toast?.textContent).toContain('in.')
            const link = document.body.querySelector<HTMLAnchorElement>(
                '[data-test="run-missing-values-link"]'
            )
            expect(link?.getAttribute('href')).toBe('/pipelines/p1?tab=run')
            expect(w.vm.$router.currentRoute.value.fullPath).toBe('/pipelines/p1/edit')
        })

        it('says so when the preview cannot start', async () => {
            vi.mocked(api.previewPipeline).mockRejectedValue(
                problem(500, { detail: 'database is locked' })
            )
            await mountEditor()
            previewButton().click()
            await flushPromises()
            expect(dialog()).toBeNull()
            expect(document.body.textContent).toContain('The preview could not be started')
            expect(document.body.textContent).toContain('database is locked')
            expect(document.body.querySelector('[data-test="run-missing-values-link"]')).toBeNull()
        })
    })

    describe('validating the unsaved changes', () => {
        // The graph the editor sends for validation: the canvas's, without positions.
        function sentGraph(): Graph {
            const call = vi.mocked(api.validatePipelineGraph).mock.calls.at(-1)
            if (!call) throw new Error('no validation was sent')
            return call[0]
        }

        // The id of the node the palette added last (the editor selects it).
        function addedNodeId(w: VueWrapper) {
            return w.findAll('[data-node]').at(-1)!.attributes('data-node')!
        }

        // A validation answer that names the node at index i of the graph sent.
        function nodeProblem(i: number): PipelineValidation {
            return {
                valid: false,
                problems: [
                    { pointer: `/graph/nodes/${i}/settings/name`, detail: 'a draft problem' }
                ]
            }
        }

        async function addProperty(w: VueWrapper) {
            await w.find('[data-test="palette-item-property"]').trigger('click')
            await flushPromises()
        }

        async function editTag(w: VueWrapper, nodeId: string, tag: string) {
            w.findComponent({ name: 'VueFlow' }).vm.$emit('node-double-click', {
                node: { id: nodeId }
            })
            await flushPromises()
            typeIn('[data-test="node-edit-dialog"] [data-test="setting-tag"]', tag)
            await flushPromises()
            clickIn('[data-test="node-edit-apply"]')
            await flushPromises()
        }

        function invalidButton() {
            return document.body.querySelector<HTMLElement>(
                `#${APP_HEADER_CONTEXT_ID} [data-test="pipeline-invalid"]`
            )
        }

        it('validates an edit 600 ms after it, without saving', async () => {
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            await vi.advanceTimersByTimeAsync(599)
            expect(api.validatePipelineGraph).not.toHaveBeenCalled()

            await vi.advanceTimersByTimeAsync(1)
            expect(api.validatePipelineGraph).toHaveBeenCalledOnce()
            const canvas = w.findComponent({ name: 'VueFlow' })
            const flow = { nodes: canvas.props('nodes'), edges: canvas.props('edges') }
            expect(sentGraph()).toEqual(
                withoutPositions(fromFlow(flow.nodes as never, flow.edges as never))
            )
            expect(api.updatePipeline).not.toHaveBeenCalled()
            expect(w.find('[data-test="unsaved"]').exists()).toBe(true)
        })

        it('waits for the last of quick edits', async () => {
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            await vi.advanceTimersByTimeAsync(400)
            await editTag(w, 'high', 'hq')
            await vi.advanceTimersByTimeAsync(400)
            expect(api.validatePipelineGraph).not.toHaveBeenCalled()
            await vi.advanceTimersByTimeAsync(200)
            expect(api.validatePipelineGraph).toHaveBeenCalledOnce()
            expect(sentGraph().nodes).toHaveLength(10)
            expect(sentGraph().nodes.find((n) => n.id === 'high')!.settings.tag).toBe('hq')
        })

        it('shows Invalid, the outlines and the dialog from the unsaved changes, and drops them when an edit fixes them', async () => {
            vi.mocked(api.validatePipelineGraph).mockResolvedValueOnce(nodeProblem(9))
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            const added = addedNodeId(w)
            // the saved version is valid: nothing until the answer
            expect(invalidButton()).toBeNull()

            await vi.advanceTimersByTimeAsync(600)
            expect(invalidButton()).not.toBeNull()
            expect(invalidButton()!.getAttribute('title')).toBe(
                'Show the problems of the unsaved changes'
            )
            expect(w.find(`[data-node="${added}"] .pipeline-node`).classes()).toContain(
                'has-problem'
            )
            expect(w.find('[data-node="save"] .pipeline-node').classes()).not.toContain(
                'has-problem'
            )

            invalidButton()!.click()
            await vi.advanceTimersByTimeAsync(0)
            const dialog = problemsDialog()!
            const title = document.getElementById(dialog.getAttribute('aria-labelledby')!)
            expect(title?.textContent?.trim()).toBe('1 problem in the unsaved changes')
            expect(dialog.querySelector('[data-test="problems-stale"]')).toBeNull()
            expect(dialog.textContent).toContain('a draft problem')
            expect(dialog.textContent).toContain('Property · property')
            dialog.querySelector<HTMLButtonElement>('.p-dialog-close-button')!.click()
            await vi.advanceTimersByTimeAsync(0)

            // the next edit is valid: Invalid goes, the changes are still unsaved
            await editTag(w, 'high', 'hq')
            await vi.advanceTimersByTimeAsync(600)
            expect(api.validatePipelineGraph).toHaveBeenCalledTimes(2)
            expect(invalidButton()).toBeNull()
            expect(w.find(`[data-node="${added}"] .pipeline-node`).classes()).not.toContain(
                'has-problem'
            )
            expect(w.find('[data-test="unsaved"]').exists()).toBe(true)
            expect(api.updatePipeline).not.toHaveBeenCalled()
        })

        it('maps the problems against the graph that was sent, not the saved one', async () => {
            // the saved pipeline flags its node 8 (Save to folder); the draft
            // removed node 0, so index 7 of the graph sent is Save to folder
            vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
            vi.mocked(api.validatePipelineGraph).mockResolvedValue(nodeProblem(7))
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            const flow = w.findComponent({ name: 'VueFlow' })
            flow.vm.$emit(
                'update:nodes',
                (flow.props('nodes') as { id: string }[]).filter((n) => n.id !== 'prop')
            )
            await vi.advanceTimersByTimeAsync(600)
            expect(sentGraph().nodes[7]!.id).toBe('save')
            expect(w.find('[data-node="save"] .pipeline-node').classes()).toContain('has-problem')
            expect(w.find('[data-node="high"] .pipeline-node').classes()).not.toContain(
                'has-problem'
            )
        })

        it('asks nothing for a node move or a rename alone, keeping the saved status', async () => {
            vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            const flow = w.findComponent({ name: 'VueFlow' })
            flow.vm.$emit(
                'update:nodes',
                (flow.props('nodes') as { id: string; position: { x: number } }[]).map((n) =>
                    n.id === 'high' ? { ...n, position: { x: n.position.x + 50, y: 300 } } : n
                )
            )
            await vi.advanceTimersByTimeAsync(0)
            expect(w.find('[data-test="unsaved"]').exists()).toBe(true)
            await rename('Renamed')
            await vi.advanceTimersByTimeAsync(5000)
            expect(api.validatePipelineGraph).not.toHaveBeenCalled()

            // the saved problems cover the graph: no note that they may be out of date
            invalidButton()!.click()
            await vi.advanceTimersByTimeAsync(0)
            expect(problemsDialog()!.querySelector('[data-test="problems-stale"]')).toBeNull()
            const title = document.getElementById(
                problemsDialog()!.getAttribute('aria-labelledby')!
            )
            expect(title?.textContent?.trim()).toBe('3 problems in the saved pipeline')
        })

        it('ignores an answer that comes after a newer one', async () => {
            const answers: ((v: PipelineValidation) => void)[] = []
            vi.mocked(api.validatePipelineGraph).mockImplementation(
                () => new Promise((resolve) => answers.push(resolve))
            )
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            await vi.advanceTimersByTimeAsync(600)
            await editTag(w, 'high', 'hq')
            await vi.advanceTimersByTimeAsync(600)
            expect(answers).toHaveLength(2)

            answers[1]!({ valid: true, problems: [] })
            await vi.advanceTimersByTimeAsync(0)
            answers[0]!(nodeProblem(9))
            await vi.advanceTimersByTimeAsync(0)
            expect(invalidButton()).toBeNull()
        })

        it('keeps the last answer while the next validation runs and when it fails', async () => {
            vi.mocked(api.validatePipelineGraph).mockResolvedValueOnce(nodeProblem(9))
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            await vi.advanceTimersByTimeAsync(600)
            expect(invalidButton()).not.toBeNull()

            let fail: (err: unknown) => void = () => {}
            vi.mocked(api.validatePipelineGraph).mockImplementationOnce(
                () => new Promise((_resolve, reject) => (fail = reject))
            )
            await editTag(w, 'high', 'hq')
            await vi.advanceTimersByTimeAsync(600)
            expect(api.validatePipelineGraph).toHaveBeenCalledTimes(2)
            expect(invalidButton()).not.toBeNull()
            fail(problem(500, { detail: 'boom' }))
            await vi.advanceTimersByTimeAsync(0)
            expect(invalidButton()).not.toBeNull()
        })

        function notChecked() {
            return document.body.querySelector<HTMLElement>(
                `#${APP_HEADER_CONTEXT_ID} [data-test="not-checked"]`
            )
        }

        function staleNote() {
            return problemsDialog()?.querySelector('[data-test="problems-stale"]')?.textContent
        }

        it('says when the unsaved changes could not be checked, with the reason', async () => {
            // the saved version is valid: no Invalid button to carry the failure
            vi.mocked(api.validatePipelineGraph).mockRejectedValue(
                problem(422, { detail: 'the graph is malformed' })
            )
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            await vi.advanceTimersByTimeAsync(600)
            expect(api.validatePipelineGraph).toHaveBeenCalledOnce()
            expect(invalidButton()).toBeNull()
            const tag = notChecked()
            expect(tag?.textContent?.trim()).toBe('Not checked')
            expect(tag?.getAttribute('title')).toBe(
                'Your changes could not be checked: the graph is malformed'
            )
            expect(tag?.querySelector('.pi-exclamation-triangle')).not.toBeNull()
        })

        it('gives the reason in the problems dialog of the saved version', async () => {
            vi.mocked(api.getPipeline).mockResolvedValue(invalidPipeline())
            vi.mocked(api.validatePipelineGraph).mockRejectedValue(
                Object.assign(new Error('Network Error'), { request: {} })
            )
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            await vi.advanceTimersByTimeAsync(600)
            expect(notChecked()).not.toBeNull()

            invalidButton()!.click()
            await vi.advanceTimersByTimeAsync(0)
            expect(staleNote()).toContain('saved version')
            expect(staleNote()).toContain(
                'your changes could not be checked: The server could not be reached.'
            )
            expect(staleNote()).not.toContain('not checked yet')
            expect(problemsDialog()!.textContent).toContain('folder is not set')
        })

        it('keeps an earlier answer with the reason a later check failed', async () => {
            vi.mocked(api.validatePipelineGraph)
                .mockResolvedValueOnce(nodeProblem(9))
                .mockRejectedValueOnce(problem(500, { detail: 'boom' }))
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            await vi.advanceTimersByTimeAsync(600)
            expect(notChecked()).toBeNull()
            expect(invalidButton()).not.toBeNull()

            await editTag(w, 'high', 'hq')
            await vi.advanceTimersByTimeAsync(600)
            expect(api.validatePipelineGraph).toHaveBeenCalledTimes(2)
            expect(notChecked()?.getAttribute('title')).toBe(
                'Your changes could not be checked: boom'
            )
            expect(invalidButton()).not.toBeNull()

            invalidButton()!.click()
            await vi.advanceTimersByTimeAsync(0)
            const dialog = problemsDialog()!
            const title = document.getElementById(dialog.getAttribute('aria-labelledby')!)
            expect(title?.textContent?.trim()).toBe('1 problem in the unsaved changes')
            expect(staleNote()).toContain('your changes could not be checked: boom')
            expect(dialog.textContent).toContain('a draft problem')
        })

        it('says the earlier changes’ problems are shown while the later changes’ check runs', async () => {
            vi.mocked(api.validatePipelineGraph).mockResolvedValueOnce(nodeProblem(9))
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            await vi.advanceTimersByTimeAsync(600)
            expect(invalidButton()).not.toBeNull()

            let answer: (v: PipelineValidation) => void = () => {}
            vi.mocked(api.validatePipelineGraph).mockImplementationOnce(
                () => new Promise((resolve) => (answer = resolve))
            )
            await editTag(w, 'high', 'hq')
            await vi.advanceTimersByTimeAsync(600)
            expect(api.validatePipelineGraph).toHaveBeenCalledTimes(2)

            invalidButton()!.click()
            await vi.advanceTimersByTimeAsync(0)
            expect(staleNote()?.trim()).toBe(
                'These are the problems of your earlier changes; your changes are not checked yet.'
            )

            answer(nodeProblem(9))
            await vi.advanceTimersByTimeAsync(0)
            expect(problemsDialog()).not.toBeNull()
            expect(staleNote()).toBeUndefined()
        })

        it('drops Not checked when a later check succeeds', async () => {
            vi.mocked(api.validatePipelineGraph).mockRejectedValueOnce(
                problem(500, { detail: 'boom' })
            )
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            await vi.advanceTimersByTimeAsync(600)
            expect(notChecked()).not.toBeNull()

            await editTag(w, 'high', 'hq')
            await vi.advanceTimersByTimeAsync(600)
            expect(api.validatePipelineGraph).toHaveBeenCalledTimes(2)
            expect(notChecked()).toBeNull()
            expect(w.find('[data-test="unsaved"]').exists()).toBe(true)
        })

        it('checks again a graph whose check failed when an edit is undone within 600 ms', async () => {
            vi.mocked(api.validatePipelineGraph).mockRejectedValueOnce(
                problem(500, { detail: 'boom' })
            )
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            await vi.advanceTimersByTimeAsync(600)
            expect(notChecked()).not.toBeNull()

            // away and back before the delay: the graph to check is the failed one
            await addProperty(w)
            await w.find('[data-test="node-delete"]').trigger('click')
            await flushPromises()
            await vi.advanceTimersByTimeAsync(600)
            expect(api.validatePipelineGraph).toHaveBeenCalledTimes(2)
            expect(notChecked()).toBeNull()
        })

        it('drops Not checked after a save', async () => {
            vi.mocked(api.validatePipelineGraph).mockRejectedValue(problem(500, { detail: 'boom' }))
            vi.mocked(api.updatePipeline).mockImplementation(async (_id, input) =>
                pipeline({ ...input, graph: input.graph!, valid: true, problems: [] })
            )
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            await vi.advanceTimersByTimeAsync(600)
            expect(notChecked()).not.toBeNull()

            await w.find('[data-test="pipeline-save"]').trigger('click')
            await vi.advanceTimersByTimeAsync(0)
            expect(notChecked()).toBeNull()
        })

        it('drops Not checked when the edits are undone', async () => {
            vi.mocked(api.validatePipelineGraph).mockRejectedValue(problem(500, { detail: 'boom' }))
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            await vi.advanceTimersByTimeAsync(600)
            expect(notChecked()).not.toBeNull()

            await w.find('[data-test="node-delete"]').trigger('click')
            await vi.advanceTimersByTimeAsync(0)
            expect(notChecked()).toBeNull()
        })

        it('checks again a graph whose check failed when an undone edit is redone', async () => {
            vi.mocked(api.validatePipelineGraph).mockRejectedValueOnce(
                problem(500, { detail: 'boom' })
            )
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await editTag(w, 'high', 'hq')
            await vi.advanceTimersByTimeAsync(600)
            expect(notChecked()).not.toBeNull()

            // undone: back to the saved graph, nothing left to check
            await editTag(w, 'high', 'high')
            await vi.advanceTimersByTimeAsync(0)
            expect(notChecked()).toBeNull()

            // redone: the failed graph again, so it is checked again
            await editTag(w, 'high', 'hq')
            await vi.advanceTimersByTimeAsync(600)
            expect(api.validatePipelineGraph).toHaveBeenCalledTimes(2)
            expect(notChecked()).toBeNull()
        })

        it('goes back to the saved status after a save', async () => {
            vi.mocked(api.validatePipelineGraph).mockResolvedValue(nodeProblem(9))
            vi.mocked(api.updatePipeline).mockImplementation(async (_id, input) =>
                pipeline({ ...input, graph: input.graph!, valid: true, problems: [] })
            )
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            await vi.advanceTimersByTimeAsync(600)
            expect(invalidButton()).not.toBeNull()

            await w.find('[data-test="pipeline-save"]').trigger('click')
            await vi.advanceTimersByTimeAsync(0)
            expect(w.find('[data-test="unsaved"]').exists()).toBe(false)
            expect(invalidButton()).toBeNull()
            await vi.advanceTimersByTimeAsync(5000)
            expect(api.validatePipelineGraph).toHaveBeenCalledOnce()
        })

        it('goes back to the saved status when the edits are undone', async () => {
            vi.mocked(api.validatePipelineGraph).mockResolvedValue(nodeProblem(9))
            const w = await mountEditor()
            vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
            await addProperty(w)
            await vi.advanceTimersByTimeAsync(600)
            expect(invalidButton()).not.toBeNull()

            await w.find('[data-test="node-delete"]').trigger('click')
            await vi.advanceTimersByTimeAsync(0)
            expect(w.find('[data-test="unsaved"]').exists()).toBe(false)
            expect(invalidButton()).toBeNull()
            await vi.advanceTimersByTimeAsync(5000)
            expect(api.validatePipelineGraph).toHaveBeenCalledOnce()
        })
    })
})
