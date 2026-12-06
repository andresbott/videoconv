import { apiClient } from './client'
import type {
    DirectoryListing,
    Graph,
    Info,
    Job,
    JobRun,
    JobSchedule,
    JobScheduleInput,
    JobSchedulePatch,
    NodeType,
    Pipeline,
    PipelineDefaultsInput,
    PipelineInput,
    PipelineListItem,
    PipelinePreview,
    PipelineValidation,
    PipelineValidationInput,
    Profile,
    ProfileInput
} from './types'

export async function getInfo(): Promise<Info> {
    return (await apiClient.get<Info>('/info')).data
}

export async function listJobs(): Promise<Job[]> {
    return (await apiClient.get<{ items: Job[] }>('/jobs')).data.items
}

// Queues a run of the job. reused is true when the job
// already had one waiting or running: the server answers 200 with it, not 202.
export async function runJob(name: string): Promise<{ run: JobRun; reused: boolean }> {
    const res = await apiClient.post<JobRun>(`/jobs/${encodeURIComponent(name)}/runs`)
    return { run: res.data, reused: res.status === 200 }
}

export async function listJobRuns(signal?: AbortSignal): Promise<JobRun[]> {
    return (await apiClient.get<{ items: JobRun[] }>('/job-runs', { signal })).data.items
}

export async function getJobRun(id: string): Promise<JobRun> {
    return (await apiClient.get<JobRun>(`/job-runs/${encodeURIComponent(id)}`)).data
}

export async function cancelJobRun(id: string): Promise<void> {
    await apiClient.post(`/job-runs/${encodeURIComponent(id)}/cancel`)
}

// The last lines of a run's log as plain text (the server caps tail at 1000).
export async function getJobRunLog(id: string, tail?: number): Promise<string> {
    const params = tail ? { tail } : undefined
    const res = await apiClient.get<string>(`/job-runs/${encodeURIComponent(id)}/log`, {
        params,
        responseType: 'text'
    })
    return res.data ?? ''
}

function schedulesPath(jobName: string) {
    return `/jobs/${encodeURIComponent(jobName)}/schedules`
}

export async function createJobSchedule(
    jobName: string,
    input: JobScheduleInput
): Promise<JobSchedule> {
    return (await apiClient.post<JobSchedule>(schedulesPath(jobName), input)).data
}

export async function updateJobSchedule(
    jobName: string,
    id: string,
    patch: JobSchedulePatch
): Promise<JobSchedule> {
    return (
        await apiClient.patch<JobSchedule>(
            `${schedulesPath(jobName)}/${encodeURIComponent(id)}`,
            patch
        )
    ).data
}

export async function deleteJobSchedule(jobName: string, id: string): Promise<void> {
    await apiClient.delete(`${schedulesPath(jobName)}/${encodeURIComponent(id)}`)
}

export async function listProfiles(): Promise<Profile[]> {
    return (await apiClient.get<{ items: Profile[] }>('/profiles')).data.items
}

export async function createProfile(input: ProfileInput): Promise<Profile> {
    return (await apiClient.post<Profile>('/profiles', input)).data
}

// Replaces every setting of the profile.
export async function updateProfile(id: string, input: ProfileInput): Promise<Profile> {
    return (await apiClient.put<Profile>(`/profiles/${encodeURIComponent(id)}`, input)).data
}

export async function deleteProfile(id: string): Promise<void> {
    await apiClient.delete(`/profiles/${encodeURIComponent(id)}`)
}

export async function listPipelines(): Promise<PipelineListItem[]> {
    return (await apiClient.get<{ items: PipelineListItem[] }>('/pipelines')).data.items
}

export async function getPipeline(id: string): Promise<Pipeline> {
    return (await apiClient.get<Pipeline>(`/pipelines/${encodeURIComponent(id)}`)).data
}

// A missing graph creates an empty one.
export async function createPipeline(input: PipelineInput): Promise<Pipeline> {
    return (await apiClient.post<Pipeline>('/pipelines', input)).data
}

// Replaces the pipeline; the graph is required.
export async function updatePipeline(id: string, input: PipelineInput): Promise<Pipeline> {
    return (await apiClient.put<Pipeline>(`/pipelines/${encodeURIComponent(id)}`, input)).data
}

// Checks a graph as saving would and stores nothing: the rules it breaks come
// back as problems; a broken document shape is a 422.
export async function validatePipelineGraph(
    graph: Graph,
    signal?: AbortSignal
): Promise<PipelineValidation> {
    const body: PipelineValidationInput = { graph }
    return (await apiClient.post<PipelineValidation>('/pipeline-validations', body, { signal }))
        .data
}

export async function deletePipeline(id: string): Promise<void> {
    await apiClient.delete(`/pipelines/${encodeURIComponent(id)}`)
}

// Queues a run of the pipeline with property values by name. reused is true
// when the pipeline already had one waiting or running (200, not 202).
export async function runPipeline(
    id: string,
    properties: Record<string, unknown>
): Promise<{ run: JobRun; reused: boolean }> {
    const res = await apiClient.post<JobRun>(`/pipelines/${encodeURIComponent(id)}/runs`, {
        properties
    })
    return { run: res.data, reused: res.status === 200 }
}

// Queues a preview (a dry run that writes nothing) of the pipeline with
// property values by name, checked like runPipeline's. reused is true when the
// pipeline already had a preview waiting or running (200, not 202); a real run
// does not count.
export async function previewPipeline(
    id: string,
    properties: Record<string, unknown>
): Promise<{ run: JobRun; reused: boolean }> {
    const res = await apiClient.post<JobRun>(`/pipelines/${encodeURIComponent(id)}/previews`, {
        properties
    })
    return { run: res.data, reused: res.status === 200 }
}

// What the preview run found; a 404 until the preview has been stored (at its
// end, possibly before its run shows as ended), and for a run that ended before
// previewing anything.
export async function getPipelinePreview(
    id: string,
    runId: string,
    signal?: AbortSignal
): Promise<PipelinePreview> {
    const path = `/pipelines/${encodeURIComponent(id)}/previews/${encodeURIComponent(runId)}`
    return (await apiClient.get<PipelinePreview>(path, { signal })).data
}

// Stores new defaults of the named properties (null removes one); the others
// keep theirs.
export async function setPipelineDefaults(
    id: string,
    properties: PipelineDefaultsInput['properties']
): Promise<void> {
    const body: PipelineDefaultsInput = { properties }
    await apiClient.patch(`/pipelines/${encodeURIComponent(id)}/defaults`, body)
}

// setPipelineDefaults for a page being unloaded: the browser drops an axios
// (XHR) request then, but finishes a fetch with keepalive. A failure throws an
// axios-shaped error, so apiError.ts reads it like any other.
export async function setPipelineDefaultsKeepalive(
    id: string,
    properties: PipelineDefaultsInput['properties']
): Promise<void> {
    const body: PipelineDefaultsInput = { properties }
    const res = await fetch(
        `${apiClient.defaults.baseURL ?? ''}/pipelines/${encodeURIComponent(id)}/defaults`,
        {
            method: 'PATCH',
            keepalive: true,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body)
        }
    )
    if (res.ok) return
    const data: unknown = await res.json().catch(() => undefined)
    throw Object.assign(new Error(`status ${res.status}`), {
        response: { status: res.status, data }
    })
}

export async function listPipelineRuns(id: string, signal?: AbortSignal): Promise<JobRun[]> {
    const path = `/pipelines/${encodeURIComponent(id)}/runs`
    return (await apiClient.get<{ items: JobRun[] }>(path, { signal })).data.items
}

function pipelineSchedulesPath(id: string) {
    return `/pipelines/${encodeURIComponent(id)}/schedules`
}

// A pipeline's schedules, oldest first. Each fire runs the pipeline with its
// stored defaults.
export async function listPipelineSchedules(id: string): Promise<JobSchedule[]> {
    return (await apiClient.get<{ items: JobSchedule[] }>(pipelineSchedulesPath(id))).data.items
}

export async function createPipelineSchedule(
    id: string,
    input: JobScheduleInput
): Promise<JobSchedule> {
    return (await apiClient.post<JobSchedule>(pipelineSchedulesPath(id), input)).data
}

export async function updatePipelineSchedule(
    id: string,
    scheduleId: string,
    patch: JobSchedulePatch
): Promise<JobSchedule> {
    return (
        await apiClient.patch<JobSchedule>(
            `${pipelineSchedulesPath(id)}/${encodeURIComponent(scheduleId)}`,
            patch
        )
    ).data
}

export async function deletePipelineSchedule(id: string, scheduleId: string): Promise<void> {
    await apiClient.delete(`${pipelineSchedulesPath(id)}/${encodeURIComponent(scheduleId)}`)
}

export async function listNodeTypes(): Promise<NodeType[]> {
    return (await apiClient.get<{ items: NodeType[] }>('/pipeline-node-types')).data.items
}

// The subfolders of a server folder, inside the configured roots; '' lists the
// roots. hidden includes the folders whose name starts with a dot.
export async function listDirectories(path: string, hidden = false): Promise<DirectoryListing> {
    const params: Record<string, string> = {}
    if (path) params.path = path
    if (hidden) params.hidden = 'true'
    return (await apiClient.get<DirectoryListing>('/fs/directories', { params })).data
}
