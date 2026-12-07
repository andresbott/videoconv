// Pure helpers of the pipeline editor: the mapping between the stored graph
// document and Vue Flow's nodes and edges, the connection check the canvas
// offers while dragging a wire, and the placement of the server's problems.
//
// The server is the authority on validity: canConnect only spares the user
// wires the server would flag anyway.

import { apiErrorMessage, apiErrorStatus } from '@/lib/apiError'
import type {
    Graph,
    GraphProblem,
    NodePort,
    NodeSetting,
    NodeType,
    Pipeline
} from '@/lib/api/types'

export interface XY {
    x: number
    y: number
}

/** A graph node as Vue Flow holds it: one custom node type, the document's values in data. */
export type FlowNode = {
    id: string
    type: 'pipeline'
    position: XY
    data: {
        nodeType: string
        settings: Record<string, unknown>
        inputs: Record<string, unknown>
    }
}

/** A graph edge as Vue Flow holds it; the handles are the port names. */
export type FlowEdge = {
    id: string
    source: string
    sourceHandle: string
    target: string
    targetHandle: string
}

/**
 * A wire being drawn, as Vue Flow describes it (handles may be missing). Vue
 * Flow also re-checks every edge it is handed; those carry their id.
 */
export interface Candidate {
    id?: string
    source: string
    sourceHandle?: string | null
    target: string
    targetHandle?: string | null
}

export interface ProblemIndex {
    /** Problem details by node id. */
    nodes: Record<string, string[]>
    /** Problem details by edge id. */
    edges: Record<string, string[]>
    /** Problems of the whole graph, or of nothing the editor can point at. */
    graph: string[]
}

/** The node or edge (wire) of a problem, which the editor selects. */
export interface ProblemTarget {
    kind: 'node' | 'edge'
    id: string
}

export const GRAPH_VERSION = 1

/** The drag data type carrying a node type id from the palette to the canvas. */
export const NODE_TYPE_MIME = 'application/x-videoconv-node-type'

export function toFlow(g: Graph): { nodes: FlowNode[]; edges: FlowEdge[] } {
    return {
        nodes: g.nodes.map((n) => ({
            id: n.id,
            type: 'pipeline',
            position: { x: n.position.x, y: n.position.y },
            data: {
                nodeType: n.type,
                settings: { ...n.settings },
                inputs: { ...n.inputs }
            }
        })),
        edges: g.edges.map((e) => ({
            id: e.id,
            source: e.from.node,
            sourceHandle: e.from.port,
            target: e.to.node,
            targetHandle: e.to.port
        }))
    }
}

function portKey(node: string, port: string) {
    return `${node}\u0000${port}`
}

/**
 * The graph document of the canvas. Only the document's fields are kept (Vue
 * Flow adds its own state to what it hands back), positions are rounded, edges
 * whose node is gone are dropped, and so are inline values of wired inputs.
 */
export function fromFlow(nodes: FlowNode[], edges: FlowEdge[]): Graph {
    const ids = new Set(nodes.map((n) => n.id))
    const kept = edges.filter((e) => ids.has(e.source) && ids.has(e.target))
    const wired = new Set(kept.map((e) => portKey(e.target, e.targetHandle)))
    return {
        version: GRAPH_VERSION,
        nodes: nodes.map((n) => ({
            id: n.id,
            type: n.data.nodeType,
            position: { x: Math.round(n.position.x), y: Math.round(n.position.y) },
            settings: { ...n.data.settings },
            inputs: Object.fromEntries(
                Object.entries(n.data.inputs).filter(([port]) => !wired.has(portKey(n.id, port)))
            )
        })),
        edges: kept.map((e) => ({
            id: e.id,
            from: { node: e.source, port: e.sourceHandle },
            to: { node: e.target, port: e.targetHandle }
        }))
    }
}

/**
 * g with every node at 0,0. Positions change nothing the server checks, so a
 * validation is keyed and sent without them: a node move alone asks nothing.
 */
export function withoutPositions(g: Graph): Graph {
    return { ...g, nodes: g.nodes.map((n) => ({ ...n, position: { x: 0, y: 0 } })) }
}

/** The setting of a property node that chooses the type of its value. */
export const PROPERTY_TYPE_SETTING = 'type'

/** The setting of a list property that holds its choices; other types ignore it. */
export const PROPERTY_OPTIONS_SETTING = 'options'

/** The value types a property can have, as the server names them. */
export const VALUE_TYPES = ['text', 'number', 'bool', 'path', 'list'] as const
export type ValueType = (typeof VALUE_TYPES)[number]

/** How a value type is shown to the user. */
export const VALUE_TYPE_LABELS: Record<ValueType, string> = {
    text: 'Text',
    number: 'Number',
    bool: 'Toggle',
    path: 'Folder',
    list: 'List'
}

function isValueType(v: unknown): v is ValueType {
    return typeof v === 'string' && (VALUE_TYPES as readonly string[]).includes(v)
}

/**
 * The value type of a property node, as the server computes it: its "type"
 * setting, else that setting's default, else the type of its output.
 */
export function propertyType(t: NodeType, settings: Record<string, unknown>): ValueType {
    const set = settings[PROPERTY_TYPE_SETTING]
    if (isValueType(set)) return set
    const def = t.settings.find((s) => s.name === PROPERTY_TYPE_SETTING)?.default
    if (isValueType(def)) return def
    const out = t.outputs[0]?.type
    return isValueType(out) ? out : 'text'
}

/**
 * The type of port p on a node of type t with the given settings, the
 * server's flowgraph.PortType: p's own type, or, when p takes it from a
 * select setting (typeFrom), the node's value of that setting when it is one
 * of its options, else the setting's default.
 */
export function portType(t: NodeType, settings: Record<string, unknown>, p: NodePort): string {
    if (!p.typeFrom) return p.type
    const s = t.settings.find((x) => x.name === p.typeFrom)
    if (!s) return p.type
    const v = settings[s.name]
    if (typeof v === 'string' && (s.options ?? []).includes(v)) return v
    return typeof s.default === 'string' ? s.default : p.type
}

/** ports with each one typed by the node's settings (portType); ports itself when none takes its type from one. */
function typedPorts(t: NodeType, settings: Record<string, unknown>, ports: NodePort[]): NodePort[] {
    if (!ports.some((p) => p.typeFrom)) return ports
    return ports.map((p) => (p.typeFrom ? { ...p, type: portType(t, settings, p) } : p))
}

/** A node's input ports, each typed by the node's settings (portType). */
export function inputsOf(t: NodeType, settings: Record<string, unknown>): NodePort[] {
    return typedPorts(t, settings, t.inputs)
}

/**
 * A node's output ports, with a property's value port typed by its "type"
 * setting and a port with typeFrom by that setting (portType).
 */
export function outputsOf(t: NodeType, settings: Record<string, unknown>): NodePort[] {
    if (t.role !== 'property') return typedPorts(t, settings, t.outputs)
    const vt = propertyType(t, settings)
    return t.outputs.map((p) => (p.stream ? p : { ...p, type: vt }))
}

/** Whether v is a value of type vt; for a list, any list of strings (even empty). */
export function acceptsValue(vt: ValueType, v: unknown): boolean {
    switch (vt) {
        case 'number':
            return typeof v === 'number'
        case 'bool':
            return typeof v === 'boolean'
        case 'list':
            return Array.isArray(v) && v.every((x) => typeof x === 'string')
        default:
            return typeof v === 'string'
    }
}

/**
 * The options of a list property: the strings of its "options" setting as
 * stored (the server compares a pick with them exactly), without blank or
 * repeated ones.
 */
export function propertyOptions(settings: Record<string, unknown>): string[] {
    const raw = settings[PROPERTY_OPTIONS_SETTING]
    if (!Array.isArray(raw)) return []
    const out: string[] = []
    for (const o of raw) {
        if (typeof o === 'string' && o.trim() !== '' && !out.includes(o)) out.push(o)
    }
    return out
}

/** Whether v is a value of the property: of its type, and for a list a non-empty pick of options. */
function fitsProperty(vt: ValueType, options: string[], v: unknown): boolean {
    if (!acceptsValue(vt, v)) return false
    if (vt !== 'list') return true
    const picked = v as string[]
    return picked.length > 0 && picked.every((x) => options.includes(x))
}

/** The base of a new property's name: its label's words without "property" ("folder"). */
function propertyBase(t: NodeType) {
    const words = t.label
        .toLowerCase()
        .split(/\s+/)
        .filter((w) => w && w !== 'property')
    return words.join('_') || 'property'
}

function copy<T>(v: T): T {
    return v === undefined ? v : (JSON.parse(JSON.stringify(v)) as T)
}

/**
 * A new node of type t at position, with the defaults of its active settings
 * (an inactive setting is stored only once it shows). A property gets
 * a name unique among the property names of `existing`: folder, folder2, …
 */
export function newNode(t: NodeType, position: XY, existing: FlowNode[] = []): FlowNode {
    const settings = withActiveDefaults(t, {})
    if (t.role === 'property') {
        const taken = new Set(
            existing.map((n) => n.data.settings.name).filter((v) => typeof v === 'string')
        )
        const base = propertyBase(t)
        let name = base
        for (let i = 2; taken.has(name); i++) name = `${base}${i}`
        settings.name = name
    }
    return {
        id: crypto.randomUUID(),
        type: 'pipeline',
        position: { x: position.x, y: position.y },
        data: { nodeType: t.id, settings, inputs: {} }
    }
}

// An instance of a repeatable input: the group, "_", then a whole number ≥ 1
// without a leading zero (audio_1, audio_12; not audio_0, audio_01, audio_x).
const INSTANCE_NAME = /^(.+)_([1-9]\d*)$/

/** The group and number of an instance name, the server's flowgraph.InstanceGroup. */
function instanceGroup(name: string): { group: string; n: number } | undefined {
    const m = INSTANCE_NAME.exec(name)
    return m ? { group: m[1]!, n: Number(m[2]) } : undefined
}

/**
 * The input port name stands for, the rule of the server's
 * flowgraph.InputPort: a plain port by its exact name; an instance group_N of
 * a repeatable port group as that port named group_N. The name of a
 * repeatable port itself is no input.
 */
export function instancePort(ports: NodePort[], name: string): NodePort | undefined {
    const plain = ports.find((p) => p.name === name)
    if (plain) return plain.repeat ? undefined : plain
    const inst = instanceGroup(name)
    const group = inst && ports.find((p) => p.name === inst.group)
    return group?.repeat ? { ...group, name } : undefined
}

/** An input socket a node draws: its handle id, its label and its port. */
export interface InputHandle {
    name: string
    label: string
    port: NodePort
}

/**
 * The input sockets of a node of type t whose wired inputs are `wired` and
 * whose settings are `settings` (which type a port with typeFrom), in socket
 * order: a plain input as it is; for a repeatable group, its wired
 * instances by number, labelled by position ("Audio 1", "Audio 2"), then one
 * free instance numbered after the highest. Instance names never change, so a
 * removed middle wire leaves a gap in the numbers but not in the labels.
 */
export function inputHandles(
    t: NodeType,
    wired: string[],
    settings: Record<string, unknown> = {}
): InputHandle[] {
    return inputsOf(t, settings).flatMap((p): InputHandle[] => {
        if (!p.repeat) return [{ name: p.name, label: p.label, port: p }]
        const ns = new Set<number>()
        for (const w of wired) {
            const inst = instanceGroup(w)
            if (inst?.group === p.name) ns.add(inst.n)
        }
        const numbers = [...ns].sort((a, b) => a - b)
        numbers.push((numbers.at(-1) ?? 0) + 1)
        return numbers.map((n, i) => {
            const name = `${p.name}_${n}`
            return { name, label: `${p.label} ${i + 1}`, port: { ...p, name } }
        })
    })
}

function portOf(
    types: NodeType[],
    nodes: FlowNode[],
    nodeId: string,
    side: 'inputs' | 'outputs',
    port: string | null | undefined
): NodePort | undefined {
    if (!port) return undefined
    const node = nodes.find((n) => n.id === nodeId)
    const t = node && types.find((x) => x.id === node.data.nodeType)
    if (!t) return undefined
    if (side === 'inputs') return instancePort(inputsOf(t, node.data.settings), port)
    return outputsOf(t, node.data.settings).find((p) => p.name === port)
}

/**
 * The edges whose ports still fit: after a property changes type, or a node
 * changes the setting its ports take their type from (a Merge's Type), its
 * wires between ports of different types are dropped, as the canvas would not
 * draw them.
 */
export function fittingEdges<E extends FlowEdge>(
    types: NodeType[],
    nodes: FlowNode[],
    edges: E[]
): E[] {
    return edges.filter((e) => {
        const out = portOf(types, nodes, e.source, 'outputs', e.sourceHandle)
        const inp = portOf(types, nodes, e.target, 'inputs', e.targetHandle)
        // keep what cannot be judged (an unknown type); the server reports it
        return !out || !inp || (out.type === inp.type && out.stream === inp.stream)
    })
}

/**
 * Whether the canvas lets the wire be drawn: an output into an input of the
 * same type and kind (an instance of a repeatable input takes its group's), no
 * self-loop, no second wire into a value input or an instance, and no wire
 * that already exists. An edge already on the canvas (its id is in
 * edges) is accepted as is: Vue Flow re-checks every edge it is handed and
 * would drop a saved wire the server flags, hiding the problem.
 */
export function canConnect(
    types: NodeType[],
    nodes: FlowNode[],
    edges: FlowEdge[],
    c: Candidate
): boolean {
    if (c.id !== undefined && edges.some((e) => e.id === c.id)) return true
    if (c.source === c.target) return false
    const out = portOf(types, nodes, c.source, 'outputs', c.sourceHandle)
    const inp = portOf(types, nodes, c.target, 'inputs', c.targetHandle)
    if (!out || !inp) return false
    if (out.type !== inp.type || out.stream !== inp.stream) return false
    const into = edges.filter((e) => e.target === c.target && e.targetHandle === c.targetHandle)
    if ((!inp.stream || inp.repeat) && into.length > 0) return false
    return !into.some((e) => e.source === c.source && e.sourceHandle === c.sourceHandle)
}

const NODE_POINTER = /^\/graph\/nodes\/(\d+)(?:\/|$)/
const EDGE_POINTER = /^\/graph\/edges\/(\d+)(?:\/|$)/

/**
 * The problems of a saved pipeline by the element they point at. The indexes
 * in the pointers are positions in g, the graph the problems were computed
 * on; anything not naming one of its nodes or edges belongs to the graph.
 */
export function problemsByElement(problems: GraphProblem[], g: Graph): ProblemIndex {
    const out: ProblemIndex = { nodes: {}, edges: {}, graph: [] }
    for (const p of problems) {
        const n = NODE_POINTER.exec(p.pointer)
        const node = n ? g.nodes[Number(n[1])] : undefined
        if (node) {
            ;(out.nodes[node.id] ??= []).push(p.detail)
            continue
        }
        const e = EDGE_POINTER.exec(p.pointer)
        const edge = e ? g.edges[Number(e[1])] : undefined
        if (edge) {
            ;(out.edges[edge.id] ??= []).push(p.detail)
            continue
        }
        out.graph.push(p.detail)
    }
    return out
}

/**
 * A node's title: its type's label plus its key setting, the name of a
 * property or the first select by its option label ("Re-encode H.265 · VAAPI"). An
 * unknown type shows its id.
 */
export function nodeTitle(
    t: NodeType | undefined,
    settings: Record<string, unknown>,
    typeId = ''
): string {
    if (!t) return typeId
    const select = t.role === 'property' ? undefined : t.settings.find((s) => s.kind === 'select')
    const key = t.role === 'property' ? 'name' : select?.name
    const v = key ? settings[key] : undefined
    if (typeof v !== 'string' || v === '') return t.label
    return `${t.label} · ${select ? optionLabel(select, v) : v}`
}

/** The catalogue by category, categories and types in catalogue order. */
export function groupByCategory(types: NodeType[]): { category: string; types: NodeType[] }[] {
    const groups: { category: string; types: NodeType[] }[] = []
    for (const t of types) {
        let g = groups.find((x) => x.category === t.category)
        if (!g) {
            g = { category: t.category, types: [] }
            groups.push(g)
        }
        g.types.push(t)
    }
    return groups
}

/** A property of a pipeline, as the run form asks for it. */
export interface PipelineProperty {
    name: string
    type: ValueType
    /** The choices of a list property (propertyOptions); absent for other types. */
    options?: string[]
    default?: unknown
}

/**
 * The properties of a graph, in node order; a node without a name is skipped.
 * A default that is not a value of the property (the wrong type, or for a list
 * not a non-empty pick of its options) is left out, as if missing.
 */
export function propertiesOf(g: Graph, types: NodeType[]): PipelineProperty[] {
    const out: PipelineProperty[] = []
    for (const n of g.nodes) {
        const t = types.find((x) => x.id === n.type)
        const name = n.settings.name
        if (!t || t.role !== 'property' || typeof name !== 'string' || name === '') continue
        const type = propertyType(t, n.settings)
        const options = type === 'list' ? propertyOptions(n.settings) : []
        const prop: PipelineProperty = type === 'list' ? { name, type, options } : { name, type }
        const def = n.settings.default
        out.push(fitsProperty(type, options, def) ? { ...prop, default: def } : prop)
    }
    return out
}

/**
 * Whether two property values are the same: lists item by item (a refetch
 * answers an equal default as a new array), anything else with ===.
 */
export function sameValue(a: unknown, b: unknown): boolean {
    if (Array.isArray(a) && Array.isArray(b))
        return a.length === b.length && a.every((x, i) => x === b[i])
    return a === b
}

/**
 * What makes a scheduled run of the pipeline fail, as the schedule dialog
 * warns about it: a fire runs with the saved values only, so an invalid
 * pipeline fails, and so does one with a property whose default is missing or
 * does not fit its type (each with its own message; a list's saved pick that is
 * empty or not among its options is worded like the server's check). Schedules can still be
 * added; fixing these later makes the next fire succeed.
 */
export function scheduleWarnings(
    p: Pick<Pipeline, 'valid' | 'graph'>,
    types: NodeType[]
): string[] {
    const out: string[] = []
    if (!p.valid)
        out.push('This pipeline has problems; scheduled runs will fail until you fix them.')
    for (const prop of propertiesOf(p.graph, types)) {
        if ('default' in prop) continue
        const node = p.graph.nodes.find(
            (n) =>
                n.settings.name === prop.name &&
                types.find((t) => t.id === n.type)?.role === 'property'
        )
        const saved = node?.settings.default
        if (saved === undefined)
            out.push(`${prop.name} has no saved value; scheduled runs will fail until it has one.`)
        else out.push(savedValueWarning(prop, saved))
    }
    return out
}

/** The schedule warning for a saved value that does not fit the property, worded like the server's check. */
function savedValueWarning(prop: PipelineProperty, saved: unknown): string {
    if (prop.type === 'list' && acceptsValue('list', saved)) {
        if ((saved as string[]).length === 0)
            return `${prop.name} has a saved value with nothing picked; scheduled runs will fail until at least one is picked.`
        return `${prop.name} has a saved value that is not one of the options: ${(prop.options ?? []).join(', ')}; scheduled runs will fail until it is fixed.`
    }
    return `${prop.name} has a saved value of the wrong type; scheduled runs will fail until it is fixed.`
}

const RUN_ERROR_PREFIX = 'properties/'

/** A run error's field as its property name ("properties/a~1b" → "a/b"), or undefined for another field. */
function runErrorProperty(field: string): string | undefined {
    if (!field.startsWith(RUN_ERROR_PREFIX)) return undefined
    return field.slice(RUN_ERROR_PREFIX.length).replace(/~1/g, '/').replace(/~0/g, '~')
}

/**
 * The property names of a run's 422 field errors (`fieldErrors` of the
 * problem): "properties/a~1b" → "a/b", in the server's order. Decoded straight
 * from the fields, as an object keyed by the names would move names that look
 * like numbers ("2") first.
 */
export function propertiesOfRunErrors(fields: Record<string, string>): string[] {
    return Object.keys(fields).flatMap((k) => runErrorProperty(k) ?? [])
}

/**
 * A run's 422 field errors (`fieldErrors` of the problem) by property name,
 * with the server's messages: "properties/a~1b" → "a/b"; other fields are left out.
 */
export function runErrorsByProperty(fields: Record<string, string>): Record<string, string> {
    return Object.fromEntries(
        Object.entries(fields).flatMap(([k, msg]) => {
            const name = runErrorProperty(k)
            return name === undefined ? [] : [[name, msg]]
        })
    )
}

/**
 * The notice of a pipeline page (or editor) whose refetch failed while it still
 * shows the pipeline loaded before: a 404 means it was deleted elsewhere.
 */
export function pipelineRefreshError(err: unknown): string {
    return apiErrorStatus(err) === 404
        ? 'This pipeline no longer exists.'
        : `Could not refresh this pipeline: ${apiErrorMessage(err)}`
}

/** The name of a copy of `name` that none of `taken` has: "X (copy)", "X (copy 2)", … */
export function copyName(name: string, taken: string[]): string {
    const used = new Set(taken)
    let n = `${name} (copy)`
    for (let i = 2; used.has(n); i++) n = `${name} (copy ${i})`
    return n
}

/**
 * The text shown for option v of a select: its label, else v itself (an
 * unlabelled option, or a stored value that is no option). Only own keys
 * count, so a value such as "constructor" is never read off the prototype.
 */
export function optionLabel(s: NodeSetting, v: string): string {
    const labels = s.optionLabels ?? {}
    return Object.hasOwn(labels, v) ? labels[v] : v
}

/** A select's dropdown entries, in the order of its options (never the label map's). */
export function selectOptions(s: NodeSetting): { label: string; value: string }[] {
    return (s.options ?? []).map((o) => ({ label: optionLabel(s, o), value: o }))
}

/** A setting or input value as read-only text; undefined shows as "—". */
export function displayValue(v: unknown): string {
    if (v === undefined || v === null || v === '') return '—'
    if (Array.isArray(v)) return v.length ? v.join(', ') : '—'
    if (typeof v === 'boolean') return v ? 'On' : 'Off'
    return String(v)
}

/** One line of a node's read-only view. */
export interface NodeField {
    label: string
    value: string
}

/**
 * A field of a node type, as its edit form and its read-only view list them: a
 * setting, or a value input with no setting of its own.
 */
export type FormField =
    { kind: 'setting'; setting: NodeSetting } | { kind: 'input'; port: NodePort }

/**
 * The fields of a node type in the one order the editor shows them in, so its
 * edit form and read-only view follow its sockets on the canvas: first the
 * settings with no socket, in catalogue order, then one field per value input in
 * socket order. An optional input is the setting of the same name (its value
 * while unwired), in the socket's place. Which fields show (wired inputs, a
 * property's options) is up to the caller.
 */
export function formFields(t: NodeType): FormField[] {
    const shadowed = (s: NodeSetting) => t.inputs.some((p) => p.optional && p.name === s.name)
    const out: FormField[] = t.settings
        .filter((s) => !shadowed(s))
        .map((setting) => ({ kind: 'setting', setting }))
    for (const port of t.inputs) {
        if (port.stream) continue
        if (!port.optional) {
            out.push({ kind: 'input', port })
            continue
        }
        const setting = t.settings.find((s) => s.name === port.name)
        if (setting) out.push({ kind: 'setting', setting })
    }
    return out
}

/**
 * Whether the node form shows setting s: a property's options only for a list,
 * and no setting an optional input shadows while that input is wired (the
 * wired value replaces it).
 */
export function showsSetting(
    t: NodeType,
    settings: Record<string, unknown>,
    s: NodeSetting,
    wired: string[]
): boolean {
    if (!settingActive(t, settings, s)) return false
    if (t.role === 'property' && s.name === PROPERTY_OPTIONS_SETTING)
        return propertyType(t, settings) === 'list'
    return !t.inputs.some((p) => p.optional && p.name === s.name && wired.includes(p.name))
}

/**
 * Whether setting s of type t is active, the rule of the server's
 * flowgraph.SettingActive: a setting with no showWhen always is; one with a
 * showWhen only while its controlling select's value (its stored value, else
 * its default) is one of showWhen.values and one of the select's options. An
 * inactive setting is not required, not checked, not passed to the node, and
 * hidden by the editor.
 */
export function settingActive(
    t: NodeType,
    settings: Record<string, unknown>,
    s: NodeSetting
): boolean {
    if (!s.showWhen) return true
    const { setting, values } = s.showWhen
    const c = t.settings.find((x) => x.name === setting)
    if (!c) return false
    const v = settings[c.name] ?? c.default
    return typeof v === 'string' && values.includes(v) && (c.options ?? []).includes(v)
}

/**
 * The settings to store for a node of type t: those of its active settings.
 * Inactive settings and keys that are no setting of t (left by an older
 * version of the type) are dropped.
 */
export function activeSettings(
    t: NodeType,
    settings: Record<string, unknown>
): Record<string, unknown> {
    const out: Record<string, unknown> = {}
    for (const s of t.settings) {
        if (s.name in settings && settingActive(t, settings, s)) out[s.name] = settings[s.name]
    }
    return out
}

/**
 * settings with the default (a copy) of each active setting that has no
 * value; every other key is kept as it is, inactive ones too.
 */
export function withActiveDefaults(
    t: NodeType,
    settings: Record<string, unknown>
): Record<string, unknown> {
    const out = { ...settings }
    for (const s of t.settings) {
        if (out[s.name] === undefined && s.default !== undefined && settingActive(t, out, s))
            out[s.name] = copy(s.default)
    }
    return out
}

/** Whether another setting of t shows by the value of setting `name`. */
export function controlsVisibility(t: NodeType, name: string): boolean {
    return t.settings.some((s) => s.showWhen?.setting === name)
}

/**
 * The read-only view of a node, in the order of formFields: each setting (an
 * optional one with no value shows its default, a required one shows as
 * missing, a select by its option label), a property's type by its label, and each value input with its
 * inline value or the wire it gets it from. Like the edit form, it shows a
 * property's options only for a list; a wired optional input shows the wire in
 * place of the setting it shadows.
 */
export function nodeFields(
    t: NodeType,
    data: FlowNode['data'],
    wiredFrom: Record<string, string> = {}
): NodeField[] {
    const wired = Object.keys(wiredFrom)
    return formFields(t).flatMap((f): NodeField[] => {
        if (f.kind === 'input') {
            const from = wiredFrom[f.port.name]
            const value = from ? `← ${from}` : displayValue(data.inputs[f.port.name])
            return [{ label: f.port.label, value }]
        }
        const s = f.setting
        const shadow = t.inputs.find((p) => p.optional && p.name === s.name)
        const from = shadow && wiredFrom[shadow.name]
        if (shadow && from) return [{ label: shadow.label, value: `← ${from}` }]
        if (!showsSetting(t, data.settings, s, wired)) return []
        if (t.role === 'property' && s.name === PROPERTY_TYPE_SETTING) {
            return [{ label: s.label, value: VALUE_TYPE_LABELS[propertyType(t, data.settings)] }]
        }
        const v = data.settings[s.name] ?? (s.required ? undefined : s.default)
        const shown = s.kind === 'select' && typeof v === 'string' ? optionLabel(s, v) : v
        return [{ label: s.label, value: displayValue(shown) }]
    })
}
