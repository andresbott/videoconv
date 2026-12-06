import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import Toast from 'primevue/toast'
import ConfirmDialog from 'primevue/confirmdialog'
import Dialog from 'primevue/dialog'
import PipelinesView from '@/views/PipelinesView.vue'
import PipelineScheduleDialog from '@/components/pipelines/PipelineScheduleDialog.vue'
import type { Graph, JobRun, JobSchedule, Pipeline, PipelineListItem } from '@/lib/api/types'
import * as api from '@/lib/api/api'
import { mountWithApp, problem } from './helpers'
import { nodeTypes, userExample } from './pipelineFixtures'

vi.mock('@/lib/api/api')

const good: PipelineListItem = {
    id: 'a1',
    name: 'Reencode all',
    description: 'Everything to HEVC',
    nodeCount: 3,
    valid: true,
    updatedAt: '2026-11-30T10:00:00Z'
}
const bad: PipelineListItem = {
    id: 'b2',
    name: 'Half done',
    description: '',
    nodeCount: 3,
    valid: false,
    updatedAt: '2026-11-30T10:00:00Z'
}

const Host = defineComponent({
    render: () => [h(PipelinesView), h(Toast), h(ConfirmDialog)]
})

function click(selector: string) {
    const el = document.body.querySelector<HTMLElement>(selector)
    if (!el) throw new Error(`no element ${selector}`)
    el.click()
}

function type(selector: string, value: string) {
    const input = document.body.querySelector<HTMLInputElement>(selector)
    if (!input) throw new Error(`no input ${selector}`)
    input.value = value
    input.dispatchEvent(new Event('input'))
}

describe('Home → Pipelines', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        vi.mocked(api.listPipelines).mockResolvedValue([good, bad])
    })

    it('lists the pipelines and flags only the invalid one', async () => {
        const w = await mountWithApp(Host)
        const row = w.find('[data-test="pipeline-a1"]')
        expect(row.text()).toContain('Reencode all')
        expect(row.text()).not.toContain('Invalid')
        const other = w.find('[data-test="pipeline-b2"]')
        expect(other.text()).toContain('Half done')
        expect(other.text()).toContain('Invalid')
    })

    it('has no Nodes column', async () => {
        const w = await mountWithApp(Host)
        const headers = w.findAll('thead th').map((th) => th.text())
        expect(headers).toEqual(['Name', 'Description', 'Status', 'Updated', 'Actions'])
        expect(w.find('[data-test="pipeline-a1"]').findAll('td')).toHaveLength(headers.length)
    })

    it('spans every column with the empty-list hint', async () => {
        vi.mocked(api.listPipelines).mockResolvedValue([])
        const w = await mountWithApp(Host)
        const columns = w.findAll('thead th').length
        expect(w.find('td.empty').attributes('colspan')).toBe(String(columns))
    })

    it('is the home page, with a count of the pipelines and the invalid ones', async () => {
        const w = await mountWithApp(Host)
        expect(w.find('h1').text()).toBe('Pipelines')
        expect(w.find('[data-test="pipelines-summary"]').text()).toBe('2 pipelines, 1 invalid')
        expect(w.find('[data-test="pipeline-a1"]').text()).toContain('Valid')
    })

    it('says how to start when there are no pipelines', async () => {
        vi.mocked(api.listPipelines).mockResolvedValue([])
        const w = await mountWithApp(Host)
        expect(w.find('[data-test="pipelines-summary"]').text()).toBe('0 pipelines')
        expect(w.text()).toContain('No pipelines yet.')
    })

    it('opens the editor from the edit action', async () => {
        const w = await mountWithApp(Host)
        await w.find('[data-test="edit-pipeline-b2"]').trigger('click')
        await flushPromises()
        expect(w.vm.$router.currentRoute.value.name).toBe('pipeline-editor')
        expect(w.vm.$router.currentRoute.value.params.id).toBe('b2')
    })

    it('opens the pipeline’s page when a row is clicked', async () => {
        const w = await mountWithApp(Host)
        await w.find('[data-test="pipeline-a1"]').trigger('click')
        await flushPromises()
        expect(w.vm.$router.currentRoute.value.name).toBe('pipeline')
        expect(w.vm.$router.currentRoute.value.params.id).toBe('a1')
    })

    it('opens the pipeline’s page from the name link, which a keyboard can reach', async () => {
        const w = await mountWithApp(Host)
        const link = w.find('[data-test="open-pipeline-a1"]')
        expect(link.element.tagName).toBe('A')
        expect(link.attributes('href')).toBe('/pipelines/a1')
        await link.trigger('click')
        await flushPromises()
        expect(w.vm.$router.currentRoute.value.name).toBe('pipeline')
        expect(w.vm.$router.currentRoute.value.params.id).toBe('a1')
    })

    it('duplicates a pipeline under a free copy name', async () => {
        const full: Pipeline = {
            ...good,
            graph: { version: 1, nodes: [], edges: [] },
            problems: [],
            createdAt: good.updatedAt
        }
        vi.mocked(api.listPipelines).mockResolvedValue([
            good,
            bad,
            { ...good, id: 'c3', name: 'Reencode all (copy)' }
        ])
        vi.mocked(api.getPipeline).mockResolvedValue(full)
        vi.mocked(api.createPipeline).mockResolvedValue({
            ...full,
            id: 'd4',
            name: 'Reencode all (copy 2)'
        })
        const w = await mountWithApp(Host)
        await w.find('[data-test="duplicate-pipeline-a1"]').trigger('click')
        await flushPromises()
        expect(api.getPipeline).toHaveBeenCalledWith('a1')
        expect(api.createPipeline).toHaveBeenCalledWith({
            name: 'Reencode all (copy 2)',
            description: 'Everything to HEVC',
            graph: full.graph
        })
        expect(document.body.textContent).toContain('Copied as Reencode all (copy 2)')
        // the click must not have opened the pipeline
        expect(w.vm.$router.currentRoute.value.name).not.toBe('pipeline')
    })

    it('shows the server’s message for a refused name', async () => {
        vi.mocked(api.createPipeline).mockRejectedValue(
            problem(422, {
                detail: 'invalid pipeline',
                errors: [{ pointer: '/name', detail: 'a pipeline with this name already exists' }]
            })
        )
        const w = await mountWithApp(Host)
        await w.find('[data-test="new-pipeline"]').trigger('click')
        await flushPromises()
        type('[data-test="pipeline-name"]', 'Reencode all')
        await flushPromises()
        click('[data-test="pipeline-create"]')
        await flushPromises()

        expect(api.createPipeline).toHaveBeenCalledWith({ name: 'Reencode all' })
        expect(
            document.body.querySelector('[data-test="pipeline-name-error"]')?.textContent
        ).toContain('a pipeline with this name already exists')
    })

    it('creates a pipeline and opens its editor', async () => {
        vi.mocked(api.createPipeline).mockResolvedValue({
            id: 'c3',
            name: 'Fresh',
            description: '',
            graph: { version: 1, nodes: [], edges: [] },
            valid: false,
            problems: [],
            createdAt: '2026-11-30T10:00:00Z',
            updatedAt: '2026-11-30T10:00:00Z'
        } satisfies Pipeline)
        const w = await mountWithApp(Host)
        await w.find('[data-test="new-pipeline"]').trigger('click')
        await flushPromises()
        type('[data-test="pipeline-name"]', 'Fresh')
        await flushPromises()
        click('[data-test="pipeline-create"]')
        await flushPromises()

        expect(api.createPipeline).toHaveBeenCalledWith({ name: 'Fresh' })
        expect(w.vm.$router.currentRoute.value.name).toBe('pipeline-editor')
        expect(w.vm.$router.currentRoute.value.params.id).toBe('c3')
    })

    it('creates only one pipeline when the form is submitted twice', async () => {
        vi.mocked(api.createPipeline).mockReturnValue(new Promise(() => {}))
        const w = await mountWithApp(Host)
        await w.find('[data-test="new-pipeline"]').trigger('click')
        await flushPromises()
        type('[data-test="pipeline-name"]', 'Fresh')
        await flushPromises()
        const form = document.body.querySelector('form')!
        form.dispatchEvent(new Event('submit', { cancelable: true }))
        form.dispatchEvent(new Event('submit', { cancelable: true }))
        await flushPromises()
        expect(api.createPipeline).toHaveBeenCalledTimes(1)
    })

    const queued: JobRun = {
        id: 'r1',
        job: 'pipeline',
        pipelineId: 'a1',
        status: 'waiting',
        queuedAt: '2026-11-30T10:00:00Z'
    }

    it('puts Run first among the actions, then Schedule, before edit', async () => {
        const w = await mountWithApp(Host)
        const actions = w.find('[data-test="pipeline-a1"] td.actions').findAll('button')
        expect(actions.map((b) => b.attributes('data-test'))).toEqual([
            'run-pipeline-a1',
            'schedule-pipeline-a1',
            'edit-pipeline-a1',
            'duplicate-pipeline-a1',
            'delete-pipeline-a1'
        ])
    })

    it('runs a pipeline at once with its stored defaults', async () => {
        vi.mocked(api.runPipeline).mockResolvedValue({ run: queued, reused: false })
        const w = await mountWithApp(Host)
        await w.find('[data-test="run-pipeline-a1"]').trigger('click')
        await flushPromises()
        expect(api.runPipeline).toHaveBeenCalledWith('a1', {})
        expect(document.body.textContent).toContain('Run queued')
        // the click must not have opened the pipeline
        expect(w.vm.$router.currentRoute.value.name).not.toBe('pipeline')
    })

    it('says so when the pipeline is already running', async () => {
        vi.mocked(api.runPipeline).mockResolvedValue({
            run: { ...queued, status: 'running' },
            reused: true
        })
        const w = await mountWithApp(Host)
        await w.find('[data-test="run-pipeline-a1"]').trigger('click')
        await flushPromises()
        expect(document.body.textContent).toContain('Already running')
    })

    it('cannot run an invalid pipeline', async () => {
        const w = await mountWithApp(Host)
        const run = w.find('[data-test="run-pipeline-b2"]')
        expect(run.attributes('disabled')).toBeDefined()
        await run.trigger('click')
        await flushPromises()
        expect(api.runPipeline).not.toHaveBeenCalled()
        expect(w.find('[data-test="run-pipeline-a1"]').attributes('disabled')).toBeUndefined()
    })

    it('keeps a run busy while another run that started first ends', async () => {
        const other: PipelineListItem = { ...good, id: 'c3', name: 'Other' }
        vi.mocked(api.listPipelines).mockResolvedValue([good, other])
        type Result = Awaited<ReturnType<typeof api.runPipeline>>
        const resolvers: Record<string, (r: Result) => void> = {}
        vi.mocked(api.runPipeline).mockImplementation(
            (id) => new Promise<Result>((resolve) => (resolvers[id] = resolve))
        )
        const w = await mountWithApp(Host)
        await w.find('[data-test="run-pipeline-a1"]').trigger('click')
        await w.find('[data-test="run-pipeline-c3"]').trigger('click')
        await flushPromises()
        expect(api.runPipeline).toHaveBeenCalledTimes(2)

        resolvers.a1!({ run: queued, reused: false })
        await flushPromises()
        const a = w.find('[data-test="run-pipeline-a1"]')
        const c = w.find('[data-test="run-pipeline-c3"]')
        expect(a.attributes('disabled')).toBeUndefined()
        expect(c.attributes('disabled')).toBeDefined()
        expect(c.find('.p-button-loading-icon').exists()).toBe(true)
    })

    it('links to the Run tab when a property has no value', async () => {
        vi.mocked(api.runPipeline).mockRejectedValue(
            problem(422, {
                detail: 'invalid pipeline: properties/in: a value is required',
                errors: [
                    { pointer: '/properties/in', detail: 'a value is required' },
                    { pointer: '/properties/a~1b', detail: 'a value is required' }
                ]
            })
        )
        const w = await mountWithApp(Host)
        await w.find('[data-test="run-pipeline-a1"]').trigger('click')
        await flushPromises()
        const toast = document.body.querySelector('[data-test="run-missing-values"]')
        expect(toast?.textContent).toContain('in, a/b')
        const link = document.body.querySelector<HTMLAnchorElement>(
            '[data-test="run-missing-values-link"]'
        )
        expect(link?.getAttribute('href')).toBe('/pipelines/a1?tab=run')
        link!.click()
        await flushPromises()
        expect(w.vm.$router.currentRoute.value.name).toBe('pipeline')
        expect(w.vm.$router.currentRoute.value.query.tab).toBe('run')
    })

    it('links to the Run tab when a list property has no pick', async () => {
        vi.mocked(api.runPipeline).mockRejectedValue(
            problem(422, {
                detail: 'invalid pipeline: properties/exts: pick at least one',
                errors: [{ pointer: '/properties/exts', detail: 'pick at least one' }]
            })
        )
        const w = await mountWithApp(Host)
        await w.find('[data-test="run-pipeline-a1"]').trigger('click')
        await flushPromises()
        const toast = document.body.querySelector('[data-test="run-missing-values"]')
        expect(toast?.textContent).toContain('exts')
        expect(
            document.body
                .querySelector('[data-test="run-missing-values-link"]')
                ?.getAttribute('href')
        ).toBe('/pipelines/a1?tab=run')
    })

    it('shows the server’s message when a run fails otherwise', async () => {
        vi.mocked(api.runPipeline).mockRejectedValue(
            problem(429, { detail: 'the job queue is full' })
        )
        const w = await mountWithApp(Host)
        await w.find('[data-test="run-pipeline-a1"]').trigger('click')
        await flushPromises()
        expect(document.body.textContent).toContain('Reencode all could not be run')
        expect(document.body.textContent).toContain('the job queue is full')
        expect(document.body.querySelector('[data-test="run-missing-values-link"]')).toBeNull()
    })

    it('deletes a pipeline after confirming', async () => {
        vi.mocked(api.deletePipeline).mockResolvedValue()
        const w = await mountWithApp(Host)
        await w.find('[data-test="delete-pipeline-a1"]').trigger('click')
        await flushPromises()
        const del = Array.from(document.body.querySelectorAll<HTMLElement>('button')).find(
            (b) => b.textContent?.trim() === 'Delete'
        )
        del!.click()
        await flushPromises()
        expect(api.deletePipeline).toHaveBeenCalledWith('a1')
        // the row click must not have navigated
        expect(w.vm.$router.currentRoute.value.name).not.toBe('pipeline-editor')
    })
})

describe('Home → Pipelines → schedules', () => {
    const daily: JobSchedule = {
        id: 's1',
        cron: '0 0 0 * * *',
        enabled: true,
        createdAt: '2026-11-30T10:00:00Z',
        updatedAt: '2026-11-30T10:00:00Z'
    }

    function full(item: PipelineListItem, graph: Graph = userExample()): Pipeline {
        return {
            ...item,
            graph,
            problems: item.valid ? [] : [{ pointer: '/graph', detail: 'no sink' }],
            createdAt: item.updatedAt
        }
    }

    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        vi.mocked(api.listPipelines).mockResolvedValue([good, bad])
        vi.mocked(api.listNodeTypes).mockResolvedValue(nodeTypes)
        vi.mocked(api.getPipeline).mockImplementation(async (id) =>
            full(id === bad.id ? bad : good)
        )
        vi.mocked(api.listPipelineSchedules).mockResolvedValue([daily])
    })

    it('opens the pipeline’s schedules without opening the pipeline', async () => {
        const w = await mountWithApp(Host)
        expect(api.listPipelineSchedules).not.toHaveBeenCalled()
        const button = w.find('[data-test="schedule-pipeline-a1"]')
        expect(button.attributes('aria-label')).toBe('Schedule pipeline')
        await button.trigger('click')
        await flushPromises()
        expect(w.vm.$router.currentRoute.value.name).not.toBe('pipeline')
        expect(api.listPipelineSchedules).toHaveBeenCalledWith('a1')
        expect(document.body.textContent).toContain('Schedules: Reencode all')
        expect(document.body.querySelector('[data-test="schedule-s1"]')).not.toBeNull()
        expect(document.body.querySelector('[data-test="schedule-note"]')?.textContent).toContain(
            'saved values'
        )
    })

    it('unmounts the dialog once it has closed', async () => {
        const w = await mountWithApp(Host)
        await w.find('[data-test="schedule-pipeline-a1"]').trigger('click')
        await flushPromises()
        expect(w.findComponent(PipelineScheduleDialog).exists()).toBe(true)
        const close = Array.from(document.body.querySelectorAll<HTMLElement>('button')).find(
            (b) => b.textContent?.trim() === 'Close'
        )
        close!.click()
        await flushPromises()
        // jsdom runs no leave animation, so PrimeVue's after-hide is sent by hand
        const dialog = w.findComponent(PipelineScheduleDialog).findComponent(Dialog)
        expect(dialog.props('visible')).toBe(false)
        dialog.vm.$emit('after-hide')
        await flushPromises()
        expect(w.findComponent(PipelineScheduleDialog).exists()).toBe(false)
    })

    it('adds a schedule to the pipeline and refetches its schedules', async () => {
        vi.mocked(api.createPipelineSchedule).mockResolvedValue(daily)
        const w = await mountWithApp(Host)
        await w.find('[data-test="schedule-pipeline-a1"]').trigger('click')
        await flushPromises()
        click('[data-test="preset-Daily"]')
        click('[data-test="schedule-save"]')
        await flushPromises()
        expect(api.createPipelineSchedule).toHaveBeenCalledWith('a1', {
            cron: '0 0 0 * * *',
            enabled: true
        })
        expect(api.listPipelineSchedules).toHaveBeenCalledTimes(2)
        expect(api.listPipelines).toHaveBeenCalledTimes(1)
    })

    it('schedules an invalid pipeline too, warning that its runs will fail', async () => {
        const w = await mountWithApp(Host)
        const button = w.find('[data-test="schedule-pipeline-b2"]')
        expect(button.attributes('disabled')).toBeUndefined()
        await button.trigger('click')
        await flushPromises()
        const warnings = Array.from(
            document.body.querySelectorAll('[data-test="schedule-warning"]')
        ).map((m) => m.textContent?.trim())
        expect(warnings).toEqual([
            'This pipeline has problems; scheduled runs will fail until you fix them.',
            'in has no saved value; scheduled runs will fail until it has one.'
        ])
    })
})

describe('Home → Pipelines → run status', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    })
    afterEach(() => vi.useRealTimers())

    const status = (w: Awaited<ReturnType<typeof mountWithApp>>, id: string) =>
        w.find(`[data-test="pipeline-status-${id}"]`)

    it('shows only Valid or Invalid for a pipeline that never ran', async () => {
        vi.mocked(api.listPipelines).mockResolvedValue([good, bad])
        const w = await mountWithApp(Host)
        expect(status(w, 'a1').find('[data-test="validity"]').text()).toBe('Valid')
        expect(status(w, 'a1').find('[data-test="last-run-status"]').exists()).toBe(false)
        expect(status(w, 'b2').find('[data-test="validity"]').text()).toBe('Invalid')
        expect(status(w, 'b2').find('[data-test="last-run-status"]').exists()).toBe(false)
        // nothing to follow: no fast polling
        await vi.advanceTimersByTimeAsync(3000)
        expect(api.listPipelines).toHaveBeenCalledTimes(1)
    })

    it.each([
        ['complete', 'complete'],
        ['failed', 'failed'],
        ['canceled', 'canceled']
    ] as const)(
        'shows the last run beside the validity, from running to %s without a reload',
        async (end, label) => {
            const endedAt = '2026-11-30T10:05:00Z'
            vi.mocked(api.listPipelines)
                .mockResolvedValueOnce([{ ...good, lastRun: { id: 'r1', status: 'running' } }, bad])
                .mockResolvedValue([{ ...good, lastRun: { id: 'r1', status: end, endedAt } }, bad])
            const w = await mountWithApp(Host)
            expect(status(w, 'a1').find('[data-test="validity"]').text()).toBe('Valid')
            expect(status(w, 'a1').find('[data-test="last-run-status"]').text()).toBe('running')

            await vi.advanceTimersByTimeAsync(1000)
            await flushPromises()
            const tag = status(w, 'a1').find('[data-test="last-run-status"]')
            expect(tag.text()).toBe(label)
            expect(tag.attributes('title')).toContain('Last run ended')
            expect(status(w, 'b2').find('[data-test="last-run-status"]').exists()).toBe(false)

            // the run ended: fast polling stops
            const calls = vi.mocked(api.listPipelines).mock.calls.length
            await vi.advanceTimersByTimeAsync(3000)
            expect(api.listPipelines).toHaveBeenCalledTimes(calls)
        }
    )

    it('picks up a run started elsewhere on the idle poll, then follows it each second', async () => {
        vi.mocked(api.listPipelines)
            .mockResolvedValueOnce([good, bad])
            .mockResolvedValue([{ ...good, lastRun: { id: 'r1', status: 'running' } }, bad])
        const w = await mountWithApp(Host)
        expect(status(w, 'a1').find('[data-test="last-run-status"]').exists()).toBe(false)

        await vi.advanceTimersByTimeAsync(15000)
        await flushPromises()
        expect(status(w, 'a1').find('[data-test="last-run-status"]').text()).toBe('running')

        const calls = vi.mocked(api.listPipelines).mock.calls.length
        await vi.advanceTimersByTimeAsync(1000)
        expect(api.listPipelines).toHaveBeenCalledTimes(calls + 1)
    })

    it('keeps the rows when a refetch fails after a successful load, with a notice', async () => {
        vi.mocked(api.listPipelines)
            .mockResolvedValueOnce([good, bad])
            .mockRejectedValue(problem(500, { detail: 'database is locked' }))
        const w = await mountWithApp(Host)
        expect(w.find('[data-test="refresh-error"]').exists()).toBe(false)

        await vi.advanceTimersByTimeAsync(15000)
        await flushPromises()
        expect(api.listPipelines).toHaveBeenCalledTimes(2)
        expect(w.find('[data-test="pipeline-a1"]').exists()).toBe(true)
        expect(w.find('[data-test="pipeline-b2"]').exists()).toBe(true)
        expect(w.find('[data-test="load-error"]').exists()).toBe(false)
        expect(w.find('[data-test="refresh-error"]').text()).toBe(
            'Could not refresh the pipelines: database is locked'
        )
    })

    it('shows the load error when the first load fails', async () => {
        vi.mocked(api.listPipelines).mockRejectedValue(problem(500, { detail: 'boom' }))
        const w = await mountWithApp(Host)
        expect(w.find('[data-test="load-error"]').text()).toBe('boom')
        expect(w.find('.pipelines-table').exists()).toBe(false)
        expect(w.find('[data-test="refresh-error"]').exists()).toBe(false)
    })

    it('shows a queued run and refetches the list after a run', async () => {
        vi.mocked(api.listPipelines)
            .mockResolvedValueOnce([good])
            .mockResolvedValue([{ ...good, lastRun: { id: 'r1', status: 'waiting' } }])
        vi.mocked(api.runPipeline).mockResolvedValue({
            run: {
                id: 'r1',
                job: 'pipeline',
                pipelineId: 'a1',
                status: 'waiting',
                queuedAt: '2026-11-30T10:00:00Z'
            },
            reused: false
        })
        const w = await mountWithApp(Host)
        await w.find('[data-test="run-pipeline-a1"]').trigger('click')
        await flushPromises()
        const tag = status(w, 'a1').find('[data-test="last-run-status"]')
        expect(tag.text()).toBe('queued')
        expect(tag.attributes('title')).toBe('Last run')
    })
})
