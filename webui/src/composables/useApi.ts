import { computed, type MaybeRefOrGetter, toValue } from 'vue'
import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/vue-query'
import {
    cancelJobRun,
    createJobSchedule,
    createPipeline,
    createPipelineSchedule,
    createProfile,
    deleteJobSchedule,
    deletePipeline,
    deletePipelineSchedule,
    deleteProfile,
    getInfo,
    getJobRunLog,
    getPipeline,
    getPipelinePreview,
    listDirectories,
    listJobRuns,
    listJobs,
    listNodeTypes,
    listPipelineRuns,
    listPipelineSchedules,
    listPipelines,
    listProfiles,
    previewPipeline,
    runJob,
    runPipeline,
    setPipelineDefaults,
    setPipelineDefaultsKeepalive,
    updateJobSchedule,
    updatePipeline,
    updatePipelineSchedule,
    updateProfile,
    validatePipelineGraph
} from '@/lib/api/api'
import type {
    Graph,
    JobSchedule,
    JobScheduleInput,
    JobSchedulePatch,
    Pipeline,
    PipelineDefaultsInput,
    PipelineInput,
    ProfileInput
} from '@/lib/api/types'
import { apiErrorStatus } from '@/lib/apiError'
import { hasActiveRuns, isActiveStatus } from '@/lib/jobs'
import { withoutPositions } from '@/lib/pipelines'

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
    // A pipeline's schedules, under the pipeline: the pipeline's exact
    // invalidations leave them alone, a change to every pipeline refetches them.
    pipelineSchedules: (id: string) => ['pipelines', id, 'schedules'] as const,
    // What a preview run found, under the pipeline like its schedules: the
    // pipeline's exact invalidations leave it alone.
    pipelinePreview: (id: string, runId: string) => ['pipelines', id, 'previews', runId] as const,
    nodeTypes: ['pipeline-node-types'] as const,
    // The validity of an unsaved graph, keyed by the graph (without positions);
    // outside 'pipelines', so no pipeline change refetches it.
    pipelineValidation: (graph: Graph | null) => ['pipeline-validations', graph] as const,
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

// What the schedule dialog needs to change one owner's schedules (a job's or a
// pipeline's); each call resolves once the change is saved, and refetches what
// shows the schedules.
export interface ScheduleMutations {
    create: (input: JobScheduleInput) => Promise<JobSchedule>
    update: (id: string, patch: JobSchedulePatch) => Promise<JobSchedule>
    remove: (id: string) => Promise<void>
}

// The schedule calls of one owner as mutations, each refetching what
// `changed` invalidates on success.
function useScheduleMutations(
    owner: MaybeRefOrGetter<string>,
    api: {
        create: (owner: string, input: JobScheduleInput) => Promise<JobSchedule>
        update: (owner: string, id: string, patch: JobSchedulePatch) => Promise<JobSchedule>
        remove: (owner: string, id: string) => Promise<void>
    },
    changed: (owner: string) => Promise<void>
): ScheduleMutations {
    const create = useMutation({
        mutationFn: ({ owner, input }: { owner: string; input: JobScheduleInput }) =>
            api.create(owner, input),
        onSuccess: (_data, { owner }) => changed(owner)
    })
    const update = useMutation({
        mutationFn: ({
            owner,
            id,
            patch
        }: {
            owner: string
            id: string
            patch: JobSchedulePatch
        }) => api.update(owner, id, patch),
        onSuccess: (_data, { owner }) => changed(owner)
    })
    const remove = useMutation({
        mutationFn: ({ owner, id }: { owner: string; id: string }) => api.remove(owner, id),
        onSuccess: (_data, { owner }) => changed(owner)
    })
    return {
        create: (input) => create.mutateAsync({ owner: toValue(owner), input }),
        update: (id, patch) => update.mutateAsync({ owner: toValue(owner), id, patch }),
        remove: (id) => remove.mutateAsync({ owner: toValue(owner), id })
    }
}

// The schedules of one job, read from the jobs query (GET /jobs carries them),
// so a change refetches the jobs alone (exact: the runs share the 'jobs'
// prefix and did not change).
export function useJobSchedules(jobName: MaybeRefOrGetter<string>) {
    const qc = useQueryClient()
    const jobs = useJobs()
    const schedules = computed<JobSchedule[]>(
        () => jobs.data.value?.find((j) => j.name === toValue(jobName))?.schedules ?? []
    )
    const mutations = useScheduleMutations(
        jobName,
        { create: createJobSchedule, update: updateJobSchedule, remove: deleteJobSchedule },
        () => qc.invalidateQueries({ queryKey: queryKeys.jobs, exact: true })
    )
    return { schedules, mutations }
}

// The schedules of one pipeline, fetched only while `enabled` (the schedule
// dialog is open) and on every open, as a fire moves their next run. A change
// refetches them alone (exact: the pipeline itself did not change).
export function usePipelineSchedules(
    id: MaybeRefOrGetter<string>,
    enabled: MaybeRefOrGetter<boolean>
) {
    const qc = useQueryClient()
    const query = useQuery({
        queryKey: computed(() => queryKeys.pipelineSchedules(toValue(id))),
        queryFn: () => listPipelineSchedules(toValue(id)),
        enabled: computed(() => toValue(enabled) && toValue(id) !== ''),
        staleTime: 0
    })
    const schedules = computed<JobSchedule[]>(() => query.data.value ?? [])
    const mutations = useScheduleMutations(
        id,
        {
            create: createPipelineSchedule,
            update: updatePipelineSchedule,
            remove: deletePipelineSchedule
        },
        (owner) =>
            qc.invalidateQueries({ queryKey: queryKeys.pipelineSchedules(owner), exact: true })
    )
    return { schedules, mutations, query }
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

// The validity of an unsaved graph (POST /pipeline-validations, which stores
// nothing), with the graph that was sent, so its problems are read against
// that graph. Keyed by the graph without node positions (withoutPositions),
// which is also what is sent: a node move alone asks nothing, and an answer
// for a graph the caller has moved on from lands under that graph's key and
// never shows for the newer one. Never stale (the catalogue is fixed for the
// life of the server), never retried; an undefined graph asks nothing.
export function usePipelineValidation(graph: MaybeRefOrGetter<Graph | undefined>) {
    const sent = computed(() => {
        const g = toValue(graph)
        return g ? withoutPositions(g) : null
    })
    return useQuery({
        queryKey: computed(() => queryKeys.pipelineValidation(sent.value)),
        queryFn: async ({ queryKey: [, g], signal }) => {
            if (!g) throw new Error('no graph to validate')
            return { graph: g, ...(await validatePipelineGraph(g, signal)) }
        },
        enabled: computed(() => sent.value !== null),
        staleTime: Infinity,
        retry: false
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
// running, every 15 seconds otherwise. A 404 (the pipeline was deleted) is
// final, as in usePipeline: never retried, and the polling stops. Any other
// failure is retried once. Read and polled only while `enabled` (the editor's
// preview dialog is open); the pipeline page always reads them.
export function usePipelineRuns(
    id: MaybeRefOrGetter<string>,
    enabled: MaybeRefOrGetter<boolean> = true
) {
    return useQuery({
        queryKey: computed(() => queryKeys.pipelineRuns(toValue(id))),
        queryFn: ({ signal }) => listPipelineRuns(toValue(id), signal),
        enabled: computed(() => toValue(enabled) && toValue(id) !== ''),
        retry: (failures, err) => apiErrorStatus(err) !== 404 && failures < 1,
        refetchInterval: (query) => {
            if (apiErrorStatus(query.state.error) === 404) return false
            return hasActiveRuns(query.state.data) ? JOB_RUNS_POLL_MS : IDLE_POLL_MS
        },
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

// Starts a preview (a dry run that writes nothing) of a pipeline, a run of the
// hidden preview job. The runs are refetched (the pipeline's runs list its
// previews too); the pipeline and the list are not, as a preview is never a
// pipeline's last run. The caller reads `reused` like useRunPipeline's.
// A fetch of the pipeline's runs started before the request answered is
// canceled first (its cache reverted): it could hold a reused run as it was
// before and still land after the answer. mutateAsync resolves only after
// this, so the caller's "fetched after the answer" check holds.
export function usePreviewPipeline() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: ({ id, properties }: { id: string; properties: Record<string, unknown> }) =>
            previewPipeline(id, properties),
        onSettled: async (_data, _err, { id }) => {
            await qc.cancelQueries({ queryKey: queryKeys.pipelineRuns(id) })
            await qc.invalidateQueries({ queryKey: queryKeys.jobRuns })
        }
    })
}

// What an ended preview run found, fetched once `enabled` (the run ended).
// It never changes, so it never goes stale. A 404 (the run ended before the
// preview started, or the preview was dropped for newer ones) is an answer:
// never retried. Any other failure is retried once.
export function usePipelinePreview(
    pipelineId: MaybeRefOrGetter<string>,
    runId: MaybeRefOrGetter<string>,
    enabled: MaybeRefOrGetter<boolean>
) {
    return useQuery({
        queryKey: computed(() => queryKeys.pipelinePreview(toValue(pipelineId), toValue(runId))),
        queryFn: ({ signal }) => getPipelinePreview(toValue(pipelineId), toValue(runId), signal),
        enabled: computed(
            () => toValue(enabled) && toValue(pipelineId) !== '' && toValue(runId) !== ''
        ),
        staleTime: Infinity,
        retry: (failures, err) => apiErrorStatus(err) !== 404 && failures < 1
    })
}
