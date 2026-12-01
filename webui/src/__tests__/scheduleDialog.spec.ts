import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import ScheduleDialog from '@/components/schedules/ScheduleDialog.vue'
import type { ScheduleMutations } from '@/composables/useApi'
import type { JobSchedule } from '@/lib/api/types'
import { mountWithApp, problem } from './helpers'

const daily: JobSchedule = {
    id: 's1',
    cron: '0 0 0 * * *',
    enabled: true,
    nextRunAt: '2026-12-02T00:00:00Z',
    createdAt: '2026-11-30T10:00:00Z',
    updatedAt: '2026-11-30T10:00:00Z'
}

function fakeMutations(): ScheduleMutations {
    return {
        create: vi.fn().mockResolvedValue(daily),
        update: vi.fn().mockResolvedValue(daily),
        remove: vi.fn().mockResolvedValue(undefined)
    }
}

function click(selector: string) {
    const el = document.body.querySelector<HTMLElement>(selector)
    if (!el) throw new Error(`no element ${selector}`)
    el.click()
}

function text(selector: string) {
    return document.body.querySelector(selector)?.textContent ?? ''
}

// The mounted dialogs, unmounted after each test: a dialog teleports into the
// document body, which unmounting cleans.
const mounted: { unmount: () => void }[] = []

async function mountDialog(props: Record<string, unknown>) {
    const w = await mountWithApp(ScheduleDialog, {
        visible: true,
        title: 'Schedules: X',
        ...props
    })
    mounted.push(w)
    return w
}

describe('ScheduleDialog', () => {
    afterEach(() => {
        for (const w of mounted.splice(0)) w.unmount()
    })

    it('shows the title, the note and the schedules it is given', async () => {
        await mountDialog({
            schedules: [daily],
            mutations: fakeMutations(),
            note: 'Runs use the saved values.'
        })
        expect(document.body.textContent).toContain('Schedules: X')
        expect(text('[data-test="schedule-note"]')).toBe('Runs use the saved values.')
        expect(document.body.querySelector('[data-test="schedule-s1"]')).not.toBeNull()
        expect(document.body.querySelector('[data-test="schedule-warning"]')).toBeNull()
    })

    it('shows each warning', async () => {
        await mountDialog({
            schedules: [],
            mutations: fakeMutations(),
            warnings: ['first problem', 'second problem']
        })
        const warnings = Array.from(
            document.body.querySelectorAll('[data-test="schedule-warning"]')
        )
        expect(warnings.map((w) => w.textContent?.trim())).toEqual([
            'first problem',
            'second problem'
        ])
        expect(document.body.textContent).toContain('No schedules yet.')
    })

    it('says the schedules are loading, or why they could not be loaded', async () => {
        await mountDialog({ schedules: [], mutations: fakeMutations(), loading: true })
        expect(document.body.textContent).toContain('Loading schedules')
        expect(document.body.textContent).not.toContain('No schedules yet.')

        mounted.splice(0).forEach((w) => w.unmount())
        await mountDialog({ schedules: [], mutations: fakeMutations(), loadError: 'boom' })
        expect(text('[data-test="schedule-load-error"]')).toContain('boom')
    })

    it('adds a schedule from a preset through the given mutations', async () => {
        const mutations = fakeMutations()
        await mountDialog({ schedules: [], mutations })
        click('[data-test="preset-Daily"]')
        click('[data-test="schedule-save"]')
        await flushPromises()
        expect(mutations.create).toHaveBeenCalledWith({ cron: '0 0 0 * * *', enabled: true })
    })

    it('edits and removes a listed schedule', async () => {
        const mutations = fakeMutations()
        await mountDialog({ schedules: [daily], mutations })
        click('[data-test="edit-schedule-s1"]')
        await flushPromises()
        click('[data-test="preset-Monthly"]')
        click('[data-test="schedule-save"]')
        await flushPromises()
        expect(mutations.update).toHaveBeenCalledWith('s1', {
            cron: '0 0 0 1 * *',
            enabled: true
        })

        click('[data-test="remove-schedule-s1"]')
        await flushPromises()
        expect(mutations.remove).toHaveBeenCalledWith('s1')
    })

    it('shows a refusal that names no field over the form', async () => {
        const mutations = fakeMutations()
        vi.mocked(mutations.create).mockRejectedValue(
            problem(422, { detail: 'a pipeline has at most 5 schedules' })
        )
        await mountDialog({ schedules: [], mutations })
        click('[data-test="preset-Daily"]')
        click('[data-test="schedule-save"]')
        await flushPromises()
        expect(document.body.textContent).toContain('a pipeline has at most 5 schedules')
        expect(document.body.querySelector('[data-test="schedule-cron-error"]')).toBeNull()
    })
})
