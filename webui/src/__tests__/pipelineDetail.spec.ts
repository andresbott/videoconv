import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { RouterView } from 'vue-router'
import MultiSelect from 'primevue/multiselect'
import Toast from 'primevue/toast'
import { useQueryClient, type QueryClient } from '@tanstack/vue-query'
import { queryKeys } from '@/composables/useApi'
import PipelineDetailView from '@/views/PipelineDetailView.vue'
import type { Graph, JobRun, Pipeline } from '@/lib/api/types'
import * as api from '@/lib/api/api'
import { mountWithApp, problem } from './helpers'
import { nodeTypes, previewFixture, userExample } from './pipelineFixtures'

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

/**
 * Makes the mocked server store saved defaults, so the refetch after a save
 * returns them (the form shows what the server holds once a save settled).
 */
function storeDefaults() {
    let stored = pipeline()
    vi.mocked(api.getPipeline).mockImplementation(async () => stored)
    vi.mocked(api.setPipelineDefaults).mockImplementation(async (_id, props) => {
        const g = structuredClone(stored.graph)
        for (const n of g.nodes) {
            const name = n.settings.name as string
            if (n.type === 'property' && name in props)
                n.settings = { ...n.settings, default: props[name] ?? undefined }
        }
        stored = { ...stored, graph: g }
    })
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

function mountDetail(path = '/pipelines/p1') {
    return mountWithApp(Host, {}, { views: { pipeline: PipelineDetailView }, path })
}

/** The tab PrimeVue marks as selected. */
function activeTab(w: Awaited<ReturnType<typeof mountDetail>>) {
    return w.find('[role="tab"][aria-selected="true"]').attributes('data-test')
}

describe('Pipeline page', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        vi.mocked(api.listNodeTypes).mockResolvedValue(nodeTypes)
        vi.mocked(api.getPipeline).mockResolvedValue(pipeline())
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

    it('does not show the node count and updated line under the name', async () => {
        const w = await mountDetail()
        expect(w.find('.page-meta').exists()).toBe(false)
        expect(w.text()).not.toMatch(/\d+ nodes/)
        expect(w.text()).not.toContain('updated')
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

    it('fills a folder property from the folder picker and saves it at once', async () => {
        vi.mocked(api.listDirectories).mockImplementation(async (path) =>
            path === '/data'
                ? { path: '/data', parent: '', entries: [] }
                : { path: '', parent: '', entries: [{ name: '/data', path: '/data' }] }
        )
        storeDefaults()
        const w = await mountDetail()
        expect(w.find('[data-test="prop-count-browse"]').exists()).toBe(false)
        await w.find('[data-test="prop-in-browse"]').trigger('click')
        await flushPromises()
        expect(api.listDirectories).toHaveBeenCalledWith('', false)
        document.body.querySelector<HTMLElement>('[data-test="folder-entry"]')!.click()
        await flushPromises()
        document.body.querySelector<HTMLElement>('[data-test="folder-select"]')!.click()
        await flushPromises()
        expect((w.find('[data-test="prop-in"]').element as HTMLInputElement).value).toBe('/data')
        expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { in: '/data' })
    })

    it('opens the folder picker at the folder already typed', async () => {
        vi.mocked(api.listDirectories).mockResolvedValue({
            path: '/videos',
            parent: '',
            entries: []
        })
        const w = await mountDetail()
        await w.find('[data-test="prop-in"]').setValue('/videos')
        await w.find('[data-test="prop-in-browse"]').trigger('click')
        await flushPromises()
        expect(api.listDirectories).toHaveBeenCalledWith('/videos', false)
    })

    it('opens on the Run tab', async () => {
        const w = await mountDetail()
        expect(activeTab(w)).toBe('tab-run')
        expect(w.find('[data-test="run-form"]').isVisible()).toBe(true)
    })

    it('opens the Runs tab from ?tab=runs', async () => {
        const w = await mountDetail('/pipelines/p1?tab=runs')
        expect(activeTab(w)).toBe('tab-runs')
        expect(w.find('[data-test="run-r1"]').isVisible()).toBe(true)
    })

    it('falls back to the Run tab on an unknown ?tab=', async () => {
        const w = await mountDetail('/pipelines/p1?tab=nope')
        expect(activeTab(w)).toBe('tab-run')
    })

    it('keeps the chosen tab in the URL', async () => {
        const w = await mountDetail()
        await w.find('[data-test="tab-runs"]').trigger('click')
        await flushPromises()
        expect(w.vm.$router.currentRoute.value.query.tab).toBe('runs')
        expect(activeTab(w)).toBe('tab-runs')
    })

    it('keeps the form’s values across tab switches', async () => {
        // The save never settles, so the server still holds the old default and
        // no refetch brings the typed value: only the kept form state can show it.
        vi.mocked(api.setPipelineDefaults).mockReturnValue(new Promise(() => {}))
        const w = await mountDetail()
        await w.find('[data-test="prop-in"]').setValue('/videos')
        await w.find('[data-test="tab-runs"]').trigger('click')
        await flushPromises()
        await w.find('[data-test="tab-run"]').trigger('click')
        await flushPromises()
        expect((w.find('[data-test="prop-in"]').element as HTMLInputElement).value).toBe('/videos')
    })

    it('switches to the Runs tab once the run is queued', async () => {
        vi.mocked(api.runPipeline).mockResolvedValue({
            run: { ...done, status: 'waiting' },
            reused: false
        })
        const w = await mountDetail()
        await w.find('[data-test="prop-in"]').setValue('/videos')
        await w.find('[data-test="run-form"]').trigger('submit')
        await flushPromises()
        expect(w.vm.$router.currentRoute.value.query.tab).toBe('runs')
        expect(activeTab(w)).toBe('tab-runs')
    })

    it('leaves the page the user went to alone when the run is queued after they left', async () => {
        let queued: (v: Awaited<ReturnType<typeof api.runPipeline>>) => void = () => {}
        vi.mocked(api.runPipeline).mockReturnValue(new Promise((resolve) => (queued = resolve)))
        const w = await mountDetail()
        await w.find('[data-test="prop-in"]').setValue('/videos')
        await w.find('[data-test="run-form"]').trigger('submit')
        await flushPromises()
        await w.vm.$router.push({ name: 'home' })
        await flushPromises()
        queued({ run: { ...done, status: 'waiting' }, reused: false })
        await flushPromises()
        const current = w.vm.$router.currentRoute.value
        expect(current.name).toBe('home')
        expect(current.query).toEqual({})
    })

    it('leaves a new page of the same pipeline on the Run tab when the old one’s run is queued', async () => {
        let queued: (v: Awaited<ReturnType<typeof api.runPipeline>>) => void = () => {}
        vi.mocked(api.runPipeline).mockReturnValue(new Promise((resolve) => (queued = resolve)))
        const w = await mountDetail()
        await w.find('[data-test="prop-in"]').setValue('/videos')
        await w.find('[data-test="run-form"]').trigger('submit')
        await flushPromises()
        await w.vm.$router.push({ name: 'home' })
        await flushPromises()
        await w.vm.$router.push('/pipelines/p1')
        await flushPromises()
        queued({ run: { ...done, status: 'waiting' }, reused: false })
        await flushPromises()
        expect(w.vm.$router.currentRoute.value.query).toEqual({})
        expect(activeTab(w)).toBe('tab-run')
    })

    it('stays on the Run tab when the run fails to start', async () => {
        vi.mocked(api.runPipeline).mockRejectedValue(new Error('boom'))
        const w = await mountDetail()
        await w.find('[data-test="prop-in"]').setValue('/videos')
        await w.find('[data-test="run-form"]').trigger('submit')
        await flushPromises()
        expect(activeTab(w)).toBe('tab-run')
    })

    it('asks for a property that has no value and no default', async () => {
        const w = await mountDetail()
        await w.find('[data-test="run-form"]').trigger('submit')
        await flushPromises()
        expect(api.runPipeline).not.toHaveBeenCalled()
        expect(w.find('[data-test="prop-in-error"]').text()).toBe('A value is required')
    })

    it('shows the server’s property errors under their fields', async () => {
        storeDefaults()
        vi.mocked(api.runPipeline).mockRejectedValue(
            problem(422, {
                detail: 'invalid pipeline: properties/in: must be a path value',
                errors: [{ pointer: '/properties/in', detail: 'must be a path value' }]
            })
        )
        const w = await mountDetail()
        await w.find('[data-test="prop-in"]').setValue('/videos')
        await w.find('[data-test="run-form"]').trigger('submit')
        await flushPromises()
        // the refetches after the save and the run do not clear the error
        expect(vi.mocked(api.getPipeline).mock.calls.length).toBeGreaterThan(1)
        expect(w.find('[data-test="prop-in-error"]').text()).toBe('must be a path value')
        expect(w.find('[data-test="prop-count-error"]').exists()).toBe(false)
        expect(document.body.textContent).toContain('Some properties need a valid value')
        expect(document.body.textContent).not.toContain('invalid pipeline:')
        expect(activeTab(w)).toBe('tab-run')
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
        expect(w.find('[data-test="preview-pipeline"]').attributes('disabled')).toBeDefined()
    })

    describe('Preview', () => {
        const previewRun: JobRun = { ...done, id: 'v1', job: 'pipeline-preview' }

        beforeEach(() => {
            vi.mocked(api.getPipelinePreview).mockResolvedValue(previewFixture())
        })

        it('sits between Run and Schedule, as a button that does not submit the form', async () => {
            const w = await mountDetail()
            const preview = w.find('[data-test="preview-pipeline"]')
            expect(preview.attributes('type')).toBe('button')
            expect(preview.text()).toBe('Preview')
            expect(preview.find('.pi-eye').exists()).toBe(true)
        })

        it('previews with the form’s values and switches to the Runs tab', async () => {
            vi.mocked(api.previewPipeline).mockResolvedValue({
                run: { ...previewRun, status: 'waiting' },
                reused: false
            })
            const w = await mountDetail()
            await w.find('[data-test="prop-in"]').setValue('/videos')
            await w.find('[data-test="preview-pipeline"]').trigger('click')
            await flushPromises()
            expect(api.previewPipeline).toHaveBeenCalledWith('p1', { in: '/videos', count: 2 })
            expect(api.runPipeline).not.toHaveBeenCalled()
            // what was typed is saved without waiting for the debounce
            expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { in: '/videos' })
            expect(document.body.textContent).toContain('Preview queued')
            expect(w.vm.$router.currentRoute.value.query.tab).toBe('runs')
            expect(activeTab(w)).toBe('tab-runs')
            // no dialog pops up
            expect(document.body.querySelector('[role="dialog"]')).toBeNull()
            // the runs are refetched, so the preview shows up
            expect(vi.mocked(api.listPipelineRuns).mock.calls.length).toBeGreaterThan(1)
        })

        it('says so when a preview is already waiting or running', async () => {
            vi.mocked(api.previewPipeline).mockResolvedValue({
                run: { ...previewRun, status: 'running' },
                reused: true
            })
            const w = await mountDetail()
            await w.find('[data-test="prop-in"]').setValue('/videos')
            await w.find('[data-test="preview-pipeline"]').trigger('click')
            await flushPromises()
            expect(document.body.textContent).toContain('Preview already running')
            expect(document.body.textContent).toContain(
                'A preview of this pipeline is already waiting or running.'
            )
            expect(activeTab(w)).toBe('tab-runs')
        })

        it('leaves the page the user went to alone when the preview is queued after they left', async () => {
            let queued: (v: Awaited<ReturnType<typeof api.previewPipeline>>) => void = () => {}
            vi.mocked(api.previewPipeline).mockReturnValue(
                new Promise((resolve) => (queued = resolve))
            )
            const w = await mountDetail()
            await w.find('[data-test="prop-in"]').setValue('/videos')
            await w.find('[data-test="preview-pipeline"]').trigger('click')
            await flushPromises()
            await w.vm.$router.push({ name: 'home' })
            await flushPromises()
            queued({ run: previewRun, reused: false })
            await flushPromises()
            expect(w.vm.$router.currentRoute.value.query).toEqual({})
        })

        it('marks a preview run in the Runs tab and shows its result when opened', async () => {
            vi.mocked(api.listPipelineRuns).mockResolvedValue([previewRun, done])
            vi.mocked(api.getJobRunLog).mockResolvedValue('found /videos/a.mkv\n')
            const w = await mountDetail('/pipelines/p1?tab=runs')
            const tags = (id: string) =>
                w
                    .find(`[data-test="run-${id}"]`)
                    .element.closest('tr')!
                    .querySelectorAll('[data-test="run-preview-tag"]')
            expect(tags('v1')).toHaveLength(1)
            expect(tags('v1')[0].textContent).toBe('Preview')
            expect(tags('r1')).toHaveLength(0)

            await w.find('[data-test="log-v1"]').trigger('click')
            await flushPromises()
            expect(api.getPipelinePreview).toHaveBeenCalledWith('p1', 'v1', expect.anything())
            expect(document.body.querySelector('[data-test="preview-inputs"]')).not.toBeNull()
            expect(document.body.querySelector('[data-test="preview-tracks"]')).toBeNull()
            document.body.querySelector<HTMLElement>('[data-test="preview-input-0"]')!.click()
            await flushPromises()
            expect(document.body.querySelector('[data-test="preview-tracks"]')).not.toBeNull()
        })

        it('asks for a property that has no value and no default', async () => {
            const w = await mountDetail()
            await w.find('[data-test="preview-pipeline"]').trigger('click')
            await flushPromises()
            expect(api.previewPipeline).not.toHaveBeenCalled()
            expect(w.find('[data-test="prop-in-error"]').text()).toBe('A value is required')
        })

        it('shows the server’s property errors under their fields', async () => {
            storeDefaults()
            vi.mocked(api.previewPipeline).mockRejectedValue(
                problem(422, {
                    detail: 'invalid pipeline: properties/in: must be a path value',
                    errors: [{ pointer: '/properties/in', detail: 'must be a path value' }]
                })
            )
            const w = await mountDetail()
            await w.find('[data-test="prop-in"]').setValue('/videos')
            await w.find('[data-test="preview-pipeline"]').trigger('click')
            await flushPromises()
            expect(w.find('[data-test="prop-in-error"]').text()).toBe('must be a path value')
            expect(document.body.textContent).toContain('Some properties need a valid value')
            expect(activeTab(w)).toBe('tab-run')
        })

        it('says so when the preview cannot start', async () => {
            vi.mocked(api.previewPipeline).mockRejectedValue(
                problem(500, { detail: 'database is locked' })
            )
            const w = await mountDetail()
            await w.find('[data-test="prop-in"]').setValue('/videos')
            await w.find('[data-test="preview-pipeline"]').trigger('click')
            await flushPromises()
            expect(document.body.textContent).toContain('The preview could not be started')
            expect(document.body.textContent).toContain('database is locked')
            expect(activeTab(w)).toBe('tab-run')
        })
    })

    it('puts Schedule after Run and Preview, as a button that does not submit the form', async () => {
        vi.mocked(api.listPipelineSchedules).mockResolvedValue([])
        const w = await mountDetail()
        const buttons = w.find('.run-actions').findAll('button')
        expect(buttons.map((b) => b.attributes('data-test'))).toEqual([
            'run-pipeline',
            'preview-pipeline',
            'schedule-pipeline'
        ])
        const schedule = w.find('[data-test="schedule-pipeline"]')
        expect(schedule.attributes('type')).toBe('button')
        await schedule.trigger('click')
        await flushPromises()
        expect(api.runPipeline).not.toHaveBeenCalled()
        expect(api.listPipelineSchedules).toHaveBeenCalledWith('p1')
        expect(document.body.textContent).toContain('Schedules: Example')
        const warnings = Array.from(
            document.body.querySelectorAll('[data-test="schedule-warning"]')
        )
        expect(warnings.map((m) => m.textContent?.trim())).toEqual([
            'in has no saved value; scheduled runs will fail until it has one.'
        ])
    })

    it('schedules a pipeline with problems too', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(
            pipeline({ valid: false, problems: [{ pointer: '/graph', detail: 'no sink' }] })
        )
        const w = await mountDetail()
        expect(w.find('[data-test="schedule-pipeline"]').attributes('disabled')).toBeUndefined()
    })

    it('lists the pipeline’s runs and opens a run’s log', async () => {
        vi.mocked(api.getJobRunLog).mockResolvedValue('wrote /out/a.high.mp4\n')
        const w = await mountDetail()
        expect(api.listPipelineRuns).toHaveBeenCalledWith('p1', expect.anything())
        await w.find('[data-test="tab-runs"]').trigger('click')
        await flushPromises()
        const row = w.find('[data-test="run-r1"]')
        expect(row.isVisible()).toBe(true)
        await w.find('[data-test="log-r1"]').trigger('click')
        await flushPromises()
        expect(document.body.textContent).toContain('wrote /out/a.high.mp4')
    })

    it('shows the runs as hoverable rows, and a click on a row opens its log', async () => {
        vi.mocked(api.getJobRunLog).mockResolvedValue('wrote /out/a.high.mp4\n')
        const w = await mountDetail('/pipelines/p1?tab=runs')
        expect(w.find('.runs-table').classes()).toContain('p-datatable-hoverable')
        const row = w.find('[data-test="run-r1"]').element.closest('tr')!
        row.click()
        await flushPromises()
        expect(api.getJobRunLog).toHaveBeenCalledWith('r1')
        expect(document.body.textContent).toContain('wrote /out/a.high.mp4')
    })

    it('opens the editor from Edit graph', async () => {
        const w = await mountDetail()
        await w.find('[data-test="edit-graph"]').trigger('click')
        await flushPromises()
        expect(w.vm.$router.currentRoute.value.name).toBe('pipeline-editor')
        expect(w.vm.$router.currentRoute.value.params.id).toBe('p1')
    })

    it('has no Duplicate button (the pipelines list duplicates)', async () => {
        const w = await mountDetail()
        expect(w.find('[data-test="edit-graph"]').exists()).toBe(true)
        expect(w.find('[data-test="duplicate-pipeline"]').exists()).toBe(false)
        expect(w.text()).not.toContain('Duplicate')
    })

    it('says when the pipeline does not exist', async () => {
        vi.mocked(api.getPipeline).mockRejectedValue(
            Object.assign(new Error('404'), { response: { status: 404, data: { status: 404 } } })
        )
        const w = await mountDetail()
        expect(w.text()).toContain('This pipeline does not exist.')
    })

    describe('saves edited values as the defaults', () => {
        // Only timers are faked: the query client and flushPromises keep their own scheduling.
        beforeEach(() =>
            vi.useFakeTimers({
                toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval']
            })
        )
        afterEach(() => vi.useRealTimers())

        /** Lets the debounce pass and the save settle. */
        async function wait(ms: number) {
            await vi.advanceTimersByTimeAsync(ms)
            await flushPromises()
        }

        it('saves a typed value once, 600 ms after the last change', async () => {
            const w = await mountDetail()
            const input = w.find('[data-test="prop-in"]')
            await input.setValue('/vid')
            await wait(300)
            await input.setValue('/videos')
            await wait(599)
            expect(api.setPipelineDefaults).not.toHaveBeenCalled()
            await wait(1)
            expect(api.setPipelineDefaults).toHaveBeenCalledTimes(1)
            expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { in: '/videos' })
        })

        it('saves at once when the field loses focus', async () => {
            const w = await mountDetail()
            const input = w.find('[data-test="prop-in"]')
            await input.setValue('/videos')
            await input.trigger('blur')
            await flushPromises()
            expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { in: '/videos' })
            await wait(600)
            expect(api.setPipelineDefaults).toHaveBeenCalledTimes(1)
        })

        it('saves a toggle at once', async () => {
            vi.mocked(api.getPipeline).mockResolvedValue(
                pipeline({
                    graph: {
                        ...graph(),
                        nodes: [
                            ...graph().nodes,
                            {
                                id: 'b',
                                type: 'property',
                                position: { x: 0, y: 0 },
                                settings: { name: 'flag', type: 'bool' },
                                inputs: {}
                            }
                        ]
                    }
                })
            )
            const w = await mountDetail()
            await w.find('[data-test="prop-flag"] input').setValue(true)
            await flushPromises()
            expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { flag: true })
        })

        it('removes the default of a cleared field', async () => {
            const w = await mountDetail()
            const input = w.find('[data-test="prop-count"] input')
            await input.setValue('')
            await input.trigger('blur')
            await flushPromises()
            expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { count: null })
        })

        it('runs without waiting for the debounce, and saves what is pending', async () => {
            vi.mocked(api.runPipeline).mockResolvedValue({
                run: { ...done, status: 'waiting' },
                reused: false
            })
            const w = await mountDetail()
            await w.find('[data-test="prop-in"]').setValue('/videos')
            await w.find('[data-test="run-form"]').trigger('submit')
            await flushPromises()
            expect(api.runPipeline).toHaveBeenCalledWith('p1', { in: '/videos', count: 2 })
            expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { in: '/videos' })
            await wait(600)
            expect(api.setPipelineDefaults).toHaveBeenCalledTimes(1)
        })

        it('saves what is pending when the user leaves the page', async () => {
            const w = await mountDetail()
            await w.find('[data-test="prop-in"]').setValue('/videos')
            await w.vm.$router.push({ name: 'home' })
            await flushPromises()
            expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { in: '/videos' })
        })

        it('saves what is pending before showing the schedules', async () => {
            vi.mocked(api.setPipelineDefaults).mockResolvedValue(undefined)
            vi.mocked(api.listPipelineSchedules).mockResolvedValue([])
            const w = await mountDetail()
            await w.find('[data-test="prop-in"]').setValue('/videos')
            await w.find('[data-test="schedule-pipeline"]').trigger('click')
            await flushPromises()
            expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { in: '/videos' })
        })

        it('says so when a save fails', async () => {
            vi.mocked(api.setPipelineDefaults).mockRejectedValue(
                problem(422, { detail: 'invalid defaults' })
            )
            const w = await mountDetail()
            await w.find('[data-test="prop-in"]').setValue('/videos')
            await wait(600)
            expect(document.body.textContent).toContain('The default could not be saved')
        })

        it('keeps what the user types when the saved pipeline is refetched', async () => {
            const w = await mountDetail()
            const input = w.find('[data-test="prop-in"]')
            await input.setValue('/vid')
            const saved = pipeline()
            saved.graph.nodes[0].settings.default = '/vid'
            vi.mocked(api.getPipeline).mockResolvedValue(saved)
            await wait(600)
            expect(api.getPipeline).toHaveBeenCalledTimes(2)
            await input.setValue('/videos')
            await flushPromises()
            expect((input.element as HTMLInputElement).value).toBe('/videos')
        })

        it('keeps a saved value when the refetch after the save fails', async () => {
            vi.mocked(api.setPipelineDefaults).mockResolvedValue(undefined)
            vi.mocked(api.runPipeline).mockResolvedValue({
                run: { ...done, status: 'waiting' },
                reused: false
            })
            const w = await mountDetail()
            await w.find('[data-test="prop-in"]').setValue('/videos')
            const input = w.find('[data-test="prop-count"] input')
            await input.setValue('5')
            vi.mocked(api.getPipeline).mockRejectedValue(problem(500))
            await input.trigger('blur')
            await wait(600)
            expect(api.setPipelineDefaults).toHaveBeenCalledTimes(1)
            expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { in: '/videos', count: 5 })
            expect(api.getPipeline).toHaveBeenCalledTimes(2)
            expect((input.element as HTMLInputElement).value).toBe('5')
            await w.find('[data-test="run-form"]').trigger('submit')
            await flushPromises()
            expect(api.runPipeline).toHaveBeenCalledWith('p1', { in: '/videos', count: 5 })
        })

        it('keeps the form and says so when the pipeline is gone on a refetch', async () => {
            vi.mocked(api.setPipelineDefaults).mockResolvedValue(undefined)
            const w = await mountDetail()
            expect(w.find('[data-test="refresh-error"]').exists()).toBe(false)
            const input = w.find('[data-test="prop-in"]')
            await input.setValue('/videos')
            vi.mocked(api.getPipeline).mockRejectedValue(problem(404))
            await wait(600)
            expect(api.getPipeline).toHaveBeenCalledTimes(2)
            expect(w.find('[data-test="refresh-error"]').text()).toBe(
                'This pipeline no longer exists.'
            )
            expect(w.find('[data-test="run-form"]').exists()).toBe(true)
            expect((input.element as HTMLInputElement).value).toBe('/videos')
        })

        it('stops polling a deleted pipeline and blocks Run and the autosave', async () => {
            const w = await mountDetail()
            vi.mocked(api.getPipeline).mockRejectedValue(problem(404))
            vi.mocked(api.listPipelineRuns).mockRejectedValue(problem(404))
            await wait(15000)
            expect(api.getPipeline).toHaveBeenCalledTimes(2)
            const runsCalls = vi.mocked(api.listPipelineRuns).mock.calls.length
            expect(w.find('[data-test="refresh-error"]').text()).toBe(
                'This pipeline no longer exists.'
            )
            await wait(60000)
            expect(api.getPipeline).toHaveBeenCalledTimes(2)
            // The runs answer 404 too: not retried, no longer polled, and no
            // runs error on top of the pipeline's notice.
            expect(api.listPipelineRuns).toHaveBeenCalledTimes(runsCalls)
            await w.find('[data-test="tab-runs"]').trigger('click')
            await flushPromises()
            expect(w.find('[data-test="runs-refresh-error"]').exists()).toBe(false)
            await w.find('[data-test="tab-run"]').trigger('click')
            await flushPromises()
            expect(w.find('[data-test="run-pipeline"]').attributes('disabled')).toBeDefined()
            expect(w.find('[data-test="schedule-pipeline"]').attributes('disabled')).toBeDefined()
            expect(w.find('[data-test="preview-pipeline"]').attributes('disabled')).toBeDefined()
            await w.find('[data-test="prop-in"]').setValue('/videos')
            await wait(600)
            expect(api.setPipelineDefaults).not.toHaveBeenCalled()
            expect(w.find('[data-test="prop-count"]').exists()).toBe(true)
        })

        it('keeps the open run dialog on its last snapshot, with a notice, once the pipeline is deleted', async () => {
            const preview: JobRun = {
                ...done,
                id: 'v1',
                job: 'pipeline-preview',
                status: 'running',
                endedAt: undefined
            }
            vi.mocked(api.listPipelineRuns).mockResolvedValue([preview])
            const w = await mountDetail('/pipelines/p1?tab=runs')
            await w.find('[data-test="log-v1"]').trigger('click')
            await flushPromises()
            const $ = (sel: string) => document.body.querySelector<HTMLElement>(sel)
            expect($('[data-test="preview-waiting"]')?.textContent).toContain('Preparing preview…')
            expect($('[data-test="run-notice"]')).toBeNull()

            vi.mocked(api.getPipeline).mockRejectedValue(problem(404))
            vi.mocked(api.listPipelineRuns).mockRejectedValue(problem(404))
            await wait(15000)
            expect(w.find('[data-test="refresh-error"]').text()).toBe(
                'This pipeline no longer exists.'
            )
            expect($('[role="dialog"] [data-test="run-notice"]')?.textContent?.trim()).toBe(
                'This pipeline no longer exists.'
            )
            // The snapshot stays below the notice.
            expect($('[data-test="run-log-meta"] .p-tag')?.textContent?.trim()).toBe('running')
            expect($('[data-test="preview-waiting"]')?.textContent).toContain('Preparing preview…')
        })

        describe('drops a change pending when the pipeline turns out deleted', () => {
            /** Types a value, then the poll that lands before its save answers 404. */
            async function typeThenDeleted() {
                const w = await mountDetail()
                vi.mocked(api.getPipeline).mockRejectedValue(problem(404))
                await wait(14800)
                await w.find('[data-test="prop-in"]').setValue('/videos')
                await wait(300)
                expect(api.getPipeline).toHaveBeenCalledTimes(2)
                expect(w.find('[data-test="refresh-error"]').text()).toBe(
                    'This pipeline no longer exists.'
                )
                return w
            }

            it('when the debounce ends', async () => {
                await typeThenDeleted()
                await wait(600)
                expect(api.setPipelineDefaults).not.toHaveBeenCalled()
                expect(document.body.textContent).not.toContain('The default could not be saved')
            })

            it('when the user leaves the page', async () => {
                const w = await typeThenDeleted()
                await w.vm.$router.push({ name: 'home' })
                await flushPromises()
                expect(api.setPipelineDefaults).not.toHaveBeenCalled()
                expect(document.body.textContent).not.toContain('The default could not be saved')
            })

            it('when the page unmounts', async () => {
                const w = await typeThenDeleted()
                w.unmount()
                await flushPromises()
                expect(api.setPipelineDefaults).not.toHaveBeenCalled()
            })

            it('when the page is unloaded', async () => {
                vi.mocked(api.setPipelineDefaultsKeepalive).mockResolvedValue(undefined)
                await typeThenDeleted()
                window.dispatchEvent(new Event('pagehide'))
                await flushPromises()
                expect(api.setPipelineDefaultsKeepalive).not.toHaveBeenCalled()
                expect(api.setPipelineDefaults).not.toHaveBeenCalled()
            })
        })

        it('says why a poll failed, and clears it on the next successful one', async () => {
            const w = await mountDetail()
            // The poll fails, and so does its one retry a second later.
            vi.mocked(api.getPipeline)
                .mockRejectedValueOnce(problem(500, { detail: 'database is locked' }))
                .mockRejectedValueOnce(problem(500, { detail: 'database is locked' }))
            await wait(15000)
            expect(w.find('[data-test="refresh-error"]').exists()).toBe(false)
            await wait(1000)
            expect(api.getPipeline).toHaveBeenCalledTimes(3)
            expect(w.find('[data-test="refresh-error"]').text()).toBe(
                'Could not refresh this pipeline: database is locked'
            )
            expect(w.find('[data-test="prop-count"]').exists()).toBe(true)
            await wait(15000)
            expect(api.getPipeline).toHaveBeenCalledTimes(4)
            expect(w.find('[data-test="refresh-error"]').exists()).toBe(false)
        })

        it('shows the saved default after a reload', async () => {
            let stored = pipeline()
            vi.mocked(api.getPipeline).mockImplementation(async () => stored)
            vi.mocked(api.setPipelineDefaults).mockImplementation(async (_id, props) => {
                stored = pipeline()
                const node = stored.graph.nodes.find((n) => n.settings.name === 'in')!
                node.settings.default = props.in
            })
            const first = await mountDetail()
            await first.find('[data-test="prop-in"]').setValue('/videos')
            await wait(600)
            first.unmount()

            const again = await mountDetail()
            expect((again.find('[data-test="prop-in"]').element as HTMLInputElement).value).toBe(
                '/videos'
            )
        })

        describe('when the page is unloaded', () => {
            // An unloading page drops axios requests: the pending batch goes out
            // through fetch with keepalive, which the browser finishes anyway.
            let fetchMock: ReturnType<typeof vi.fn>
            beforeEach(async () => {
                const actual = await vi.importActual<typeof api>('@/lib/api/api')
                vi.mocked(api.setPipelineDefaultsKeepalive).mockImplementation(
                    actual.setPipelineDefaultsKeepalive
                )
                fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 204 }))
                vi.stubGlobal('fetch', fetchMock)
            })
            afterEach(() => vi.unstubAllGlobals())

            it('sends what is pending with a keepalive fetch', async () => {
                const w = await mountDetail()
                await w.find('[data-test="prop-in"]').setValue('/videos')
                await wait(300)
                window.dispatchEvent(new Event('pagehide'))
                await flushPromises()
                expect(fetchMock).toHaveBeenCalledTimes(1)
                expect(fetchMock).toHaveBeenCalledWith(
                    '/api/v0/pipelines/p1/defaults',
                    expect.objectContaining({
                        method: 'PATCH',
                        keepalive: true,
                        body: JSON.stringify({ properties: { in: '/videos' } })
                    })
                )
                await wait(600)
                expect(api.setPipelineDefaults).not.toHaveBeenCalled()
                expect(fetchMock).toHaveBeenCalledTimes(1)
            })

            it('writes a default sent on unload into the cached pipeline, which a failed refetch keeps', async () => {
                const w = await mountDetail()
                const input = w.find('[data-test="prop-in"]')
                await input.setValue('/videos')
                vi.mocked(api.getPipeline).mockRejectedValue(problem(500))
                window.dispatchEvent(new Event('pagehide'))
                await flushPromises()
                expect(fetchMock).toHaveBeenCalledTimes(1)
                expect(api.getPipeline).toHaveBeenCalledTimes(2)
                const qc: QueryClient = w.vm.$.appContext.app.runWithContext(() => useQueryClient())
                const cached = qc.getQueryData<Pipeline>(queryKeys.pipeline('p1'))
                const node = cached?.graph.nodes.find((n) => n.settings.name === 'in')
                expect(node?.settings.default).toBe('/videos')
                expect((input.element as HTMLInputElement).value).toBe('/videos')
            })

            it('sends nothing when nothing is pending, as leaving the page saved it already', async () => {
                const w = await mountDetail()
                window.dispatchEvent(new Event('pagehide'))
                await w.find('[data-test="prop-in"]').setValue('/videos')
                await w.vm.$router.push({ name: 'home' })
                await flushPromises()
                window.dispatchEvent(new Event('pagehide'))
                await flushPromises()
                expect(fetchMock).not.toHaveBeenCalled()
                expect(api.setPipelineDefaults).toHaveBeenCalledTimes(1)
            })
        })

        describe('follows defaults changed elsewhere', () => {
            /**
             * A server holding the defaults of `in` and `count`. The pipeline is
             * running, so the page polls it every second.
             */
            function server() {
                const stored: Record<string, unknown> = { in: undefined, count: 2 }
                vi.mocked(api.getPipeline).mockImplementation(async () => {
                    const g = graph()
                    for (const n of g.nodes) {
                        const name = n.settings.name as string | undefined
                        if (n.type === 'property' && name && name in stored)
                            n.settings = { ...n.settings, default: stored[name] }
                    }
                    return pipeline({ graph: g, lastRun: { id: 'r2', status: 'running' } })
                })
                vi.mocked(api.setPipelineDefaults).mockImplementation(async (_id, props) => {
                    Object.assign(stored, props)
                })
                return stored
            }

            const field = (w: Awaited<ReturnType<typeof mountDetail>>) =>
                w.find('[data-test="prop-in"]').element as HTMLInputElement

            it('shows a refetched default in a field the user did not touch', async () => {
                const stored = server()
                const w = await mountDetail()
                stored.in = '/elsewhere'
                await wait(1000)
                expect(field(w).value).toBe('/elsewhere')
            })

            it('keeps what the user is typing when a refetch comes before the save', async () => {
                const stored = server()
                const w = await mountDetail()
                await wait(500)
                await w.find('[data-test="prop-in"]').setValue('/vid')
                stored.in = '/elsewhere'
                await wait(500)
                expect(api.setPipelineDefaults).not.toHaveBeenCalled()
                expect(field(w).value).toBe('/vid')
                await wait(100)
                expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { in: '/vid' })
                expect(field(w).value).toBe('/vid')
            })

            it('keeps the value being saved when a refetch comes while the save is sent', async () => {
                vi.mocked(api.runPipeline).mockResolvedValue({
                    run: { ...done, status: 'waiting' },
                    reused: false
                })
                const stored = server()
                let saved: () => void = () => {}
                vi.mocked(api.setPipelineDefaults).mockImplementation(
                    (_id, props) =>
                        new Promise<void>((resolve) => {
                            saved = () => {
                                Object.assign(stored, props)
                                resolve()
                            }
                        })
                )
                const w = await mountDetail()
                const input = w.find('[data-test="prop-in"]')
                await input.setValue('/vid')
                await input.trigger('blur')
                await flushPromises()
                expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { in: '/vid' })
                stored.in = '/elsewhere'
                await wait(1000)
                expect(field(w).value).toBe('/vid')

                saved()
                await flushPromises()
                expect(field(w).value).toBe('/vid')
                await w.find('[data-test="run-form"]').trigger('submit')
                await flushPromises()
                expect(api.runPipeline).toHaveBeenCalledWith('p1', { in: '/vid', count: 2 })
            })

            it('keeps what the user is typing across an idle refetch', async () => {
                const stored = server()
                vi.mocked(api.getPipeline).mockImplementation(async () => {
                    const g = graph()
                    g.nodes[0].settings = { ...g.nodes[0].settings, default: stored.in }
                    return pipeline({ graph: g })
                })
                const w = await mountDetail()
                await wait(14700)
                await w.find('[data-test="prop-in"]').setValue('/vid')
                stored.in = '/elsewhere'
                await wait(300)
                expect(api.getPipeline).toHaveBeenCalledTimes(2)
                expect(field(w).value).toBe('/vid')
                await wait(300)
                expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { in: '/vid' })
                expect(field(w).value).toBe('/vid')
            })

            it('shows the stored default again when a save fails', async () => {
                vi.mocked(api.getPipeline).mockResolvedValue(pipeline())
                const w = await mountDetail()
                // Stored elsewhere meanwhile: only a refetch after the failure shows it.
                const g = graph()
                g.nodes[0].settings = { ...g.nodes[0].settings, default: '/stored' }
                vi.mocked(api.getPipeline).mockResolvedValue(pipeline({ graph: g }))
                vi.mocked(api.setPipelineDefaults).mockRejectedValue(
                    problem(422, { detail: 'invalid defaults' })
                )
                await w.find('[data-test="prop-in"]').setValue('/videos')
                await wait(600)
                expect(field(w).value).toBe('/stored')
                expect(document.body.textContent).toContain('The default could not be saved')
                expect(document.body.textContent).toContain('The change was not saved.')
            })
        })
    })
})

describe('Pipeline page → a list property', () => {
    // The options of `exts` the server holds.
    let options: string[] = []

    // Only timers are faked: the query client and flushPromises keep their own scheduling.
    beforeEach(() => {
        options = ['mkv', 'mp4', 'avi']
        vi.resetAllMocks()
        document.body.innerHTML = ''
        vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval'] })
        vi.mocked(api.listNodeTypes).mockResolvedValue(nodeTypes)
        vi.mocked(api.listPipelineRuns).mockResolvedValue([done])
        server()
    })
    afterEach(() => vi.useRealTimers())

    async function wait(ms: number) {
        await vi.advanceTimersByTimeAsync(ms)
        await flushPromises()
    }

    /**
     * A server holding the defaults of `in`, `count` and the list property
     * `exts` (options mkv, mp4, avi). Every answer is a new pipeline, so equal
     * defaults come back as new arrays. The pipeline is running, so the page
     * polls it every second.
     */
    function server() {
        const stored: Record<string, unknown> = { in: '/videos', count: 2, exts: ['mkv'] }
        vi.mocked(api.getPipeline).mockImplementation(async () => {
            const g = graph()
            g.nodes.push({
                id: 'x',
                type: 'property',
                position: { x: 0, y: 0 },
                settings: { name: 'exts', type: 'list', options: [...options] },
                inputs: {}
            })
            for (const n of g.nodes) {
                const name = n.settings.name as string
                if (n.type === 'property' && name in stored)
                    n.settings = { ...n.settings, default: structuredClone(stored[name]) }
            }
            return pipeline({ graph: g, lastRun: { id: 'r2', status: 'running' } })
        })
        vi.mocked(api.setPipelineDefaults).mockImplementation(async (_id, props) => {
            for (const [k, v] of Object.entries(props)) stored[k] = v ?? undefined
        })
        return stored
    }

    const picker = (w: Awaited<ReturnType<typeof mountDetail>>) =>
        w.findAllComponents(MultiSelect).find((c) => c.props('inputId') === 'prop-exts')!

    const error = (w: Awaited<ReturnType<typeof mountDetail>>) =>
        w.find('[data-test="prop-exts-error"]')

    it('is a multi-select of its options with the stored default picked', async () => {
        const w = await mountDetail()
        const ms = picker(w)
        expect(ms.props('options')).toEqual(['mkv', 'mp4', 'avi'])
        expect(ms.props('modelValue')).toEqual(['mkv'])
        expect(ms.props('display')).toBe('chip')
        expect(ms.attributes('data-test')).toBe('prop-exts')
        expect(w.find('label[for="prop-exts"]').text()).toContain('List')
    })

    it('saves a pick in option order, 600 ms after the last change', async () => {
        const w = await mountDetail()
        picker(w).vm.$emit('update:modelValue', ['avi', 'mkv'])
        await wait(599)
        expect(api.setPipelineDefaults).not.toHaveBeenCalled()
        await wait(1)
        expect(api.setPipelineDefaults).toHaveBeenCalledTimes(1)
        expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { exts: ['mkv', 'avi'] })
    })

    it('saves the pick at once when the dropdown closes', async () => {
        const w = await mountDetail()
        picker(w).vm.$emit('update:modelValue', ['mp4'])
        picker(w).vm.$emit('hide')
        await flushPromises()
        expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { exts: ['mp4'] })
        await wait(600)
        expect(api.setPipelineDefaults).toHaveBeenCalledTimes(1)
    })

    it('removes the default of an emptied pick, and asks for one on Run', async () => {
        const w = await mountDetail()
        picker(w).vm.$emit('update:modelValue', [])
        await wait(600)
        expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { exts: null })
        expect(picker(w).props('modelValue')).toEqual([])
        await w.find('[data-test="run-form"]').trigger('submit')
        await flushPromises()
        expect(api.runPipeline).not.toHaveBeenCalled()
        expect(error(w).text()).toBe('Pick at least one')
    })

    it('runs with the picked list', async () => {
        vi.mocked(api.runPipeline).mockResolvedValue({
            run: { ...done, status: 'waiting' },
            reused: false
        })
        const w = await mountDetail()
        picker(w).vm.$emit('update:modelValue', ['mp4', 'mkv'])
        await w.find('[data-test="run-form"]').trigger('submit')
        await flushPromises()
        expect(api.runPipeline).toHaveBeenCalledWith('p1', {
            in: '/videos',
            count: 2,
            exts: ['mkv', 'mp4']
        })
    })

    it('shows the server’s message under the field, and keeps it across equal refetches', async () => {
        vi.mocked(api.runPipeline).mockRejectedValue(
            problem(422, {
                detail: 'invalid pipeline: properties/exts: must be one of the options: mkv, mp4',
                errors: [
                    { pointer: '/properties/exts', detail: 'must be one of the options: mkv, mp4' }
                ]
            })
        )
        const w = await mountDetail()
        await w.find('[data-test="run-form"]').trigger('submit')
        await flushPromises()
        expect(error(w).text()).toBe('must be one of the options: mkv, mp4')
        // Each poll answers the same default as a new array: nothing changes.
        await wait(3000)
        expect(vi.mocked(api.getPipeline).mock.calls.length).toBeGreaterThan(3)
        expect(error(w).text()).toBe('must be one of the options: mkv, mp4')
        expect(picker(w).props('modelValue')).toEqual(['mkv'])
    })

    it('keeps the server’s message when a save of an equal pick settles after the run', async () => {
        vi.mocked(api.runPipeline).mockRejectedValue(
            problem(422, {
                detail: 'invalid pipeline: properties/exts: must be one of the options: mkv, mp4',
                errors: [
                    { pointer: '/properties/exts', detail: 'must be one of the options: mkv, mp4' }
                ]
            })
        )
        let saved: () => void = () => {}
        vi.mocked(api.setPipelineDefaults).mockImplementation(
            () => new Promise<void>((resolve) => (saved = resolve))
        )
        const w = await mountDetail()
        // Picked again as stored: a new array with the stored default's items.
        picker(w).vm.$emit('update:modelValue', ['mkv', 'mp4'])
        picker(w).vm.$emit('update:modelValue', ['mkv'])
        await w.find('[data-test="run-form"]').trigger('submit')
        await flushPromises()
        expect(api.setPipelineDefaults).toHaveBeenCalledWith('p1', { exts: ['mkv'] })
        expect(error(w).text()).toBe('must be one of the options: mkv, mp4')

        saved()
        await flushPromises()
        expect(error(w).text()).toBe('must be one of the options: mkv, mp4')
        expect(picker(w).props('modelValue')).toEqual(['mkv'])
    })

    it('starts the field again from the default when its options change', async () => {
        vi.mocked(api.setPipelineDefaults).mockImplementation(() => new Promise<void>(() => {}))
        const w = await mountDetail()
        // A pick still being saved when the editor removes its option.
        picker(w).vm.$emit('update:modelValue', ['avi'])
        await wait(600)
        options = ['mkv', 'mp4']
        await wait(1000)
        expect(picker(w).props('options')).toEqual(['mkv', 'mp4'])
        expect(picker(w).props('modelValue')).toEqual(['mkv'])
    })

    it('shows a default changed elsewhere in a field the user did not touch', async () => {
        const stored = server()
        const w = await mountDetail()
        stored.exts = ['mp4', 'avi']
        await wait(1000)
        expect(picker(w).props('modelValue')).toEqual(['mp4', 'avi'])
    })
})

describe('Pipeline page → run status badge', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
        vi.mocked(api.listNodeTypes).mockResolvedValue(nodeTypes)
        vi.mocked(api.listPipelineRuns).mockResolvedValue([done])
    })
    afterEach(() => vi.useRealTimers())

    const title = (w: Awaited<ReturnType<typeof mountDetail>>) =>
        w.find('[data-test="pipeline-title"]')

    it('shows only Valid when the pipeline never ran', async () => {
        vi.mocked(api.getPipeline).mockResolvedValue(pipeline())
        const w = await mountDetail()
        expect(title(w).find('[data-test="validity"]').text()).toBe('Valid')
        expect(title(w).find('[data-test="last-run-status"]').exists()).toBe(false)
    })

    it('shows the last run beside the validity and follows it until it ends', async () => {
        vi.mocked(api.getPipeline)
            .mockResolvedValueOnce(pipeline({ lastRun: { id: 'r2', status: 'running' } }))
            .mockResolvedValue(
                pipeline({
                    lastRun: { id: 'r2', status: 'canceled', endedAt: '2026-11-30T10:05:00Z' }
                })
            )
        const w = await mountDetail()
        expect(title(w).find('[data-test="validity"]').text()).toBe('Valid')
        expect(title(w).find('[data-test="last-run-status"]').text()).toBe('running')

        await vi.advanceTimersByTimeAsync(1000)
        await flushPromises()
        const tag = title(w).find('[data-test="last-run-status"]')
        expect(tag.text()).toBe('canceled')
        expect(tag.attributes('title')).toContain('Last run ended')

        const calls = vi.mocked(api.getPipeline).mock.calls.length
        await vi.advanceTimersByTimeAsync(3000)
        expect(api.getPipeline).toHaveBeenCalledTimes(calls)
    })

    it('picks up a run started elsewhere on the idle poll, then follows it each second', async () => {
        vi.mocked(api.getPipeline)
            .mockResolvedValueOnce(pipeline())
            .mockResolvedValue(pipeline({ lastRun: { id: 'r2', status: 'running' } }))
        const w = await mountDetail()
        expect(title(w).find('[data-test="last-run-status"]').exists()).toBe(false)

        await vi.advanceTimersByTimeAsync(15000)
        await flushPromises()
        expect(title(w).find('[data-test="last-run-status"]').text()).toBe('running')

        const calls = vi.mocked(api.getPipeline).mock.calls.length
        await vi.advanceTimersByTimeAsync(1000)
        expect(api.getPipeline).toHaveBeenCalledTimes(calls + 1)
    })

    it('refetches the badge after a run without resetting the form', async () => {
        // a stored default, so the run needs no edit (whose save refetches too)
        const g = graph()
        const inNode = g.nodes.find((n) => n.settings.name === 'in')!
        inNode.settings = { ...inNode.settings, default: '/videos' }
        vi.mocked(api.getPipeline)
            .mockResolvedValueOnce(pipeline({ graph: g }))
            .mockResolvedValue(pipeline({ graph: g, lastRun: { id: 'r2', status: 'waiting' } }))
        vi.mocked(api.runPipeline).mockResolvedValue({
            run: { ...done, id: 'r2', status: 'waiting' },
            reused: false
        })
        const w = await mountDetail()
        await w.find('[data-test="run-form"]').trigger('submit')
        await flushPromises()
        expect(api.setPipelineDefaults).not.toHaveBeenCalled()
        expect(title(w).find('[data-test="last-run-status"]').text()).toBe('queued')
        await w.find('[data-test="tab-run"]').trigger('click')
        await flushPromises()
        expect((w.find('[data-test="prop-in"]').element as HTMLInputElement).value).toBe('/videos')
    })

    it('refetches the badge after a cancel', async () => {
        const running: JobRun = { ...done, id: 'r2', status: 'running', endedAt: undefined }
        vi.mocked(api.listPipelineRuns).mockResolvedValue([running])
        vi.mocked(api.cancelJobRun).mockResolvedValue(undefined)
        vi.mocked(api.getPipeline)
            .mockResolvedValueOnce(pipeline({ lastRun: { id: 'r2', status: 'running' } }))
            .mockResolvedValue(
                pipeline({
                    lastRun: { id: 'r2', status: 'canceled', endedAt: '2026-11-30T10:05:00Z' }
                })
            )
        const w = await mountDetail('/pipelines/p1?tab=runs')
        await w.find('[data-test="cancel-r2"]').trigger('click')
        await flushPromises()
        expect(title(w).find('[data-test="last-run-status"]').text()).toBe('canceled')
    })
})

describe('Pipeline page → runs polling', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval'] })
        vi.mocked(api.listNodeTypes).mockResolvedValue(nodeTypes)
        vi.mocked(api.getPipeline).mockResolvedValue(pipeline())
        vi.mocked(api.listPipelineRuns).mockResolvedValue([done])
    })
    afterEach(() => vi.useRealTimers())

    it('keeps the runs and says so when a poll fails, until the next one succeeds', async () => {
        const w = await mountDetail('/pipelines/p1?tab=runs')
        expect(w.find('[data-test="runs-refresh-error"]').exists()).toBe(false)
        // The poll fails, and so does its one retry a second later.
        vi.mocked(api.listPipelineRuns)
            .mockRejectedValueOnce(problem(500, { detail: 'database is locked' }))
            .mockRejectedValueOnce(problem(500, { detail: 'database is locked' }))
        await vi.advanceTimersByTimeAsync(15000)
        await flushPromises()
        expect(w.find('[data-test="runs-refresh-error"]').exists()).toBe(false)
        await vi.advanceTimersByTimeAsync(1000)
        await flushPromises()
        expect(w.find('[data-test="runs-refresh-error"]').text()).toBe(
            'Could not refresh the runs: database is locked'
        )
        expect(w.find('[data-test="run-r1"]').exists()).toBe(true)
        await vi.advanceTimersByTimeAsync(15000)
        await flushPromises()
        expect(w.find('[data-test="runs-refresh-error"]').exists()).toBe(false)
        expect(w.find('[data-test="run-r1"]').exists()).toBe(true)
    })
})
