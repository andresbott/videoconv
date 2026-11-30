import { computed, type MaybeRefOrGetter, toValue } from 'vue'
import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/vue-query'
import {
    cancelJobRun,
    createJobSchedule,
    createProfile,
    deleteJobSchedule,
    deleteProfile,
    getInfo,
    getJobRunLog,
    listJobRuns,
    listJobs,
    listProfiles,
    runJob,
    updateJobSchedule,
    updateProfile
} from '@/lib/api/api'
import type { JobScheduleInput, JobSchedulePatch, ProfileInput } from '@/lib/api/types'
import { hasActiveRuns } from '@/lib/jobs'

// How often the runs are refetched while one is active, and a run's open log.
const JOB_RUNS_POLL_MS = 1000
const JOB_LOG_POLL_MS = 2000

// Query keys in one place, so a mutation invalidates exactly what it changed.
export const queryKeys = {
    info: ['info'] as const,
    // Every jobs key starts with 'jobs': the job list itself, the runs under
    // 'runs', and each run's log under the run.
    jobs: ['jobs'] as const,
    jobRuns: ['jobs', 'runs'] as const,
    jobRunLog: (id: string) => ['jobs', 'runs', id, 'log'] as const,
    profiles: ['profiles'] as const
}

export function useInfo() {
    return useQuery({ queryKey: queryKeys.info, queryFn: getInfo, staleTime: Infinity })
}

// The jobs the server defines, with the schedules of each. A schedule
// change invalidates it.
export function useJobs() {
    return useQuery({ queryKey: queryKeys.jobs, queryFn: listJobs })
}

// The runs, polled while one of them is waiting or running.
export function useJobRuns() {
    return useQuery({
        queryKey: queryKeys.jobRuns,
        queryFn: ({ signal }) => listJobRuns(signal),
        refetchInterval: (query) => (hasActiveRuns(query.state.data) ? JOB_RUNS_POLL_MS : false),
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

export function useCancelJobRun() {
    const qc = useQueryClient()
    return useMutation({
        mutationFn: (id: string) => cancelJobRun(id),
        onSettled: () => qc.invalidateQueries({ queryKey: queryKeys.jobRuns })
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
