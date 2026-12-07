<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute } from 'vue-router'
import {
    ConnectionMode,
    VueFlow,
    type Connection,
    type GraphNode,
    type VueFlowStore
} from '@vue-flow/core'
import '@vue-flow/core/dist/style.css'
import '@vue-flow/core/dist/theme-default.css'
import Badge from 'primevue/badge'
import Button from 'primevue/button'
import Message from 'primevue/message'
import Tag from 'primevue/tag'
import { useConfirm } from 'primevue/useconfirm'
import { useToast } from 'primevue/usetoast'
import NodePalette from '@/components/pipelines/NodePalette.vue'
import NodeDetailsPanel from '@/components/pipelines/NodeDetailsPanel.vue'
import JobRunLogDialog from '@/components/jobs/JobRunLogDialog.vue'
import NodeEditDialog from '@/components/pipelines/NodeEditDialog.vue'
import PipelineInfoDialog from '@/components/pipelines/PipelineInfoDialog.vue'
import PipelineNode from '@/components/pipelines/PipelineNode.vue'
import ProblemsDialog from '@/components/pipelines/ProblemsDialog.vue'
import RunMissingValuesToast from '@/components/pipelines/RunMissingValuesToast.vue'
import {
    useNodeTypes,
    usePipeline,
    usePipelineRuns,
    usePipelineValidation,
    usePreviewPipeline,
    useUpdatePipeline
} from '@/composables/useApi'
import { apiErrorMessage, apiErrorStatus, fieldErrors } from '@/lib/apiError'
import { APP_HEADER_CONTEXT_ID } from '@/lib/appHeader'
import type { Graph, GraphProblem, JobRun, NodeType, Pipeline } from '@/lib/api/types'
import {
    canConnect,
    fittingEdges,
    fromFlow,
    inputHandles,
    newNode,
    nodeTitle,
    NODE_TYPE_MIME,
    outputsOf,
    pipelineRefreshError,
    problemsByElement,
    propertiesOfRunErrors,
    toFlow,
    type Candidate,
    type FlowEdge,
    type FlowNode,
    type ProblemTarget,
    type XY,
    withoutPositions
} from '@/lib/pipelines'
import { missingValuesToast, previewStartedToast } from '@/lib/runToasts'
import { centreOf, isInView, midpoint, type Point } from '@/lib/viewport'

// The pipeline editor: the back link, the name button, status, Preview and
// Save in the app's top bar (teleported into its context region), the catalogue on the
// left, the canvas in the middle and the selected node's settings (read only)
// on the right. The name button opens the name and description in a dialog;
// the saved version's problems open in a dialog from the Invalid button. A
// node is edited in a dialog, opened by a double click on it or the panel's
// Edit button. The canvas state lives here (nodes, edges); the server
// alone decides validity: the saved version's problems come with it, and
// while the graph has unsaved changes the server checks them 600 ms after the
// last graph edit. Preview previews the saved pipeline and shows the run in
// the run dialog, on this page.

// An edge on the canvas, with the classes that colour it.
type CanvasEdge = FlowEdge & { class?: string }

const route = useRoute()
const confirm = useConfirm()
const toast = useToast()

const id = computed(() => String(route.params.id ?? ''))
const query = usePipeline(id)
const typesQuery = useNodeTypes()
const updatePipeline = useUpdatePipeline()

const types = computed<NodeType[]>(() => typesQuery.data.value ?? [])
const typeById = computed(() => new Map(types.value.map((t) => [t.id, t])))

const name = ref('')
const description = ref('')
const nodes = ref<FlowNode[]>([])
const edges = ref<CanvasEdge[]>([])
// The last version the server answered: its problems point into its graph.
const saved = ref<Pipeline>()
const savedSnapshot = ref('')
// The saved graph without positions, comparable with graphKey.
const savedGraphKey = ref('')
const selectedId = ref<string>()
const errors = ref<Record<string, string>>({})
const saving = ref(false)

const flow = shallowRef<VueFlowStore>()
const canvas = ref<HTMLElement>()

// Only when there is no pipeline to edit: a failed refetch (the idle poll)
// keeps the canvas, with its unsaved changes, and shows refreshError above it.
const loadError = computed(() => {
    if (!query.isError.value || saved.value) return ''
    return apiErrorStatus(query.error.value) === 404
        ? 'This pipeline does not exist.'
        : apiErrorMessage(query.error.value)
})

// Cleared by the next successful refetch.
const refreshError = computed(() =>
    query.isError.value && saved.value ? pipelineRefreshError(query.error.value) : ''
)

// The pipeline was deleted (a refetch answered 404): the canvas stays, with
// the notice, but cannot be saved. usePipeline stops polling it; a later
// successful refetch clears this.
const deleted = computed(
    () => query.isError.value && !!saved.value && apiErrorStatus(query.error.value) === 404
)

// Object keys sorted, so equal content gives the same snapshot whatever the
// key order: the server answers settings and inputs with sorted keys, while
// the canvas keeps the order they were built in.
function sortedKeys(_key: string, v: unknown) {
    if (!v || typeof v !== 'object' || Array.isArray(v)) return v
    return Object.fromEntries(
        Object.entries(v as Record<string, unknown>).sort(([a], [b]) =>
            a < b ? -1 : a > b ? 1 : 0
        )
    )
}

function snapshot(n: string, d: string, g: Graph) {
    return JSON.stringify({ name: n, description: d, graph: g }, sortedKeys)
}

// A graph as the server checks it: positions change nothing there.
function graphKeyOf(g: Graph) {
    return JSON.stringify(withoutPositions(g), sortedKeys)
}

// A pipeline's snapshot as the canvas would hold it, comparable with savedSnapshot.
function snapshotOf(p: Pipeline) {
    const f = toFlow(p.graph)
    return snapshot(p.name, p.description, fromFlow(f.nodes, f.edges))
}

const dirty = computed(
    () =>
        saved.value !== undefined &&
        snapshot(name.value, description.value, fromFlow(nodes.value, edges.value)) !==
            savedSnapshot.value
)

function load(p: Pipeline) {
    const f = toFlow(p.graph)
    name.value = p.name
    description.value = p.description
    nodes.value = f.nodes
    edges.value = f.edges
    saved.value = p
    selectedId.value = undefined
    errors.value = {}
    const g = fromFlow(f.nodes, f.edges)
    savedSnapshot.value = snapshot(p.name, p.description, g)
    savedGraphKey.value = graphKeyOf(g)
    decorateEdges()
}

// Another pipeline: forget the old one at once, so nothing of it can be saved
// under the new id while the new one loads.
function reset() {
    saved.value = undefined
    savedSnapshot.value = ''
    savedGraphKey.value = ''
    name.value = ''
    description.value = ''
    nodes.value = []
    edges.value = []
    selectedId.value = undefined
    errors.value = {}
}

watch(id, reset)

// --- Name and description ---

const infoVisible = ref(false)

// The name and description the last Save refused (a 422), shown in the
// dialog and marked on the name button until the next Save.
const infoErrors = computed(() => ({
    name: errors.value.name,
    description: errors.value.description
}))
const infoRefused = computed(() => !!(infoErrors.value.name || infoErrors.value.description))

// The button's visible text is the name alone; this says what it opens.
const infoLabel = computed(
    () =>
        `Edit the name and description: ${name.value}` +
        (infoRefused.value ? ' (refused by the last save)' : '')
)

// The dialog's values go into the draft; only Save sends them.
function applyInfo(n: string, d: string) {
    name.value = n
    description.value = d
}

// --- Validating the unsaved changes ---

// How long after the last graph edit the unsaved changes are checked, as the
// pipeline page's Run form waits before saving.
const VALIDATE_DELAY_MS = 600

const graphKey = computed(() => graphKeyOf(fromFlow(nodes.value, edges.value)))

// The graph differs from the saved one in more than node positions: a name or
// description change, or a node move, needs no check.
const graphChanged = computed(
    () => saved.value !== undefined && graphKey.value !== savedGraphKey.value
)

// The graph to check, set VALIDATE_DELAY_MS after the last graph edit.
const draftGraph = ref<Graph>()
// The last answer for the unsaved changes, kept while the next check runs or
// when it fails; cleared when nothing is left to check.
const draftResult = ref<{ graph: Graph; valid: boolean; problems: GraphProblem[] }>()
let validateTimer: ReturnType<typeof setTimeout> | undefined

const validation = usePipelineValidation(draftGraph)

watch([graphKey, savedGraphKey], () => {
    clearTimeout(validateTimer)
    validateTimer = undefined
    if (!graphChanged.value) {
        draftGraph.value = undefined
        draftResult.value = undefined
        return
    }
    validateTimer = setTimeout(() => {
        validateTimer = undefined
        // Edited away and back to the graph whose check failed: the query key
        // stays the same, so nothing would ask again. A cached answer stays.
        const sameFailedGraph =
            draftGraph.value !== undefined &&
            graphKeyOf(draftGraph.value) === graphKey.value &&
            validation.isError.value
        draftGraph.value = fromFlow(nodes.value, edges.value)
        if (sameFailedGraph) void validation.refetch()
    }, VALIDATE_DELAY_MS)
})

// Only the answer for the current draftGraph: the query is keyed by it.
watch(
    () => validation.data.value,
    (d) => {
        if (d && graphChanged.value) draftResult.value = d
    }
)

onBeforeUnmount(() => clearTimeout(validateTimer))

// What the editor shows: the unsaved changes' last answer while the graph
// has changes, the saved version's otherwise (and before the first answer).
// Problem pointers index into `graph`, the graph they were computed on.
const status = computed(() => {
    const d = graphChanged.value ? draftResult.value : undefined
    if (d) return { draft: true, valid: d.valid, problems: d.problems, graph: d.graph }
    const p = saved.value
    return p ? { draft: false, valid: p.valid, problems: p.problems, graph: p.graph } : undefined
})

// Why the check of the current draftGraph failed, '' when it did not: the
// query is keyed by draftGraph, so its error is that graph's. Not retried; the
// next graph edit checks again.
const checkError = computed(() =>
    graphChanged.value && validation.isError.value ? apiErrorMessage(validation.error.value) : ''
)

// The problems shown do not cover the graph: the saved version's for graph
// changes, or an older draft's while the check of a later one waits, runs or
// after it failed.
const problemsStale = computed(
    () =>
        graphChanged.value &&
        (status.value?.draft === false ||
            !!checkError.value ||
            (status.value !== undefined && graphKeyOf(status.value.graph) !== graphKey.value))
)

// --- Problems ---

const problemsVisible = ref(false)

const problemIndex = computed(() =>
    status.value
        ? problemsByElement(status.value.problems, status.value.graph)
        : { nodes: {}, edges: {}, graph: [] }
)

function titleOf(n: FlowNode) {
    return nodeTitle(typeById.value.get(n.data.nodeType), n.data.settings, n.data.nodeType)
}

const nodeLabels = computed(() => Object.fromEntries(nodes.value.map((n) => [n.id, titleOf(n)])))

// The wires on the canvas, like nodeLabels: a problem of a wire removed since
// the save has no label, so it reads as a deleted wire and selects nothing.
const edgeLabels = computed(() => {
    const out: Record<string, string> = {}
    for (const e of edges.value) {
        const from = nodeLabels.value[e.source] ?? e.source
        const to = nodeLabels.value[e.target] ?? e.target
        out[e.id] = `Wire ${from} → ${to}`
    }
    return out
})

// A problem's node or wire is selected on the canvas the way Vue Flow selects
// a clicked one, which deselects everything else; its node shows in the side
// panel, its wire leaves the panel empty, as a click on the wire does. The
// canvas then pans to it if it is out of view: a node's centre, a wire's
// middle between the centres of its nodes.
function selectProblem(t: ProblemTarget) {
    const f = flow.value
    if (t.kind === 'node') {
        selectedId.value = t.id
        const n = f?.findNode(t.id)
        if (!f || !n) return
        f.addSelectedNodes([n])
        reveal(f, nodeCentre(n))
        return
    }
    selectedId.value = undefined
    const e = f?.findEdge(t.id)
    if (!f || !e) return
    f.addSelectedEdges([e])
    const from = f.findNode(e.source)
    const to = f.findNode(e.target)
    if (from && to) reveal(f, midpoint(nodeCentre(from), nodeCentre(to)))
}

function nodeCentre(n: GraphNode): Point {
    const { x, y } = n.computedPosition
    return centreOf({ x, y, ...n.dimensions })
}

// Centres the canvas on a flow point it does not show, keeping the zoom.
function reveal(f: VueFlowStore, p: Point) {
    const rect = canvas.value?.getBoundingClientRect()
    const viewport = f.getViewport()
    if (!rect || isInView(p, viewport, rect)) return
    void f.setCenter(p.x, p.y, { zoom: viewport.zoom, duration: 300 })
}

// An edge is coloured by its source port's type, and red when it has a problem.
function edgeClass(e: FlowEdge) {
    const src = nodes.value.find((n) => n.id === e.source)
    const st = src && typeById.value.get(src.data.nodeType)
    const ports = st ? outputsOf(st, src.data.settings) : []
    const t = ports.find((p) => p.name === e.sourceHandle)?.type ?? 'unknown'
    return problemIndex.value.edges[e.id] ? `edge-${t} edge-problem` : `edge-${t}`
}

function decorateEdges() {
    edges.value = edges.value.map((e) => ({ ...e, class: edgeClass(e) }))
}

watch([problemIndex, typeById], decorateEdges)

// --- Canvas ---

const wiredInputs = computed(() => {
    const out: Record<string, string[]> = {}
    for (const e of edges.value) (out[e.target] ??= []).push(e.targetHandle)
    return out
})

// The input handles of each node with a repeatable input, as PipelineNode
// draws them. Vue Flow measures a node's handles when the node mounts or
// resizes; when an instance is added or removed it is told to measure that
// node again, so a wire reaches a new handle and none snaps to a removed one.
const repeatHandles = computed(() => {
    const out: Record<string, string> = {}
    for (const n of nodes.value) {
        const t = typeById.value.get(n.data.nodeType)
        if (!t?.inputs.some((p) => p.repeat)) continue
        out[n.id] = inputHandles(t, wiredInputs.value[n.id] ?? [])
            .map((h) => h.name)
            .join(' ')
    }
    return out
})

watch(
    repeatHandles,
    (now, before) => {
        const changed = Object.keys(now).filter((id) => id in before && now[id] !== before[id])
        if (changed.length > 0) flow.value?.updateNodeInternals(changed)
    },
    { flush: 'post' }
)

function isValidConnection(c: Candidate) {
    return canConnect(types.value, nodes.value, edges.value, c)
}

function onConnect(c: Connection) {
    if (!c.sourceHandle || !c.targetHandle || !isValidConnection(c)) return
    const e: FlowEdge = {
        id: crypto.randomUUID(),
        source: c.source,
        sourceHandle: c.sourceHandle,
        target: c.target,
        targetHandle: c.targetHandle
    }
    edges.value = [...edges.value, { ...e, class: edgeClass(e) }]
}

// Vue Flow hands back its own node and edge objects; the graph fields are ours.
function onNodes(v: unknown) {
    nodes.value = v as FlowNode[]
}
function onEdges(v: unknown) {
    edges.value = v as CanvasEdge[]
}

function patchData(nodeId: string, f: (d: FlowNode['data']) => FlowNode['data']) {
    nodes.value = nodes.value.map((n) => (n.id === nodeId ? { ...n, data: f(n.data) } : n))
}

// --- Editing a node ---

const editId = ref<string>()
const editVisible = ref(false)
const editing = computed(() => nodes.value.find((n) => n.id === editId.value))

function openEdit(nodeId: string) {
    selectedId.value = nodeId
    editId.value = nodeId
    editVisible.value = true
}

// The dialog's values replace the node's; a wire the edit broke (one that
// fitted before, such as from a property whose type changed) is dropped. A
// wire that already did not fit stays, so its problem stays listed.
function applyEdit(settings: Record<string, unknown>, inputs: Record<string, unknown>) {
    const nodeId = editId.value
    if (!nodeId) return
    const fitted = new Set(fittingEdges(types.value, nodes.value, edges.value).map((e) => e.id))
    patchData(nodeId, (d) => ({ ...d, settings, inputs }))
    const fits = new Set(fittingEdges(types.value, nodes.value, edges.value).map((e) => e.id))
    edges.value = edges.value.filter((e) => !fitted.has(e.id) || fits.has(e.id))
    decorateEdges()
}

// The node each wired value input of the selected node gets its value from.
const selectedWiredFrom = computed(() => {
    const out: Record<string, string> = {}
    for (const e of edges.value) {
        if (e.target !== selectedId.value) continue
        out[e.targetHandle] = nodeLabels.value[e.source] ?? e.source
    }
    return out
})

function removeNode(nodeId: string) {
    nodes.value = nodes.value.filter((n) => n.id !== nodeId)
    edges.value = edges.value.filter((e) => e.source !== nodeId && e.target !== nodeId)
    if (selectedId.value === nodeId) selectedId.value = undefined
}

const selected = computed(() => nodes.value.find((n) => n.id === selectedId.value))

// The viewport centre, stepped down-right for each node already there so
// clicked-in nodes don't hide each other.
function centre(): XY {
    const rect = canvas.value?.getBoundingClientRect()
    if (!flow.value || !rect) return { x: 0, y: 0 }
    const c = flow.value.screenToFlowCoordinate({
        x: rect.left + rect.width / 2,
        y: rect.top + rect.height / 2
    })
    const near = (n: FlowNode) =>
        Math.abs(n.position.x - c.x) < 200 && Math.abs(n.position.y - c.y) < 200
    const step = 40 * nodes.value.filter(near).length
    return { x: c.x + step, y: c.y + step }
}

// Fit the saved graph on open; an empty one stays at zoom 1.
function onInit(store: VueFlowStore) {
    flow.value = store
    if (nodes.value.length) store.fitView({ maxZoom: 1, padding: 0.2 })
}

function addNode(typeId: string, at?: XY) {
    const t = typeById.value.get(typeId)
    if (!t) return
    const n = newNode(t, at ?? centre(), nodes.value)
    nodes.value = [...nodes.value, n]
    selectedId.value = n.id
}

function onDragOver(e: DragEvent) {
    if (!e.dataTransfer?.types.includes(NODE_TYPE_MIME)) return
    e.preventDefault()
    e.dataTransfer.dropEffect = 'copy'
}

function onDrop(e: DragEvent) {
    const typeId = e.dataTransfer?.getData(NODE_TYPE_MIME)
    if (!typeId) return
    e.preventDefault()
    const at = flow.value?.screenToFlowCoordinate({ x: e.clientX, y: e.clientY })
    addNode(typeId, at)
}

// --- Save ---

async function save() {
    if (deleted.value) return
    errors.value = {}
    saving.value = true
    const input = {
        name: name.value.trim(),
        description: description.value,
        graph: fromFlow(nodes.value, edges.value)
    }
    try {
        const p = await updatePipeline.mutateAsync({ id: id.value, input })
        saved.value = p
        if (name.value.trim() === p.name) name.value = p.name
        savedSnapshot.value = snapshot(p.name, p.description, input.graph)
        savedGraphKey.value = graphKeyOf(input.graph)
        toast.add({
            severity: p.valid ? 'success' : 'warn',
            summary: 'Pipeline saved',
            detail: p.valid
                ? undefined
                : 'It has problems, listed under Invalid in the top bar; it cannot run until they are fixed.',
            life: 3000
        })
    } catch (err) {
        const fields = apiErrorStatus(err) === 422 ? fieldErrors(err) : {}
        errors.value = fields
        const others = Object.entries(fields)
            .filter(([k]) => k !== 'name' && k !== 'description')
            .map(([, v]) => v)
        toast.add({
            severity: 'error',
            summary: 'The pipeline could not be saved',
            detail: others.length ? others.join(' ') : apiErrorMessage(err),
            life: 5000
        })
    } finally {
        saving.value = false
    }
}

// --- Preview ---

// A dry run of the saved pipeline, as on the pipeline page, with empty
// properties so the server uses the stored defaults. It runs what is saved, so
// any unsaved change (a name or description too) holds it back until Save.
// The run then shows in the run dialog on this page, which follows it through
// the pipeline's runs, read only while the dialog is open.
const previewPipeline = usePreviewPipeline()
const previewVisible = ref(false)
// The run as the preview request answered it, until the runs list has it.
const previewRun = ref<JobRun | null>(null)
// When the preview request answered (ms since the epoch): a runs list fetched
// before then may hold a reused run in an older state.
const previewAnsweredAt = ref(0)
const previewRuns = usePipelineRuns(id, previewVisible)

const previewDisabled = computed(
    () => !saved.value || deleted.value || saving.value || dirty.value || !saved.value.valid
)

// Why Preview is disabled, or what it does: the wrapper's tooltip (a disabled
// button shows none) and the button's description.
const previewHint = computed(() => {
    if (deleted.value) return refreshError.value
    if (saving.value) return 'Wait for the save to finish: a preview runs the saved pipeline'
    if (dirty.value) return 'Save your changes first: a preview runs the saved pipeline'
    if (saved.value && !saved.value.valid) return 'Fix the problems first to preview the pipeline'
    return 'Preview the saved pipeline: what it would read and write, writing no files'
})

// The open run as the latest poll sees it, so the dialog's status follows it.
// Only a list fetched after the request answered counts (the same millisecond
// too, as a refetch that quick is the likelier case): the cached one can still
// show a reused run as it was before (waiting while it now runs).
const openPreview = computed(() => {
    const run = previewRun.value
    if (!run || previewRuns.dataUpdatedAt.value < previewAnsweredAt.value) return run
    return previewRuns.data.value?.find((r) => r.id === run.id) ?? run
})

// Once the pipeline is deleted its runs stop polling, so the open dialog keeps
// its last snapshot; it says why, with the editor's own notice.
const previewNotice = computed(() => (deleted.value ? refreshError.value : ''))

async function preview() {
    const p = saved.value
    if (!p || previewDisabled.value) return
    try {
        const { run, reused } = await previewPipeline.mutateAsync({ id: p.id, properties: {} })
        // The editor moved to another pipeline meanwhile: this run is not its.
        if (id.value !== p.id) return
        previewAnsweredAt.value = Date.now()
        previewRun.value = run
        previewVisible.value = true
        // A new preview needs no toast: the dialog opening says it started.
        if (reused) toast.add(previewStartedToast(true))
    } catch (err) {
        const names = apiErrorStatus(err) === 422 ? propertiesOfRunErrors(fieldErrors(err)) : []
        if (names.length) {
            toast.add(missingValuesToast(p.id, `${p.name} needs values to preview`, names))
            return
        }
        toast.add({
            severity: 'error',
            summary: 'The preview could not be started',
            detail: apiErrorMessage(err),
            life: 5000
        })
    }
}

// Another pipeline: its preview dialog is not this one's.
watch(id, () => {
    previewVisible.value = false
    previewRun.value = null
})

// --- Leaving with unsaved changes ---

function confirmLeave(): Promise<boolean> {
    return new Promise((resolve) =>
        confirm.require({
            header: 'Unsaved changes',
            message: 'Leave the editor and discard the unsaved changes?',
            icon: 'pi pi-exclamation-triangle',
            rejectProps: { label: 'Stay', severity: 'secondary', text: true },
            acceptProps: { label: 'Discard changes', severity: 'danger' },
            accept: () => resolve(true),
            reject: () => resolve(false),
            onHide: () => resolve(false)
        })
    )
}

onBeforeRouteLeave(() => (dirty.value ? confirmLeave() : true))
onBeforeRouteUpdate(() => (dirty.value ? confirmLeave() : true))

function onBeforeUnload(e: BeforeUnloadEvent) {
    if (!dirty.value) return
    e.preventDefault()
    // Older browsers show the prompt only with returnValue set.
    e.returnValue = ''
}

onMounted(() => window.addEventListener('beforeunload', onBeforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', onBeforeUnload))

// --- Loading ---

// Load a pipeline when it is a new one, or a newer version of the open one
// and nothing is being edited: a refetch of what was just saved changes
// nothing, so it must not reset the canvas. A newer version is a new updatedAt
// or different content: saving a property's default (from the pipeline page)
// leaves updatedAt alone, and a later Save must not put the old default back.
// It runs load during setup, so it must come after everything load reads.
watch(
    () => query.data.value,
    (p) => {
        if (!p) return
        const open = saved.value
        const newer = p.updatedAt !== open?.updatedAt || snapshotOf(p) !== savedSnapshot.value
        if (!open || p.id !== open.id || (!dirty.value && newer)) load(p)
    },
    { immediate: true }
)
</script>

<template>
    <div class="editor">
        <Teleport defer :to="`#${APP_HEADER_CONTEXT_ID}`">
            <div class="editor-header">
                <div class="editor-header-row">
                    <RouterLink
                        :to="{ name: 'pipeline', params: { id } }"
                        class="back"
                        aria-label="Back to the pipeline"
                        title="Back to the pipeline"
                        data-test="editor-back"
                    >
                        <i class="pi pi-arrow-left" aria-hidden="true" />
                    </RouterLink>
                    <template v-if="saved">
                        <button
                            type="button"
                            class="info"
                            :aria-label="infoLabel"
                            aria-haspopup="dialog"
                            :title="description || 'Edit the name and description'"
                            data-test="pipeline-info"
                            @click="infoVisible = true"
                        >
                            <span class="info-name">{{ name || 'Unnamed' }}</span>
                            <i class="pi pi-pencil" aria-hidden="true" />
                            <Badge
                                v-if="infoRefused"
                                value="!"
                                severity="danger"
                                size="small"
                                aria-hidden="true"
                                data-test="pipeline-info-error"
                            />
                        </button>
                        <div class="head-status">
                            <Tag
                                v-if="dirty"
                                value="Unsaved changes"
                                icon="pi pi-pencil"
                                severity="warn"
                                title="Unsaved changes"
                                data-test="unsaved"
                            />
                            <Tag
                                v-if="checkError"
                                value="Not checked"
                                icon="pi pi-exclamation-triangle"
                                severity="warn"
                                :title="`Your changes could not be checked: ${checkError}`"
                                data-test="not-checked"
                            />
                            <Button
                                v-if="status && !status.valid"
                                label="Invalid"
                                icon="pi pi-exclamation-circle"
                                severity="danger"
                                size="small"
                                aria-haspopup="dialog"
                                :title="
                                    status.draft
                                        ? 'Show the problems of the unsaved changes'
                                        : 'Show the problems of the saved version'
                                "
                                data-test="pipeline-invalid"
                                @click="problemsVisible = true"
                            />
                            <span
                                class="preview-hint"
                                :title="previewHint"
                                data-test="pipeline-preview-hint"
                            >
                                <Button
                                    label="Preview"
                                    icon="pi pi-eye"
                                    severity="secondary"
                                    size="small"
                                    aria-haspopup="dialog"
                                    aria-describedby="pipeline-preview-description"
                                    :loading="previewPipeline.isPending.value"
                                    :disabled="previewDisabled"
                                    data-test="pipeline-preview"
                                    @click="preview"
                                />
                                <span id="pipeline-preview-description" class="sr-only">
                                    {{ previewHint }}
                                </span>
                            </span>
                            <Button
                                label="Save"
                                icon="pi pi-save"
                                severity="secondary"
                                size="small"
                                :loading="saving"
                                :disabled="deleted"
                                data-test="pipeline-save"
                                @click="save"
                            />
                        </div>
                    </template>
                </div>
            </div>
        </Teleport>

        <Message
            v-if="loadError"
            severity="error"
            :closable="false"
            class="load-error"
            data-test="load-error"
        >
            {{ loadError }}
        </Message>

        <Message
            v-if="refreshError"
            severity="warn"
            :closable="false"
            class="refresh-error"
            data-test="refresh-error"
        >
            {{ refreshError }}
        </Message>

        <div v-if="saved" class="editor-body">
            <aside class="side left">
                <NodePalette :types="types" @add="addNode" />
            </aside>

            <div ref="canvas" class="canvas" @dragover="onDragOver" @drop="onDrop">
                <VueFlow
                    :nodes="nodes"
                    :edges="edges"
                    :connection-mode="ConnectionMode.Strict"
                    :is-valid-connection="isValidConnection"
                    :delete-key-code="['Delete', 'Backspace']"
                    :min-zoom="0.2"
                    @update:nodes="onNodes"
                    @update:edges="onEdges"
                    @connect="onConnect"
                    @node-click="selectedId = $event.node.id"
                    @node-double-click="openEdit($event.node.id)"
                    @edge-click="selectedId = undefined"
                    @pane-click="selectedId = undefined"
                    @init="onInit"
                >
                    <template #node-pipeline="np">
                        <PipelineNode
                            :id="np.id"
                            :data="np.data"
                            :selected="np.selected"
                            :node-type="typeById.get(np.data.nodeType)"
                            :wired="wiredInputs[np.id] ?? []"
                            :problems="problemIndex.nodes[np.id] ?? []"
                        />
                    </template>
                </VueFlow>
            </div>

            <aside class="side right">
                <NodeDetailsPanel
                    v-if="selected"
                    :node="selected"
                    :title="titleOf(selected)"
                    :node-type="typeById.get(selected.data.nodeType)"
                    :wired-from="selectedWiredFrom"
                    @edit="openEdit(selected.id)"
                    @remove="removeNode(selected.id)"
                />
                <p v-else class="muted hint">
                    Select a node to see its settings; double-click it to edit them. Drag between
                    sockets of the same colour to wire nodes; Delete removes the selection.
                </p>
            </aside>

            <NodeEditDialog
                v-model:visible="editVisible"
                :node="editing"
                :node-type="editing && typeById.get(editing.data.nodeType)"
                :title="editing ? titleOf(editing) : ''"
                :wired="editing ? (wiredInputs[editing.id] ?? []) : []"
                @apply="applyEdit"
            />

            <PipelineInfoDialog
                v-model:visible="infoVisible"
                :name="name"
                :description="description"
                :errors="infoErrors"
                @apply="applyInfo"
            />

            <ProblemsDialog
                v-model:visible="problemsVisible"
                :index="problemIndex"
                :node-labels="nodeLabels"
                :edge-labels="edgeLabels"
                :draft="status?.draft ?? false"
                :stale="problemsStale"
                :check-error="checkError"
                @select="selectProblem"
            />

            <JobRunLogDialog
                v-model:visible="previewVisible"
                :run="openPreview"
                :title="saved.name"
                :notice="previewNotice"
            />
        </div>

        <RunMissingValuesToast />
    </div>
</template>

<style scoped>
/* Fills the area under the top bar (the route is fullWidth): palette |
   canvas | settings. */
.editor {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
}

/* The header controls, teleported into the top bar's context region: they
   fill it in one row (the bar has a fixed height), on the bar's colours. The
   header is a size container, so the icon-only rule at the end follows the
   room the bar leaves it, not the window's width; a container cannot style
   itself, so the row inside it carries the layout. */
.editor-header {
    display: flex;
    flex: 1;
    align-items: center;
    min-width: 0;
    container: editor-header / inline-size;
}
.editor-header-row {
    display: flex;
    flex: 1;
    align-items: center;
    gap: 0.5rem;
    min-width: 0;
}
.back {
    display: inline-flex;
    flex-shrink: 0;
    align-items: center;
    justify-content: center;
    width: 2.25rem;
    height: 2.25rem;
    border-radius: var(--app-radius);
    color: inherit;
    text-decoration: none;
    transition: background 0.15s;
}
/* The name button, on the bar's colours like the back link: the name, cut
   with an ellipsis when long, and a pencil. */
.info {
    display: inline-flex;
    flex: 0 1 auto;
    align-items: center;
    gap: 0.5rem;
    min-width: 0;
    max-width: 24rem;
    height: 2.25rem;
    padding: 0 0.625rem;
    border: none;
    border-radius: var(--app-radius);
    background: none;
    color: inherit;
    font: inherit;
    font-weight: 600;
    cursor: pointer;
    transition: background 0.15s;
}
.info-name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}
/* Only the name gives way: the pencil and the error mark keep their size. */
.info > :not(.info-name) {
    flex-shrink: 0;
}
.back:hover,
.info:hover {
    background: color-mix(in srgb, currentColor 18%, transparent);
}
.back:focus-visible,
.info:focus-visible {
    outline: 2px solid currentColor;
    outline-offset: 2px;
}
.head-status {
    display: flex;
    flex-shrink: 0;
    align-items: center;
    gap: 0.5rem;
    margin-left: auto;
}
/* Holds Preview's hint as a tooltip: a disabled button gets no pointer
   events in some browsers, so the hover lands on this wrapper instead. */
.preview-hint {
    display: inline-flex;
}
.preview-hint :deep(.p-button:disabled) {
    pointer-events: none;
}
.load-error {
    margin: 1rem;
}
.refresh-error {
    flex-shrink: 0;
    margin: 0.5rem 1rem;
}

.editor-body {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: 15rem minmax(0, 1fr) 18rem;
    grid-template-rows: minmax(0, 1fr);
    grid-template-areas: 'left canvas right';
}
.side {
    min-height: 0;
    overflow-y: auto;
    background: var(--app-panel);
}
.side.left {
    grid-area: left;
    border-right: 1px solid var(--app-border);
}
.side.right {
    grid-area: right;
    border-left: 1px solid var(--app-border);
}
.hint {
    padding: 0.75rem;
    font-size: 0.85rem;
}
.canvas {
    grid-area: canvas;
    position: relative;
    min-height: 0;
    height: 100%;
    background-color: var(--app-background);
    background-image: radial-gradient(var(--app-border) 1px, transparent 1px);
    background-size: 20px 20px;
}

/* The custom node draws its own box. */
.canvas :deep(.vue-flow__node-pipeline) {
    padding: 0;
    border: none;
    background: none;
}
/* Wires coloured like their sockets; red with a problem. */
.canvas :deep(.vue-flow__edge-path) {
    stroke-width: 2;
}
.canvas :deep(.edge-file .vue-flow__edge-path) {
    stroke: var(--c-sky-500);
}
.canvas :deep(.edge-path .vue-flow__edge-path) {
    stroke: var(--c-amber-500);
}
.canvas :deep(.edge-text .vue-flow__edge-path) {
    stroke: var(--c-emerald-500);
}
.canvas :deep(.edge-number .vue-flow__edge-path) {
    stroke: var(--c-violet-500);
}
.canvas :deep(.edge-bool .vue-flow__edge-path) {
    stroke: var(--c-pink-500);
}
.canvas :deep(.edge-list .vue-flow__edge-path) {
    stroke: var(--c-orange-500);
}
.canvas :deep(.edge-video .vue-flow__edge-path) {
    stroke: var(--c-indigo-500);
}
.canvas :deep(.edge-audio .vue-flow__edge-path) {
    stroke: var(--c-lime-500);
}
.canvas :deep(.edge-subtitle .vue-flow__edge-path) {
    stroke: var(--c-fuchsia-500);
}
.canvas :deep(.edge-problem .vue-flow__edge-path) {
    stroke: var(--app-danger);
    stroke-dasharray: 6 4;
}
.canvas :deep(.vue-flow__edge.selected .vue-flow__edge-path) {
    stroke-width: 3;
}

@media (max-width: 900px) {
    .editor-body {
        grid-template-columns: 12rem minmax(0, 1fr);
        grid-template-areas:
            'left canvas'
            'right right';
        grid-template-rows: minmax(0, 1fr) auto;
    }
}

/* A narrow header: its buttons and tags show their icon only; the label
   stays for screen readers (a Button's aria-label is its label, the name
   button has its own). With every tag and button labelled (Unsaved changes,
   Not checked, Invalid, Preview, Save) the row needs about 686px beside the
   back link and a name button squeezed to its pencil and error mark; 720px
   leaves the name a few letters before the labels go. */
@container editor-header (max-width: 720px) {
    .editor-header-row,
    .head-status {
        gap: 0.25rem;
    }
    .info-name,
    .head-status :deep(.p-button-label),
    .head-status :deep(.p-tag-label) {
        position: absolute;
        width: 1px;
        height: 1px;
        overflow: hidden;
        clip-path: inset(50%);
        white-space: nowrap;
    }
}

/* A tighter step for a very narrow header (from a 360px window the bar
   leaves it about 235px): icon only, with all five controls (Unsaved
   changes, Not checked, Invalid, Preview, Save) the row needs 244px, so the
   gaps shrink and the back link and the buttons lose some side room. The
   row then needs 216px with the name button's pencil (measured in
   Chrome). */
@container editor-header (max-width: 280px) {
    .editor-header-row,
    .head-status {
        gap: 0.125rem;
    }
    .back {
        width: 1.75rem;
    }
    .head-status :deep(.p-button) {
        padding-left: 0.375rem;
        padding-right: 0.375rem;
    }
}
</style>
