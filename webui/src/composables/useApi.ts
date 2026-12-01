import { computed, type MaybeRefOrGetter, toValue } from 'vue'
import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/vue-query'
import {
    cancelJobRun,
    createJobSchedule,
    createPipeline,
    createProfile,
    deleteJobSchedule,
    deletePipeline,
    deleteProfile,
    getInfo,
    getJobRunLog,
    getPipeline,
    listDirectories,
    listJobRuns,
    listJobs,
    listNodeTypes,
    listPipelineRuns,
    listPipelines,
    listProfiles,
    runJob,
    runPipeline,
    setPipelineDefaults,
    setPipelineDefaultsKeepalive,
    updateJobSchedule,
    updatePipeline,
    updateProfile
} from '@/lib/api/api'
import type {
    JobScheduleInput,
    JobSchedulePatch,
    Pipeline,
    PipelineDefaultsInput,
    PipelineInput,
    ProfileInput
} from '@/lib/api/types'
import { apiErrorStatus } from '@/lib/apiError'
import { hasActiveRuns, isActiveStatus } from '@/lib/jobs'

// How often the runs are refetched while one is active, and a run's open log.
const JOB_RUNS_POLL_MS = 1000
// How often the runs and the pipelines are refetched while no run is active,
// so a run started elsewhere (another tab, the CLI, a schedule) shows up:
// refetchOnWindowFocus is off.
const IDLE_POLL_MS = 15000
const JOB_LOG_POLL_MS = 2000

// Query keys in one place, so a mutation invalidates exactly what it changed.
export const queryKeys = {
    info: ['info'] as const,
    // Every jobs key starts with 'jobs': the job list itself, the runs under
    // 'runs', and each run's log under the run.
    jobs: ['jobs'] as const,
    jobRuns: ['jobs', 'runs'] as const,
    jobRunLog: (id: string) => ['jobs', 'runs', id, 'log'] as const,
    // A pipeline's runs sit under the runs key, so a cancel refetches them too.
    pipelineRuns: (id: string) => ['jobs', 'runs', 'pipeline', id] as const,
    profiles: ['profiles'] as const,
    // A pipeline sits under the list key, so invalidating the list covers it.
    pipelines: ['pipelines'] as const,
    pipeline: (id: string) => ['pipelines', id] as const,
    nodeTypes: ['pipeline-node-types'] as const,
    // The server's folders, by path and whether dot-folders are included.
    directories: (path: string, hidden: boolean) => ['fs', 'directories', path, hidden] as const
}

export function useInfo() {
    return useQuery({ queryKey: queryKeys.info, queryFn: getInfo, staleTime: Infinity })
}

// The jobs the server defines, with the schedules of each. A schedule
// change invalidates it.
export function useJobs() {
    return useQuery({ queryKey: queryKeys.jobs, queryFn: listJobs })
}

// The runs, polled every second while one of them is waiting or running, and
// every 15 seconds otherwise, so a run started elsewhere shows up.
export function useJobRuns() {
    return useQuery({
        queryKey: queryKeys.jobRuns,
        queryFn: ({ signal }) => listJobRuns(signal),
        refetchInterval: (query) =>
            hasActiveRuns(query.state.data) ? JOB_RUNS_POLL_MS : IDLE_POLL_MS,
        refetchIntervalInBackground: false
    })
}

// A run's log, polled while `enabled` (the log dialog is open).
export function useJobRunLog(id: MaybeRefOrGetter<string>, enabled: MaybeRefOrGetter<boolean>) {
    return useQuery({
        queryKey: computed(() => queryKeys.jobRunLog(toValue(id))),
        queryFn: () => getJobRunLog(toValue(id)),
        enabled: computed(() => toValue(enabled) && toValue(id) !== ''),
        staleTime: 0,
        refetchInterval: JOB_LOG_POLL_MS
    })
}

// Starts a run; the runs are refetched whether it was queued or reused. The
// caller reads `reused` to tell the user nothing new was queued.
export function useRunJob() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: (name: string) => runJob(name),
        onSettled: () => qc.invalidateQueries({ queryKey: queryKeys.jobRuns })
    })
}

// Cancels a run; the runs are refetched, and so are the pipelines, whose last
// run it may be.
export function useCancelJobRun() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: (id: string) => cancelJobRun(id),
        onSettled: () =>
            Promise.all([
                qc.invalidateQueries({ queryKey: queryKeys.jobRuns }),
                qc.invalidateQueries({ queryKey: queryKeys.pipelines })
            ])
    })
}

// A schedule lives on its job in GET /jobs, so every schedule change refetches
// the jobs (exact: the runs share the 'jobs' prefix and did not change).
function schedulesChanged(qc: QueryClient) {
    return qc.invalidateQueries({ queryKey: queryKeys.jobs, exact: true })
}

export function useCreateJobSchedule() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: ({ job, input }: { job: string; input: JobScheduleInput }) =>
            createJobSchedule(job, input),
        onSuccess: () => schedulesChanged(qc)
    })
}

export function useUpdateJobSchedule() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: ({ job, id, patch }: { job: string; id: string; patch: JobSchedulePatch }) =>
            updateJobSchedule(job, id, patch),
        onSuccess: () => schedulesChanged(qc)
    })
}

export function useDeleteJobSchedule() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: ({ job, id }: { job: string; id: string }) => deleteJobSchedule(job, id),
        onSuccess: () => schedulesChanged(qc)
    })
}

// The conversion profiles; every profile change refetches the list.
export function useProfiles() {
    return useQuery({ queryKey: queryKeys.profiles, queryFn: listProfiles })
}

function profilesChanged(qc: QueryClient) {
    return qc.invalidateQueries({ queryKey: queryKeys.profiles })
}

export function useCreateProfile() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: (input: ProfileInput) => createProfile(input),
        onSuccess: () => profilesChanged(qc)
    })
}

export function useUpdateProfile() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: ({ id, input }: { id: string; input: ProfileInput }) =>
            updateProfile(id, input),
        onSuccess: () => profilesChanged(qc)
    })
}

export function useDeleteProfile() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: (id: string) => deleteProfile(id),
        onSuccess: () => profilesChanged(qc)
    })
}

// The pipelines (without their graphs), each with its last run; polled every
// second while one of those runs is waiting or running, so the status follows
// it, and every 15 seconds otherwise, so a run started elsewhere shows up.
export function usePipelines() {
    return useQuery({
        queryKey: queryKeys.pipelines,
        queryFn: listPipelines,
        refetchInterval: (query) =>
            (query.state.data ?? []).some((p) => isActiveStatus(p.lastRun?.status))
                ? JOB_RUNS_POLL_MS
                : IDLE_POLL_MS,
        refetchIntervalInBackground: false
    })
}

// One pipeline with its graph, problems and last run; polled every second
// while that run is waiting or running, every 15 seconds otherwise. A 404 is
// final, as in useDirectories: never retried, and the polling stops (a
// mutation's invalidation still refetches, so the page recovers if the
// pipeline exists again). Any other failure is retried once.
export function usePipeline(id: MaybeRefOrGetter<string>) {
    return useQuery({
        queryKey: computed(() => queryKeys.pipeline(toValue(id))),
        queryFn: () => getPipeline(toValue(id)),
        enabled: computed(() => toValue(id) !== ''),
        retry: (failures, err) => apiErrorStatus(err) !== 404 && failures < 1,
        refetchInterval: (query) => {
            if (apiErrorStatus(query.state.error) === 404) return false
            return isActiveStatus(query.state.data?.lastRun?.status)
                ? JOB_RUNS_POLL_MS
                : IDLE_POLL_MS
        },
        refetchIntervalInBackground: false
    })
}

// The node catalogue is fixed for the life of the server.
export function useNodeTypes() {
    return useQuery({
        queryKey: queryKeys.nodeTypes,
        queryFn: listNodeTypes,
        staleTime: Infinity
    })
}

// A server folder's subfolders ('' lists the roots), fetched while `enabled`
// (the folder picker is open). Never retried: a missing folder or one outside
// the roots is an answer, which the picker falls back from at once. Always
// refetched on open, as folders change outside the app.
export function useDirectories(
    path: MaybeRefOrGetter<string>,
    hidden: MaybeRefOrGetter<boolean>,
    enabled: MaybeRefOrGetter<boolean>
) {
    return useQuery({
        queryKey: computed(() => queryKeys.directories(toValue(path), toValue(hidden))),
        queryFn: () => listDirectories(toValue(path), toValue(hidden)),
        enabled: computed(() => toValue(enabled)),
        staleTime: 0,
        retry: false
    })
}

// Every pipeline change refetches ['pipelines'], which also covers each
// single-pipeline key under it.
function pipelinesChanged(qc: QueryClient) {
    return qc.invalidateQueries({ queryKey: queryKeys.pipelines })
}

export function useCreatePipeline() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: (input: PipelineInput) => createPipeline(input),
        onSuccess: () => pipelinesChanged(qc)
    })
}

export function useUpdatePipeline() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: ({ id, input }: { id: string; input: PipelineInput }) =>
            updatePipeline(id, input),
        onSuccess: () => pipelinesChanged(qc)
    })
}

export function useDeletePipeline() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: (id: string) => deletePipeline(id),
        onSuccess: () => pipelinesChanged(qc)
    })
}

// The pipeline with the given defaults set on its property nodes (null removes
// one), as the server stores them.
function withDefaults(p: Pipeline, properties: PipelineDefaultsInput['properties']): Pipeline {
    const nodes = p.graph.nodes.map((n) => {
        const name = n.settings.name
        if (n.type !== 'property' || typeof name !== 'string' || !(name in properties)) return n
        const settings = { ...n.settings }
        const value = properties[name]
        if (value === null) delete settings.default
        else settings.default = value
        return { ...n, settings }
    })
    return { ...p, graph: { ...p.graph, nodes } }
}

// Writes saved defaults into the cached pipeline at once, so a failed refetch
// after the save does not bring back the old ones.
function cacheDefaults(
    qc: QueryClient,
    id: string,
    properties: PipelineDefaultsInput['properties']
) {
    qc.setQueryData<Pipeline>(queryKeys.pipeline(id), (p) => (p ? withDefaults(p, properties) : p))
}

// Stores property defaults; refetches only that pipeline (the list shows no
// defaults). A success also writes them into the cached pipeline (cacheDefaults).
export function useSetPipelineDefaults() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: ({
            id,
            properties
        }: {
            id: string
            properties: PipelineDefaultsInput['properties']
        }) => setPipelineDefaults(id, properties),
        onSuccess: (_data, { id, properties }) => cacheDefaults(qc, id, properties),
        // Also after a failure, so the form shows what is stored again.
        onSettled: (_data, _err, { id }) =>
            qc.invalidateQueries({ queryKey: queryKeys.pipeline(id), exact: true })
    })
}

// The same save for a page being unloaded (see setPipelineDefaultsKeepalive);
// if the page lives on (back/forward cache), it behaves like the save above: a
// success is written into the cached pipeline, and the pipeline is refetched
// after it either way.
export function useSetPipelineDefaultsKeepalive() {
    const qc = useQueryClient()
    return (id: string, properties: PipelineDefaultsInput['properties']) =>
        setPipelineDefaultsKeepalive(id, properties)
            .then(() => cacheDefaults(qc, id, properties))
            .finally(() => qc.invalidateQueries({ queryKey: queryKeys.pipeline(id), exact: true }))
}

// Copies a pipeline under `name`: its description and graph, read fresh.
export function useDuplicatePipeline() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: async ({ id, name }: { id: string; name: string }) => {
            const p = await getPipeline(id)
            return createPipeline({ name, description: p.description, graph: p.graph })
        },
        onSuccess: () => pipelinesChanged(qc)
    })
}

// A pipeline's runs, polled every second while one of them is waiting or
// running, every 15 seconds otherwise.
export function usePipelineRuns(id: MaybeRefOrGetter<string>) {
    return useQuery({
        queryKey: computed(() => queryKeys.pipelineRuns(toValue(id))),
        queryFn: ({ signal }) => listPipelineRuns(toValue(id), signal),
        enabled: computed(() => toValue(id) !== ''),
        refetchInterval: (query) =>
            hasActiveRuns(query.state.data) ? JOB_RUNS_POLL_MS : IDLE_POLL_MS,
        refetchIntervalInBackground: false
    })
}

// Runs a pipeline; its runs (and every run list) are refetched whether the
// run was queued or reused, and so are the pipeline list and that pipeline,
// which show its last run. The Run form survives the refetch: it resets only
// when the property names or types change.
export function useRunPipeline() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: ({ id, properties }: { id: string; properties: Record<string, unknown> }) =>
            runPipeline(id, properties),
        onSettled: (_data, _err, { id }) =>
            Promise.all([
                qc.invalidateQueries({ queryKey: queryKeys.jobRuns }),
                qc.invalidateQueries({ queryKey: queryKeys.pipelines, exact: true }),
                qc.invalidateQueries({ queryKey: queryKeys.pipeline(id), exact: true })
            ])
    })
}
