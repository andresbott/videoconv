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
    // A job's name, 'pipeline' for a pipeline run or 'pipeline-preview' for a
    // pipeline preview (hidden jobs).
    job: string
    // The pipeline a 'pipeline' or 'pipeline-preview' run runs; absent for the
    // other jobs.
    pipelineId?: string
    status: JobRunStatus
    queuedAt: string
    startedAt?: string
    endedAt?: string
    // Present only while the run is running.
    progress?: JobProgress
}

export interface PortRef {
    node: string
    // The name of a port of the node's type; for a repeatable input
    // (NodePort.repeat), the name of one of its instances, `<name>_<n>`.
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

// A broken graph rule: a pipeline with one is still saved. The pointer is a
// JSON pointer into the pipeline; /graph is the whole graph.
export interface GraphProblem {
    pointer: string
    detail: string
}

// The body of POST /pipeline-validations.
export interface PipelineValidationInput {
    graph: Graph
}

// The answer of POST /pipeline-validations: the validity of a graph that was
// not stored; the pointers point into the graph sent.
export interface PipelineValidation {
    valid: boolean
    problems: GraphProblem[]
}

// The body of POST /pipelines (graph optional) and PUT /pipelines/{id} (graph required).
export interface PipelineInput {
    name: string
    description?: string
    graph?: Graph
}

// The body of PATCH /pipelines/{id}/defaults: new defaults by property name;
// null removes a property's default. A list property's default is a non-empty
// list of its options.
export interface PipelineDefaultsInput {
    properties: Record<string, string | number | boolean | string[] | null>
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

export type PreviewStatus = 'complete' | 'failed' | 'canceled'

// GET /pipelines/{id}/previews/{runId}: what a preview run found. Each list
// holds at most 1000 entries; the totals count what was found and truncated
// is true when a list was cut.
export interface PipelinePreview {
    runId: string
    pipelineId: string
    status: PreviewStatus
    // Why a failed preview failed; absent otherwise.
    error?: string
    createdAt: string
    inputs: PreviewFile[]
    outputs: PreviewFile[]
    inputsTotal: number
    outputsTotal: number
    truncated: boolean
    errors: PreviewItemError[]
}

// An input file a preview found, or a file it would write.
export interface PreviewFile {
    path: string
    // The input an output comes from; absent on inputs.
    source?: string
    media: MediaInfo
}

// A video file; predicted for an output. Bit rates are bits per second.
export interface MediaInfo {
    container: string
    durationSeconds: number
    sizeBytes: number
    bitRate: number
    tracks: MediaTrack[]
}

export type TrackKind = 'video' | 'audio' | 'subtitle'

// One stream of a file; the fields that do not apply to its kind are absent.
export interface MediaTrack {
    index: number
    kind: TrackKind
    codec: string
    language?: string
    title?: string
    bitRate?: number
    width?: number
    height?: number
    frameRate?: number
    channels?: number
    sampleRate?: number
}

// A node failure on one item of a preview; item is -1 when the source failed.
export interface PreviewItemError {
    source: string
    item: number
    node: string
    message: string
    // True when the item continued on a wired error output, so this failure
    // does not fail the run.
    handled: boolean
}

export interface NodePort {
    name: string
    label: string
    // file, video, audio or subtitle for a stream, or text, number, bool,
    // path, list for a value.
    type: string
    stream: boolean
    // True only on an error output: where a node sends the items it fails.
    // Wired, such a failure is handled and does not fail the run.
    error: boolean
    // True only on a repeatable stream input: a group a graph wires as
    // instances named `<name>_<n>` (n from 1, no leading zero), one wire each.
    repeat: boolean
    // Absent when the input is not optional. On a value input, an optional
    // input shadows the node's setting of the same name: unwired, the setting
    // applies; wired, the wired value replaces it for the run. On a repeatable
    // stream input, the group may have no wired instance.
    optional?: boolean
    // Present only on a stream port typed by a setting: the name of a select
    // setting of the node type whose value, for each node, is the port's type
    // (its default when the stored value is not an option). `type` is the
    // port's type with that default.
    typeFrom?: string
}

// 'multiSelect' is a list of strings, each one of options. 'value' is a value
// of the node's own type: a property's default, typed by its 'type' setting
// (for a list, a non-empty list of strings, each one of its 'options' setting).
export type NodeSettingKind =
    'text' | 'number' | 'bool' | 'path' | 'select' | 'textList' | 'multiSelect' | 'value'

export interface NodeSetting {
    name: string
    label: string
    kind: NodeSettingKind
    // The allowed values of a select or multiSelect.
    options?: string[]
    // A select's text to show per option, keyed by option; absent when it has
    // none. An option without a label shows as itself; values stay the options.
    // Key order means nothing: options gives the order.
    optionLabels?: Record<string, string>
    // A short text the editor shows under the setting's field; absent when none.
    help?: string
    // Depends on kind; absent when there is none.
    default?: unknown
    required: boolean
    // The bounds of a number, both inclusive; absent when there is none.
    min?: number
    max?: number
    // Sent only when true: a number must be whole.
    integer?: boolean
    // Absent when the setting is always active.
    showWhen?: NodeSettingShowWhen
}

// A setting is active only while the select setting named by 'setting' holds
// one of 'values' (its stored value, else its default). An inactive setting is
// not required, not checked, not passed to the node and hidden by the editor.
export interface NodeSettingShowWhen {
    setting: string
    values: string[]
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
