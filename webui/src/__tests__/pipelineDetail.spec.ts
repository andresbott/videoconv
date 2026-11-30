import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { RouterView } from 'vue-router'
import Toast from 'primevue/toast'
import PipelineDetailView from '@/views/PipelineDetailView.vue'
import type { Graph, JobRun, Pipeline } from '@/lib/api/types'
import * as api from '@/lib/api/api'
import { mountWithApp } from './helpers'
import { nodeTypes, userExample } from './pipelineFixtures'

vi.mock('@/lib/api/api')

/** The user's example plus a number property with a default. */
function graph(): Graph {
    const g = userExample()
    g.nodes.push({
        id: 'n',
        type: 'property',
        position: { x: 0, y: 0 },
        settings: { name: 'count', type: 'number', default: 2 },
        inputs: {}
    })
    return g
}

function pipeline(over: Partial<Pipeline> = {}): Pipeline {
    return {
        id: 'p1',
        name: 'Example',
        description: 'Four outputs',
        graph: graph(),
        valid: true,
        problems: [],
        createdAt: '2026-11-30T10:00:00Z',
        updatedAt: '2026-11-30T10:00:00Z',
        ...over
    }
}

const done: JobRun = {
    id: 'r1',
    job: 'pipeline',
    pipelineId: 'p1',
    status: 'complete',
    queuedAt: '2026-11-30T10:00:00Z',
    startedAt: '2026-11-30T10:00:01Z',
    endedAt: '2026-11-30T10:00:02Z'
}

const Host = defineComponent({ render: () => [h(RouterView), h(Toast)] })

function mountDetail() {
    return mountWithApp(
        Host,
        {},
        { views: { pipeline: PipelineDetailView }, path: '/pipelines/p1' }
    )
}

describe('Pipeline page', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        vi.mocked(api.listNodeTypes).mockResolvedValue(nodeTypes)
        vi.mocked(api.getPipeline).mockResolvedValue(pipeline())
        vi.mocked(api.listPipelines).mockResolvedValue([])
        vi.mocked(api.listPipelineRuns).mockResolvedValue([done])
    })

    it('shows the pipeline and a field per property, filled with its default', async () => {
        const w = await mountDetail()
        expect(w.find('[data-test="pipeline-title"]').text()).toContain('Example')
        expect(w.text()).toContain('Four outputs')
        const folder = w.find('[data-test="prop-in"]')
        expect((folder.element as HTMLInputElement).value).toBe('')
        expect(folder.attributes('placeholder')).toBe('/path')
        expect((w.find('[data-test="prop-count"] input').element as HTMLInputElement).value).toBe(
            '2'
        )
    })

    it('runs the pipeline with the form’s values', async () => {
        vi.mocked(api.runPipeline).mockResolvedValue({
            run: { ...done, status: 'waiting' },
            reused: false
        })
        const w = await mountDetail()
        await w.find('[data-test="prop-in"]').setValue('/videos')
        await w.find('[data-test="run-form"]').trigger('submit')
        await flushPromises()
        expect(api.runPipeline).toHaveBeenCalledWith('p1', { in: '/videos', count: 2 })
        expect(document.body.textContent).toContain('Run queued')
    })

    it('asks for a property that has no value and no default', async () => {
        const w = await mountDetail()
        await w.find('[data-test="run-form"]').trigger('submit')
        await flushPromises()
        expect(api.runPipeline).not.toHaveBeenCalled()
        expect(w.find('[data-test="prop-in-error"]').text()).toBe('A value is required')
    })

    it('says so when the pipeline is already running', async () => {
        vi.mocked(api.runPipeline).mockResolvedValue({ run: done, reused: true })
        const w = await mountDetail()
        await w.find('[data-test="prop-in"]').setValue('/videos')
        await w.find('[data-test="run-form"]').trigger('submit')
        await flushPromises()
        expect(document.body.textContent).toContain('Already running')
    })

    it('cannot run a pipeline with problems', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(
            pipeline({ valid: false, problems: [{ pointer: '/graph', detail: 'no sink' }] })
        )
        const w = await mountDetail()
        expect(w.find('[data-test="invalid-note"]').text()).toContain('1 problem')
        expect(w.find('[data-test="run-pipeline"]').attributes('disabled')).toBeDefined()
    })

    it('lists the pipeline’s runs and opens a run’s log', async () => {
        vi.mocked(api.getJobRunLog).mockResolvedValue('wrote /out/a.high.mp4\n')
        const w = await mountDetail()
        expect(api.listPipelineRuns).toHaveBeenCalledWith('p1', expect.anything())
        const row = w.find('[data-test="run-r1"]')
        expect(row.exists()).toBe(true)
        await w.find('[data-test="log-r1"]').trigger('click')
        await flushPromises()
        expect(document.body.textContent).toContain('wrote /out/a.high.mp4')
    })

    it('opens the editor from Edit graph', async () => {
        const w = await mountDetail()
        await w.find('[data-test="edit-graph"]').trigger('click')
        await flushPromises()
        expect(w.vm.$router.currentRoute.value.name).toBe('pipeline-editor')
        expect(w.vm.$router.currentRoute.value.params.id).toBe('p1')
    })

    it('duplicates the pipeline and opens the copy', async () => {
        vi.mocked(api.createPipeline).mockResolvedValue(
            pipeline({ id: 'p2', name: 'Example (copy)' })
        )
        const w = await mountDetail()
        await w.find('[data-test="duplicate-pipeline"]').trigger('click')
        await flushPromises()
        expect(api.createPipeline).toHaveBeenCalledWith({
            name: 'Example (copy)',
            description: 'Four outputs',
            graph: graph()
        })
        expect(w.vm.$router.currentRoute.value.params.id).toBe('p2')
    })

    it('says when the pipeline does not exist', async () => {
        vi.mocked(api.getPipeline).mockRejectedValue(
            Object.assign(new Error('404'), { response: { status: 404, data: { status: 404 } } })
        )
        const w = await mountDetail()
        expect(w.text()).toContain('This pipeline does not exist.')
    })
})
