// Wire types of docs/openapi/api-v0.yaml. Hand-written like libs/client: keep
// them in step with the spec's schemas.

export interface Info {
    version: string
    buildTime: string
    commit: string
    goVersion: string
}

export interface Job {
    name: string
    title: string
    description: string
    schedules: JobSchedule[]
}

// A cron schedule of a job or of a pipeline; cron is the stored 6-field form
// (seconds first).
export interface JobSchedule {
    id: string
    cron: string
    enabled: boolean
    // Absent while the schedule is disabled.
    nextRunAt?: string
    createdAt: string
    updatedAt: string
}

// The body of POST /jobs/{jobName}/schedules and /pipelines/{id}/schedules.
export interface JobScheduleInput {
    cron: string
    enabled?: boolean
}

// The body of PATCH /jobs/{jobName}/schedules/{scheduleId} and
// /pipelines/{id}/schedules/{scheduleId}: absent fields stay.
export interface JobSchedulePatch {
    cron?: string
    enabled?: boolean
}

export type JobRunStatus =
    'waiting' | 'running' | 'complete' | 'failed' | 'panicked' | 'canceled' | 'cancel_error'

// The latest progress of a running run: total is 0 for a step of unknown size.
export interface JobProgress {
    done: number
    total: number
    stage?: string
}

export interface JobRun {
    id: string
    // A job's name, or 'pipeline' for a pipeline run (a hidden job).
    job: string
    // The pipeline a 'pipeline' run runs; absent for the other jobs.
    pipelineId?: string
    status: JobRunStatus
    queuedAt: string
    startedAt?: string
    endedAt?: string
    // Present only while the run is running.
    progress?: JobProgress
}

export type VideoCodec = 'h265'
export type Encoder = 'software' | 'vaapi' | 'nvenc'
export type Container = 'mkv' | 'mp4'
export type QualityMode = 'bitrate_by_height' | 'fixed_bitrate' | 'quality_level'
export type H265Profile = 'auto' | 'main' | 'main10'

// The body of POST /profiles and PUT /profiles/{id}: only the chosen quality
// mode's numbers are set. Bitrates are bits per second.
export interface ProfileInput {
    name: string
    videoCodec: VideoCodec
    encoder: Encoder
    container: Container
    qualityMode: QualityMode
    bitrateSmall?: number
    bitrateMedium?: number
    bitrateHigh?: number
    bitrate?: number
    qualityLevel?: number
    maxHeight?: number
    h265Profile?: H265Profile
    // Must be false for mp4.
    copySubtitles: boolean
}

// A conversion profile.
export interface Profile extends ProfileInput {
    id: string
    h265Profile: H265Profile
    createdAt: string
    updatedAt: string
}

export interface PortRef {
    node: string
    port: string
}

export interface GraphNode {
    id: string
    type: string
    position: { x: number; y: number }
    // Setting values by name.
    settings: Record<string, unknown>
    // Inline values of value inputs by port name.
    inputs: Record<string, unknown>
}

export interface GraphEdge {
    id: string
    from: PortRef
    to: PortRef
}

// The pipeline document; version must be 1.
export interface Graph {
    version: number
    nodes: GraphNode[]
    edges: GraphEdge[]
}

// A broken graph rule: the pipeline is still saved. The pointer is a JSON
// pointer into the pipeline; /graph is the whole graph.
export interface GraphProblem {
    pointer: string
    detail: string
}

// The body of POST /pipelines (graph optional) and PUT /pipelines/{id} (graph required).
export interface PipelineInput {
    name: string
    description?: string
    graph?: Graph
}

// The body of PATCH /pipelines/{id}/defaults: new defaults by property name;
// null removes a property's default.
export interface PipelineDefaultsInput {
    properties: Record<string, string | number | boolean | null>
}

export interface Pipeline {
    id: string
    name: string
    description: string
    graph: Graph
    valid: boolean
    problems: GraphProblem[]
    createdAt: string
    updatedAt: string
    lastRun?: PipelineLastRun
}

// A pipeline's latest run; absent when it never ran or its runs left the
// server's history. The full run is GET /job-runs/{id}.
export interface PipelineLastRun {
    id: string
    status: JobRunStatus
    // Absent until the run ends.
    endedAt?: string
}

// A pipeline as listed by GET /pipelines, without its graph.
export interface PipelineListItem {
    id: string
    name: string
    description: string
    nodeCount: number
    valid: boolean
    updatedAt: string
    lastRun?: PipelineLastRun
}

export interface NodePort {
    name: string
    label: string
    // 'file' for a stream, or text, number, bool, path for a value.
    type: string
    stream: boolean
}

// 'value' is a value of the node's own type: a property's default, typed by
// its 'type' setting.
export type NodeSettingKind = 'text' | 'number' | 'bool' | 'path' | 'select' | 'textList' | 'value'

export interface NodeSetting {
    name: string
    label: string
    kind: NodeSettingKind
    // The allowed values of a select.
    options?: string[]
    // Depends on kind; absent when there is none.
    default?: unknown
    required: boolean
}

export type NodeRole = 'source' | 'transform' | 'sink' | 'property'

// An entry of GET /pipeline-node-types.
export interface NodeType {
    id: string
    label: string
    category: string
    role: NodeRole
    inputs: NodePort[]
    outputs: NodePort[]
    settings: NodeSetting[]
}

// GET /fs/directories: the subfolders of a server folder, or the roots.
export interface DirectoryListing {
    // The folder listed; '' for the list of roots.
    path: string
    // The folder above path; '' at a root and for the roots (up is the roots).
    parent: string
    entries: DirectoryEntry[]
}

export interface DirectoryEntry {
    // The folder's name; for a root, its whole path.
    name: string
    path: string
}
