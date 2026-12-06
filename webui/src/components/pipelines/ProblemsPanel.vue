<script setup lang="ts">
import { computed } from 'vue'
import type { ProblemIndex, ProblemTarget } from '@/lib/pipelines'

// The problems of the last saved version, as the server computed them, each
// with the element it points at. Clicking the problem of a node or a wire
// still on the canvas selects it.
const props = defineProps<{
    index: ProblemIndex
    // A readable name by node id and by edge id, for those on the canvas.
    nodeLabels: Record<string, string>
    edgeLabels: Record<string, string>
}>()
const emit = defineEmits<{ select: [target: ProblemTarget] }>()

interface Row {
    key: string
    where: string
    detail: string
    target?: ProblemTarget
}

function elementRows(
    kind: ProblemTarget['kind'],
    byId: Record<string, string[]>,
    labels: Record<string, string>,
    deleted: string
): Row[] {
    return Object.entries(byId).flatMap(([id, details]) =>
        details.map((detail, i) => ({
            key: `${kind}${id}-${i}`,
            where: labels[id] ?? deleted,
            detail,
            target: labels[id] === undefined ? undefined : { kind, id }
        }))
    )
}

const rows = computed<Row[]>(() => [
    ...props.index.graph.map((detail, i) => ({ key: `g${i}`, where: 'Pipeline', detail })),
    ...elementRows('node', props.index.nodes, props.nodeLabels, 'A deleted node'),
    ...elementRows('edge', props.index.edges, props.edgeLabels, 'A deleted wire')
])
</script>

<template>
    <section class="problems" data-test="problems">
        <p v-if="!rows.length" class="ok">
            <i class="pi pi-check-circle" aria-hidden="true" /> No problems: the saved pipeline is
            valid.
        </p>
        <ul v-else>
            <li v-for="r in rows" :key="r.key">
                <button
                    v-if="r.target"
                    type="button"
                    class="where link"
                    @click="emit('select', r.target)"
                >
                    {{ r.where }}
                </button>
                <span v-else class="where">{{ r.where }}</span>
                <span class="detail">{{ r.detail }}</span>
            </li>
        </ul>
    </section>
</template>

<style scoped>
.ok {
    margin: 0;
    color: var(--app-text-muted);
}
.ok .pi {
    color: var(--c-green-500);
}
ul {
    margin: 0;
    padding: 0;
    list-style: none;
}
li {
    display: flex;
    gap: 0.5rem;
    padding: 0.15rem 0;
}
.where {
    flex-shrink: 0;
    font-weight: 500;
}
.where::after {
    content: ':';
}
.link {
    padding: 0;
    border: none;
    background: none;
    color: var(--app-accent);
    font: inherit;
    font-weight: 500;
    cursor: pointer;
}
.link:hover {
    text-decoration: underline;
}
</style>
