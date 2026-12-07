import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { defineComponent, h, ref } from 'vue'
import JobRunLogDialog from '@/components/jobs/JobRunLogDialog.vue'
import PipelinePreviewResult from '@/components/pipelines/PipelinePreviewResult.vue'
import type { JobRun, MediaInfo } from '@/lib/api/types'
import * as api from '@/lib/api/api'
import {
    channelLabel,
    fileName,
    formatBitRate,
    formatBytes,
    formatDuration,
    shownOf,
    trackDetail,
    unknownMedia
} from '@/lib/previews'
import { mountWithApp, problem } from './helpers'
import { previewFixture } from './pipelineFixtures'

vi.mock('@/lib/api/api')

// What a preview knows of a file whose probe failed: nothing.
const noMedia: MediaInfo = {
    container: '',
    durationSeconds: 0,
    sizeBytes: 0,
    bitRate: 0,
    tracks: []
}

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

    it('tells a file whose media is unknown', () => {
        expect(unknownMedia(noMedia)).toBe(true)
        expect(unknownMedia(previewFixture().inputs[0].media)).toBe(false)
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

// The run as its parent (a runs list that polls) hands it down.
const shownRun = ref<JobRun>(complete)

const Host = defineComponent({
    render: () => h(PipelinePreviewResult, { run: shownRun.value })
})

// Attached, so the document queries below find it as they find a dialog.
function mountResult(run: JobRun = complete) {
    shownRun.value = run
    return mountWithApp(Host, {}, { attachTo: document.body })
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

describe('Pipeline preview result', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        // setTimeout too: a query's retry waits on it.
        vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval'] })
    })
    afterEach(() => vi.useRealTimers())

    it('waits for the run to end, then reads what it found once', async () => {
        vi.mocked(api.getPipelinePreview).mockResolvedValue(previewFixture())
        await mountResult({ ...running, status: 'waiting' })
        expect(text('[data-test="preview-waiting"]')).toBe('Preparing preview…')
        expect(api.getPipelinePreview).not.toHaveBeenCalled()

        shownRun.value = running
        await flushPromises()
        expect(api.getPipelinePreview).not.toHaveBeenCalled()

        shownRun.value = complete
        await flushPromises()
        expect(api.getPipelinePreview).toHaveBeenCalledWith('p1', 'v1', expect.anything())
        expect($('[data-test="preview-waiting"]')).toBeNull()
        expect($('[data-test="preview-inputs"]')).not.toBeNull()

        await vi.advanceTimersByTimeAsync(5000)
        expect(api.getPipelinePreview).toHaveBeenCalledTimes(1)
    })

    it('says a stopping run is being stopped and reads the preview only once it ended', async () => {
        vi.mocked(api.getPipelinePreview).mockResolvedValue({
            ...previewFixture(),
            status: 'canceled'
        })
        await mountResult({ ...running, status: 'cancel_error' })
        expect(text('[data-test="preview-waiting"]')).toBe('Stopping the preview…')
        expect(api.getPipelinePreview).not.toHaveBeenCalled()

        shownRun.value = { ...complete, status: 'canceled' }
        await flushPromises()
        expect(api.getPipelinePreview).toHaveBeenCalledTimes(1)
        expect(text('[data-test="preview-canceled"]')).toContain('The preview was canceled')
    })

    it('says a preview writes no files', async () => {
        vi.mocked(api.getPipelinePreview).mockResolvedValue(previewFixture())
        await mountResult()
        expect(text('[data-test="preview"]')).toContain('A preview writes no files.')
    })

    it('shows the inputs on the left and the outputs on the right', async () => {
        vi.mocked(api.getPipelinePreview).mockResolvedValue(previewFixture())
        await mountResult()
        expect(text('[data-test="preview-inputs"] h3')).toBe('Inputs 2')
        expect($$('[data-test="preview-inputs"] button')).toHaveLength(2)
        expect(parts('[data-test="preview-input-0"]', 'span')).toEqual(['a.mkv', 'mkv · 5.8 GB'])
        expect(parts('[data-test="preview-input-1"]', 'span')).toEqual(['b.mkv', 'mkv · 1.5 GB'])
        expect(text('[data-test="preview-outputs"] h3')).toBe('Outputs 2')
        expect(parts('[data-test="preview-output-0"]', 'span')).toEqual(['b.mp4', 'mp4 · 900 MB'])
        expect($('[data-test="preview-details"]')).toBeNull()
    })

    it('shows a file’s tracks on click and points at the input an output comes from', async () => {
        vi.mocked(api.getPipelinePreview).mockResolvedValue(previewFixture())
        await mountResult()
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
        vi.mocked(api.getPipelinePreview).mockResolvedValue(
            previewFixture({ inputsTotal: 1500, truncated: true })
        )
        await mountResult()
        expect(text('[data-test="preview-inputs"] h3')).toBe('Inputs showing 2 of 1500')
        expect(text('[data-test="preview-outputs"] h3')).toBe('Outputs 2')
    })

    it('shows a failed preview’s error, its item errors and what it found', async () => {
        vi.mocked(api.getPipelinePreview).mockResolvedValue(
            previewFixture({
                status: 'failed',
                error: 'folder /videos: no such folder',
                outputs: [],
                outputsTotal: 0,
                errors: [
                    {
                        source: 'load',
                        item: 1,
                        node: 'high',
                        message: 'unreadable file',
                        handled: false
                    }
                ]
            })
        )
        await mountResult({ ...complete, status: 'failed' })
        expect(text('[data-test="preview-failed"]')).toContain(
            'The preview failed: folder /videos: no such folder'
        )
        expect(text('[data-test="preview-item-errors"]')).toBe('high (item 2): unreadable file')
        expect($$('[data-test="preview-inputs"] button')).toHaveLength(2)
        expect(text('[data-test="preview-outputs"]')).toContain('No files would be written.')
    })

    it('marks an item error sent to the error output', async () => {
        vi.mocked(api.getPipelinePreview).mockResolvedValue(
            previewFixture({
                errors: [
                    {
                        source: 'load',
                        item: 0,
                        node: 'load',
                        message: 'ffprobe /v/broken.mkv: invalid data found when processing input',
                        handled: true
                    },
                    {
                        source: 'load',
                        item: 1,
                        node: 'high',
                        message: 'unreadable file',
                        handled: false
                    }
                ]
            })
        )
        await mountResult()
        const items = $$('[data-test="preview-item-errors"] li').map((li) => squash(li.textContent))
        expect(items).toHaveLength(2)
        expect(items[0]).toContain('(sent to error output)')
        expect(items[1]).toBe('high (item 2): unreadable file')
    })

    it('says an input with unknown media is unknown', async () => {
        vi.mocked(api.getPipelinePreview).mockResolvedValue(
            previewFixture({ inputs: [{ path: '/videos/broken.mkv', media: noMedia }] })
        )
        await mountResult()
        expect(text('[data-test="preview-input-0"] .file-meta')).toBe('media unknown')

        await click('[data-test="preview-input-0"]')
        expect(text('[data-test="preview-media-unknown"]')).toBe(
            "Nothing is known about this file's media."
        )
        expect($('[data-test="preview-details"] dl.summary')).toBeNull()
        expect(text('[data-test="preview-tracks"] tbody')).toBe('No tracks.')
    })

    it('says a preview that ended before it started has no result, and does not ask for it', async () => {
        vi.mocked(api.getPipelinePreview).mockResolvedValue(previewFixture())
        await mountResult({ ...complete, status: 'canceled', startedAt: undefined })
        await vi.advanceTimersByTimeAsync(5000)
        expect(text('[data-test="preview-not-started"]')).toBe(
            'This preview did not start, so it has no result.'
        )
        expect($('[data-test="preview-waiting"]')).toBeNull()
        expect(api.getPipelinePreview).not.toHaveBeenCalled()
    })

    it('says the result is no longer kept when the server has none', async () => {
        vi.mocked(api.getPipelinePreview).mockRejectedValue(problem(404))
        // a run that started, so it had a result
        await mountResult({ ...complete, status: 'canceled' })
        await vi.advanceTimersByTimeAsync(5000)
        // a 404 is an answer: not retried
        expect(api.getPipelinePreview).toHaveBeenCalledTimes(1)
        expect(text('[data-test="preview-not-found"]')).toBe(
            "This preview's result is no longer kept; see the log."
        )
    })

    it('shows why the preview could not be read, after one retry', async () => {
        vi.mocked(api.getPipelinePreview).mockRejectedValue(
            problem(500, { detail: 'database is locked' })
        )
        await mountResult()
        expect($('[data-test="preview-error"]')).toBeNull()
        await vi.advanceTimersByTimeAsync(5000)
        await flushPromises()
        expect(api.getPipelinePreview).toHaveBeenCalledTimes(2)
        expect(text('[data-test="preview-error"]')).toBe('database is locked')
    })
})

describe('Run dialog of a preview run', () => {
    const dialogRun = ref<JobRun>(complete)
    // The dialog's v-model, as a runs list holds it.
    const dialogVisible = ref(true)
    const dialogNotice = ref<string | undefined>(undefined)
    const DialogHost = defineComponent({
        render: () =>
            h(JobRunLogDialog, {
                run: dialogRun.value,
                title: 'Example',
                notice: dialogNotice.value,
                visible: dialogVisible.value,
                'onUpdate:visible': (v: boolean) => (dialogVisible.value = v)
            })
    })
    /** The tab PrimeVue marks as selected in the dialog. */
    const activeTab = () =>
        $('[role="dialog"] [role="tab"][aria-selected="true"]')?.getAttribute('data-test')

    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        dialogVisible.value = true
        dialogNotice.value = undefined
        vi.mocked(api.getPipelinePreview).mockResolvedValue(previewFixture())
        vi.mocked(api.getJobRunLog).mockResolvedValue('found /videos/a.mkv\n')
    })

    it('opens on the Result tab, with what the preview found', async () => {
        dialogRun.value = complete
        await mountWithApp(DialogHost)
        expect(activeTab()).toBe('run-tab-result')
        expect($('[data-test="preview-inputs"]')).not.toBeNull()
        expect($('[data-test="run-log"]')).toBeNull()
        // the log is read only once its tab is open
        expect(api.getJobRunLog).not.toHaveBeenCalled()
    })

    it('shows the run’s log on the Log tab', async () => {
        dialogRun.value = complete
        await mountWithApp(DialogHost)
        await click('[data-test="run-tab-log"]')
        expect(activeTab()).toBe('run-tab-log')
        expect(text('[data-test="run-log"]')).toBe('found /videos/a.mkv')
        expect($('[data-test="preview-inputs"]')).toBeNull()
    })

    it('has no tabs for a run that is not a preview', async () => {
        dialogRun.value = { ...complete, id: 'r1', job: 'pipeline' }
        await mountWithApp(DialogHost)
        expect($('[role="dialog"] [role="tab"]')).toBeNull()
        expect(text('[data-test="run-log"]')).toBe('found /videos/a.mkv')
        expect(api.getPipelinePreview).not.toHaveBeenCalled()
    })

    it('goes back to the Result tab for the next preview run', async () => {
        dialogRun.value = complete
        await mountWithApp(DialogHost)
        await click('[data-test="run-tab-log"]')
        dialogRun.value = { ...complete, id: 'v2' }
        await flushPromises()
        expect(activeTab()).toBe('run-tab-result')
        expect(api.getPipelinePreview).toHaveBeenCalledWith('p1', 'v2', expect.anything())
    })

    it('shows a notice above the run only when one is given', async () => {
        dialogRun.value = running
        await mountWithApp(DialogHost)
        expect($('[data-test="run-notice"]')).toBeNull()
        dialogNotice.value = 'This pipeline no longer exists.'
        await flushPromises()
        expect(text('[role="dialog"] [data-test="run-notice"]')).toBe(
            'This pipeline no longer exists.'
        )
        expect(text('[data-test="run-log-meta"] .p-tag')).toBe('running')
        expect(text('[data-test="preview-waiting"]')).toContain('Preparing preview…')
    })

    it('goes back to the Result tab when the same run is opened again', async () => {
        dialogRun.value = complete
        await mountWithApp(DialogHost)
        await click('[data-test="run-tab-log"]')
        expect(activeTab()).toBe('run-tab-log')

        await click('[role="dialog"] button[aria-label="Close"]')
        expect(dialogVisible.value).toBe(false)
        expect($('[role="dialog"]')).toBeNull()

        dialogVisible.value = true
        await flushPromises()
        expect(activeTab()).toBe('run-tab-result')
    })
})
