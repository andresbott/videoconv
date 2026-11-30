<script setup lang="ts">
import { computed } from 'vue'
import { Handle, Position } from '@vue-flow/core'
import InputText from 'primevue/inputtext'
import InputNumber from 'primevue/inputnumber'
import ToggleSwitch from 'primevue/toggleswitch'
import type { NodePort, NodeType } from '@/lib/api/types'
import { nodeTitle, type FlowNode } from '@/lib/pipelines'

// One node on the canvas: a handle per port, coloured by the port's type, and
// an inline field for each value input nothing is wired into.
const props = defineProps<{
    id: string
    data: FlowNode['data']
    selected?: boolean
    nodeType?: NodeType
    // The input ports that have a wire.
    wired: string[]
    problems: string[]
}>()
const emit = defineEmits<{ input: [port: string, value: unknown] }>()

const title = computed(() => nodeTitle(props.nodeType, props.data.settings, props.data.nodeType))

function inline(p: NodePort) {
    return !p.stream && !props.wired.includes(p.name)
}

function text(port: string) {
    const v = props.data.inputs[port]
    return typeof v === 'string' ? v : ''
}

function num(port: string) {
    const v = props.data.inputs[port]
    return typeof v === 'number' ? v : null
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
        <div v-for="p in nodeType?.inputs ?? []" :key="`in-${p.name}`" class="port in">
            <Handle
                :id="p.name"
                type="target"
                :position="Position.Left"
                :class="['handle', `port-${p.type}`]"
            />
            <span class="port-label">{{ p.label }}</span>
            <template v-if="inline(p)">
                <InputNumber
                    v-if="p.type === 'number'"
                    class="inline nodrag"
                    size="small"
                    :model-value="num(p.name)"
                    :input-props="{ 'data-test': `inline-${p.name}`, 'aria-label': p.label }"
                    @update:model-value="emit('input', p.name, $event ?? undefined)"
                />
                <ToggleSwitch
                    v-else-if="p.type === 'bool'"
                    class="nodrag"
                    :model-value="data.inputs[p.name] === true"
                    :input-id="`${id}-${p.name}`"
                    :aria-label="p.label"
                    :data-test="`inline-${p.name}`"
                    @update:model-value="emit('input', p.name, $event)"
                />
                <InputText
                    v-else
                    class="inline nodrag"
                    size="small"
                    :model-value="text(p.name)"
                    :placeholder="p.type === 'path' ? '/path' : ''"
                    :aria-label="p.label"
                    :data-test="`inline-${p.name}`"
                    @update:model-value="emit('input', p.name, $event || undefined)"
                />
            </template>
        </div>
        <div v-for="p in nodeType?.outputs ?? []" :key="`out-${p.name}`" class="port out">
            <span class="port-label">{{ p.label }}</span>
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
.inline {
    width: 100%;
}
.inline :deep(input),
.inline:is(input) {
    width: 100%;
    font-size: 0.8rem;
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
</style>
