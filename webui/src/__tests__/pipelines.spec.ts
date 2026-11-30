import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import Toast from 'primevue/toast'
import ConfirmDialog from 'primevue/confirmdialog'
import PipelinesView from '@/views/settings/PipelinesView.vue'
import type { Pipeline, PipelineListItem } from '@/lib/api/types'
import * as api from '@/lib/api/api'
import { mountWithApp, problem } from './helpers'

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

describe('Settings → Pipelines', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        vi.mocked(api.listPipelines).mockResolvedValue([good, bad])
    })

    it('lists the pipelines and flags only the invalid one', async () => {
        const w = await mountWithApp(Host)
        const row = w.find('[data-test="pipeline-a1"]')
        expect(row.text()).toContain('Reencode all')
        expect(row.text()).toContain('3 nodes')
        expect(row.text()).not.toContain('Invalid')
        const other = w.find('[data-test="pipeline-b2"]')
        expect(other.text()).toContain('Half done')
        expect(other.text()).toContain('Invalid')
    })

    it('opens the editor when a row is clicked', async () => {
        const w = await mountWithApp(Host)
        await w.find('[data-test="pipeline-a1"]').trigger('click')
        await flushPromises()
        expect(w.vm.$router.currentRoute.value.name).toBe('pipeline-editor')
        expect(w.vm.$router.currentRoute.value.params.id).toBe('a1')
    })

    it('opens the editor from the name link, which a keyboard can reach', async () => {
        const w = await mountWithApp(Host)
        const link = w.find('[data-test="open-pipeline-a1"]')
        expect(link.element.tagName).toBe('A')
        expect(link.attributes('href')).toBe('/pipelines/a1')
        await link.trigger('click')
        await flushPromises()
        expect(w.vm.$router.currentRoute.value.params.id).toBe('a1')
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
