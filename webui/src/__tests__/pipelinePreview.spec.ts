import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import Toast from 'primevue/toast'
import PipelinePreviewDialog from '@/components/pipelines/PipelinePreviewDialog.vue'
import type { JobRun } from '@/lib/api/types'
import * as api from '@/lib/api/api'
import {
    channelLabel,
    fileName,
    formatBitRate,
    formatBytes,
    formatDuration,
    shownOf,
    trackDetail
} from '@/lib/previews'
import { mountWithApp, problem } from './helpers'
import { previewFixture } from './pipelineFixtures'

vi.mock('@/lib/api/api')

describe('preview formatters', () => {
    it('takes the file name from a path', () => {
        expect(fileName('/videos/a.mkv')).toBe('a.mkv')
        expect(fileName('a.mkv')).toBe('a.mkv')
    })

    it('formats sizes with SI units', () => {
        expect(formatBytes(0)).toBe('0 B')
        expect(formatBytes(999)).toBe('999 B')
        expect(formatBytes(1500)).toBe('1.5 KB')
        expect(formatBytes(900_000_000)).toBe('900 MB')
        expect(formatBytes(5_832_000_000)).toBe('5.8 GB')
    })

    it('formats lengths as m:ss or h:mm:ss', () => {
        expect(formatDuration(0)).toBe('0:00')
        expect(formatDuration(65.4)).toBe('1:05')
        expect(formatDuration(5400)).toBe('1:30:00')
    })

    it('formats bit rates', () => {
        expect(formatBitRate(undefined)).toBe('-')
        expect(formatBitRate(0)).toBe('-')
        expect(formatBitRate(800)).toBe('800 bps')
        expect(formatBitRate(192_000)).toBe('192 kbps')
        expect(formatBitRate(8_000_000)).toBe('8 Mbps')
        expect(formatBitRate(5_440_000)).toBe('5.4 Mbps')
    })

    it('names channel layouts', () => {
        expect([1, 2, 6, 8, 3].map(channelLabel)).toEqual(['mono', 'stereo', '5.1', '7.1', '3 ch'])
    })

    it('describes a track by its kind', () => {
        const [video, audio, , subtitle] = previewFixture().inputs[0].media.tracks
        expect(trackDetail(video)).toBe('1920×1080 · 23.976 fps')
        expect(trackDetail(audio)).toBe('stereo · 48 kHz')
        expect(trackDetail(subtitle)).toBe('')
    })

    it('says how much of a cut list is shown', () => {
        expect(shownOf(2, 2)).toBe('')
        expect(shownOf(1000, 1500)).toBe('showing 1000 of 1500')
    })
})

const running: JobRun = {
    id: 'v1',
    job: 'pipeline-preview',
    pipelineId: 'p1',
    status: 'running',
    queuedAt: '2026-12-01T10:00:00Z',
    startedAt: '2026-12-01T10:00:01Z'
}
const complete: JobRun = { ...running, status: 'complete', endedAt: '2026-12-01T10:00:02Z' }

const Host = defineComponent({
    render: () => [
        h(PipelinePreviewDialog, {
            pipelineId: 'p1',
            runId: 'v1',
            title: 'Example',
            visible: true
        }),
        h(Toast)
    ]
})

function mountDialog() {
    return mountWithApp(Host)
}

const $ = (sel: string) => document.body.querySelector<HTMLElement>(sel)
const $$ = (sel: string) => Array.from(document.body.querySelectorAll<HTMLElement>(sel))
const squash = (s: string | null | undefined) => (s ?? '').replace(/\s+/g, ' ').trim()
const text = (sel: string) => squash($(sel)?.textContent)
/** The texts of the elements matching `part` inside `sel`, e.g. a row's cells. */
const parts = (sel: string, part: string) =>
    Array.from($(sel)?.querySelectorAll(part) ?? []).map((e) => squash(e.textContent))

async function click(sel: string) {
    $(sel)!.click()
    await flushPromises()
}

describe('Pipeline preview dialog', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        // setTimeout too: a query's retry waits on it.
        vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval'] })
    })
    afterEach(() => vi.useRealTimers())

    it('polls the run each second until it ends, then shows what it found', async () => {
        vi.mocked(api.getJobRun)
            .mockResolvedValueOnce({ ...running, status: 'waiting' })
            .mockResolvedValueOnce(running)
            .mockResolvedValue(complete)
        vi.mocked(api.getPipelinePreview).mockResolvedValue(previewFixture())
        await mountDialog()
        expect(document.body.textContent).toContain('Preview: Example')
        expect(text('[data-test="preview-waiting"]')).toBe('Preparing preview…')
        expect(text('[data-test="preview-run"]')).toContain('queued')
        expect(api.getPipelinePreview).not.toHaveBeenCalled()

        await vi.advanceTimersByTimeAsync(1000)
        await flushPromises()
        expect(text('[data-test="preview-run"]')).toContain('running')
        expect(api.getPipelinePreview).not.toHaveBeenCalled()

        await vi.advanceTimersByTimeAsync(1000)
        await flushPromises()
        expect(api.getPipelinePreview).toHaveBeenCalledWith('p1', 'v1', expect.anything())
        expect($('[data-test="preview-waiting"]')).toBeNull()
        expect($('[data-test="preview-cancel"]')).toBeNull()

        const calls = vi.mocked(api.getJobRun).mock.calls.length
        await vi.advanceTimersByTimeAsync(3000)
        expect(api.getJobRun).toHaveBeenCalledTimes(calls)
        expect(api.getPipelinePreview).toHaveBeenCalledTimes(1)
    })

    it('shows the inputs on the left and the outputs on the right', async () => {
        vi.mocked(api.getJobRun).mockResolvedValue(complete)
        vi.mocked(api.getPipelinePreview).mockResolvedValue(previewFixture())
        await mountDialog()
        expect(text('[data-test="preview-inputs"] h3')).toBe('Inputs 2')
        expect($$('[data-test="preview-inputs"] button')).toHaveLength(2)
        expect(parts('[data-test="preview-input-0"]', 'span')).toEqual(['a.mkv', 'mkv · 5.8 GB'])
        expect(parts('[data-test="preview-input-1"]', 'span')).toEqual(['b.mkv', 'mkv · 1.5 GB'])
        expect(text('[data-test="preview-outputs"] h3')).toBe('Outputs 2')
        expect(parts('[data-test="preview-output-0"]', 'span')).toEqual(['b.mp4', 'mp4 · 900 MB'])
        expect($('[data-test="preview-details"]')).toBeNull()
    })

    it('shows a file’s tracks on click and points at the input an output comes from', async () => {
        vi.mocked(api.getJobRun).mockResolvedValue(complete)
        vi.mocked(api.getPipelinePreview).mockResolvedValue(previewFixture())
        await mountDialog()
        await click('[data-test="preview-output-1"]')
        expect($('[data-test="preview-output-1"]')!.getAttribute('aria-pressed')).toBe('true')
        expect(text('[data-test="preview-details"] h3')).toBe('/out/a.mp4')
        expect(text('[data-test="preview-source"]')).toBe('From /videos/a.mkv')
        const details = text('[data-test="preview-details"]')
        expect(details).toContain('1:30:00')
        expect(details).toContain('3.7 GB')
        expect(details).toContain('5.4 Mbps')
        const cells = (index: number) => parts(`[data-test="preview-track-${index}"]`, 'td')
        expect(cells(0)).toEqual(['0', 'Video', 'hevc', '-', '1920×1080 · 23.976 fps', '4.8 Mbps'])
        expect(cells(2)).toEqual(['2', 'Audio', 'ac3', 'spa', '5.1 · 48 kHz', '448 kbps'])
        expect(cells(3)).toEqual(['3', 'Subtitle', 'mov_text', 'eng', '-', '-'])
        // the output's input is marked, the other one is not
        expect($('[data-test="preview-input-0"]')!.classList.contains('related')).toBe(true)
        expect($('[data-test="preview-input-1"]')!.classList.contains('related')).toBe(false)

        await click('[data-test="preview-input-1"]')
        expect(text('[data-test="preview-details"] h3')).toBe('/videos/b.mkv')
        expect($('[data-test="preview-source"]')).toBeNull()
        expect(text('[data-test="preview-track-0"]')).toContain('h264')
        expect($('[data-test="preview-output-0"]')!.classList.contains('related')).toBe(true)

        await click('[data-test="preview-input-1"]')
        expect($('[data-test="preview-details"]')).toBeNull()
    })

    it('says how many files a cut list shows', async () => {
        vi.mocked(api.getJobRun).mockResolvedValue(complete)
        vi.mocked(api.getPipelinePreview).mockResolvedValue(
            previewFixture({ inputsTotal: 1500, truncated: true })
        )
        await mountDialog()
        expect(text('[data-test="preview-inputs"] h3')).toBe('Inputs showing 2 of 1500')
        expect(text('[data-test="preview-outputs"] h3')).toBe('Outputs 2')
    })

    it('shows a failed preview’s error, its item errors and what it found', async () => {
        vi.mocked(api.getJobRun).mockResolvedValue({ ...complete, status: 'failed' })
        vi.mocked(api.getPipelinePreview).mockResolvedValue(
            previewFixture({
                status: 'failed',
                error: 'folder /videos: no such folder',
                outputs: [],
                outputsTotal: 0,
                errors: [{ source: 'load', item: 1, node: 'high', message: 'unreadable file' }]
            })
        )
        await mountDialog()
        expect(text('[data-test="preview-failed"]')).toContain(
            'The preview failed: folder /videos: no such folder'
        )
        expect(text('[data-test="preview-item-errors"]')).toBe('high (item 2): unreadable file')
        expect($$('[data-test="preview-inputs"] button')).toHaveLength(2)
        expect(text('[data-test="preview-outputs"]')).toContain('No files would be written.')
    })

    it('says the preview did not complete when its run ended without one', async () => {
        vi.mocked(api.getJobRun).mockResolvedValue({ ...complete, status: 'canceled' })
        vi.mocked(api.getPipelinePreview).mockRejectedValue(problem(404))
        await mountDialog()
        await vi.advanceTimersByTimeAsync(5000)
        // a 404 is an answer: not retried
        expect(api.getPipelinePreview).toHaveBeenCalledTimes(1)
        const note = text('[data-test="preview-not-found"]')
        expect(note).toContain('The preview did not complete (run canceled)')
        expect(note).toContain('Settings → Jobs → Runs')
        expect($('[data-test="preview-not-found"] a')!.getAttribute('href')).toBe(
            '/settings/jobs?tab=runs'
        )
    })

    it('shows why the preview could not be read, after one retry', async () => {
        vi.mocked(api.getJobRun).mockResolvedValue(complete)
        vi.mocked(api.getPipelinePreview).mockRejectedValue(
            problem(500, { detail: 'database is locked' })
        )
        await mountDialog()
        expect($('[data-test="preview-error"]')).toBeNull()
        await vi.advanceTimersByTimeAsync(5000)
        await flushPromises()
        expect(api.getPipelinePreview).toHaveBeenCalledTimes(2)
        expect(text('[data-test="preview-error"]')).toBe('database is locked')
    })

    it('cancels the run while it is waiting or running', async () => {
        vi.mocked(api.getJobRun)
            .mockResolvedValueOnce(running)
            .mockResolvedValue({ ...complete, status: 'canceled' })
        vi.mocked(api.cancelJobRun).mockResolvedValue(undefined)
        vi.mocked(api.getPipelinePreview).mockRejectedValue(problem(404))
        await mountDialog()
        await click('[data-test="preview-cancel"]')
        expect(api.cancelJobRun).toHaveBeenCalledWith('v1')
        // the cancel refetches the run, which has ended
        expect($('[data-test="preview-cancel"]')).toBeNull()
        expect($('[data-test="preview-not-found"]')).not.toBeNull()
    })

    it('keeps polling a stopping run and reads the preview only once it ended', async () => {
        vi.mocked(api.getJobRun)
            .mockResolvedValueOnce({ ...running, status: 'cancel_error' })
            .mockResolvedValueOnce({ ...running, status: 'cancel_error' })
            .mockResolvedValue({ ...complete, status: 'canceled' })
        vi.mocked(api.getPipelinePreview).mockResolvedValue({
            ...previewFixture(),
            status: 'canceled'
        })
        await mountDialog()
        expect(text('[data-test="preview-run"]')).toContain('stopping')
        expect(text('[data-test="preview-waiting"]')).toBe('Stopping the preview…')
        expect(api.getPipelinePreview).not.toHaveBeenCalled()

        await vi.advanceTimersByTimeAsync(1000)
        await flushPromises()
        expect(api.getPipelinePreview).not.toHaveBeenCalled()

        await vi.advanceTimersByTimeAsync(1000)
        await flushPromises()
        expect(api.getPipelinePreview).toHaveBeenCalledTimes(1)
        expect($('[data-test="preview-canceled"]')).not.toBeNull()
    })

    it('says so when the cancel fails', async () => {
        vi.mocked(api.getJobRun).mockResolvedValue(running)
        vi.mocked(api.cancelJobRun).mockRejectedValue(problem(500, { detail: 'boom' }))
        await mountDialog()
        await click('[data-test="preview-cancel"]')
        expect(api.cancelJobRun).toHaveBeenCalledWith('v1')
        expect(document.body.textContent).toContain('The preview could not be canceled')
        expect(document.body.textContent).toContain('boom')
        expect($('[data-test="preview-cancel"]')).not.toBeNull()
    })
})
