import { beforeEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '@/lib/api/client'
import { getPipelinePreview, previewPipeline } from '@/lib/api/api'
import type { JobRun, PipelinePreview } from '@/lib/api/types'

vi.mock('@/lib/api/client', () => ({ apiClient: { get: vi.fn(), post: vi.fn() } }))

const run: JobRun = {
    id: 'v1',
    job: 'pipeline-preview',
    pipelineId: 'p/1',
    status: 'waiting',
    queuedAt: '2026-12-01T10:00:00Z'
}

const preview: PipelinePreview = {
    runId: 'v1',
    pipelineId: 'p/1',
    status: 'complete',
    createdAt: '2026-12-01T10:00:01Z',
    inputs: [
        {
            path: '/videos/a.mkv',
            media: {
                container: 'mkv',
                durationSeconds: 60,
                sizeBytes: 1000,
                bitRate: 8000000,
                tracks: [{ index: 0, kind: 'video', codec: 'h264', width: 1920, height: 1080 }]
            }
        }
    ],
    outputs: [],
    inputsTotal: 1,
    outputsTotal: 0,
    truncated: false,
    errors: []
}

describe('preview API', () => {
    beforeEach(() => vi.resetAllMocks())

    it('queues a preview with the property values', async () => {
        vi.mocked(apiClient.post).mockResolvedValue({ status: 202, data: run })
        expect(await previewPipeline('p/1', { in: '/videos' })).toEqual({ run, reused: false })
        expect(apiClient.post).toHaveBeenCalledWith('/pipelines/p%2F1/previews', {
            properties: { in: '/videos' }
        })
    })

    it('reports a 200 as the preview already in flight', async () => {
        vi.mocked(apiClient.post).mockResolvedValue({ status: 200, data: run })
        expect(await previewPipeline('p/1', {})).toEqual({ run, reused: true })
    })

    it('reads a preview by its run', async () => {
        vi.mocked(apiClient.get).mockResolvedValue({ status: 200, data: preview })
        expect(await getPipelinePreview('p/1', 'v/1')).toEqual(preview)
        expect(apiClient.get).toHaveBeenCalledWith('/pipelines/p%2F1/previews/v%2F1', {
            signal: undefined
        })
    })
})
