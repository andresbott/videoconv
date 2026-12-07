<script setup lang="ts">
import { computed, watch } from 'vue'
import { Handle, Position, useVueFlow } from '@vue-flow/core'
import type { NodePort, NodeType } from '@/lib/api/types'
import { displayValue, inputHandles, nodeTitle, outputsOf, type FlowNode } from '@/lib/pipelines'

// One node on the canvas: a handle per port, coloured by the port's type (a
// property's by the type it is set to, a port with typeFrom by the setting it
// names, such as a Merge's Type), a repeatable input as its wired
// instances plus one free one (inputHandles), and the value of each value input
// nothing is wired into, read only (an optional input has none: unwired, the
// node's setting of the same name applies). An error output, where the node
// sends the items it fails, has its label in the danger colour with a tooltip;
// its socket keeps its type's colour, as it wires like any output of its type.
// A double click opens the edit dialog.
const props = defineProps<{
    id: string
    data: FlowNode['data']
    selected?: boolean
    nodeType?: NodeType
    // The input ports that have a wire.
    wired: string[]
    problems: string[]
}>()

const title = computed(() => nodeTitle(props.nodeType, props.data.settings, props.data.nodeType))
const inputs = computed(() =>
    props.nodeType ? inputHandles(props.nodeType, props.wired, props.data.settings) : []
)
const outputs = computed(() =>
    props.nodeType ? outputsOf(props.nodeType, props.data.settings) : []
)

// Vue Flow measures a node's handles when the node mounts or resizes; when an
// instance of a repeatable input is added or removed it is told to measure this
// node again, once the handles are rendered, so a wire reaches a new handle and
// none snaps to a removed one.
const { updateNodeInternals } = useVueFlow()
watch(
    () => inputs.value.map((i) => i.name).join(' '),
    () => updateNodeInternals([props.id]),
    { flush: 'post' }
)

const errorOutputHint = 'Error output: the items this node fails leave here'

function inline(p: NodePort) {
    return !p.stream && !p.optional && !props.wired.includes(p.name)
}
</script>

<template>
    <div
        class="pipeline-node"
        :class="{ selected, 'has-problem': problems.length > 0, unknown: !nodeType }"
        :title="problems.join('\n') || undefined"
    >
        <header class="title">
            <span>{{ title }}</span>
            <i v-if="problems.length" class="pi pi-exclamation-circle" aria-label="Has problems" />
        </header>
        <div v-for="i in inputs" :key="`in-${i.name}`" class="port in">
            <Handle
                :id="i.name"
                type="target"
                :position="Position.Left"
                :class="['handle', `port-${i.port.type}`]"
            />
            <span class="port-label">{{ i.label }}</span>
            <span v-if="inline(i.port)" class="inline-value" :data-test="`inline-${i.name}`">
                {{ displayValue(data.inputs[i.name]) }}
            </span>
        </div>
        <div
            v-for="p in outputs"
            :key="`out-${p.name}`"
            class="port out"
            :class="{ 'error-output': p.error }"
        >
            <span class="port-label" :title="p.error ? errorOutputHint : undefined">{{
                p.label
            }}</span>
            <Handle
                :id="p.name"
                type="source"
                :position="Position.Right"
                :class="['handle', `port-${p.type}`]"
            />
        </div>
    </div>
</template>

<style scoped>
.pipeline-node {
    min-width: 12rem;
    max-width: 18rem;
    padding-bottom: 0.35rem;
    border: 1px solid var(--app-border);
    border-radius: var(--app-radius-lg);
    background: var(--app-panel);
    color: var(--app-text-primary);
    font-size: 0.8rem;
    box-shadow: var(--app-shadow);
}
.pipeline-node.selected {
    border-color: var(--app-accent);
    box-shadow: 0 0 0 2px var(--app-focus-ring);
}
.pipeline-node.has-problem {
    border-color: var(--app-danger);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--app-danger) 35%, transparent);
}
.pipeline-node.unknown {
    border-style: dashed;
}

.title {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    margin-bottom: 0.25rem;
    padding: 0.4rem 0.6rem;
    border-bottom: 1px solid var(--app-border);
    font-weight: 600;
}
.title .pi {
    color: var(--app-danger);
}

/* A port row; its handle sits on the node's edge, centred on the row. */
.port {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    padding: 0.2rem 0.75rem;
}
.port.out {
    align-items: flex-end;
}
.port-label {
    color: var(--app-text-muted);
}
.port.out.error-output .port-label {
    color: var(--app-danger);
}
.inline-value {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--app-font-mono, monospace);
}

.handle {
    width: 10px;
    height: 10px;
    border: 2px solid var(--app-panel);
}
/* Socket colours by type. */
.port-file {
    background: var(--c-sky-500);
}
.port-path {
    background: var(--c-amber-500);
}
.port-text {
    background: var(--c-emerald-500);
}
.port-number {
    background: var(--c-violet-500);
}
.port-bool {
    background: var(--c-pink-500);
}
.port-list {
    background: var(--c-orange-500);
}
.port-video {
    background: var(--c-indigo-500);
}
.port-audio {
    background: var(--c-lime-500);
}
.port-subtitle {
    background: var(--c-fuchsia-500);
}
</style>
