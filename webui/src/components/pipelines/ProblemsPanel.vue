<script setup lang="ts">
import { computed } from 'vue'
import type { ProblemIndex } from '@/lib/pipelines'

// The problems of the last saved version, as the server computed them, each
// with the element it points at. Clicking a node's problem selects the node.
const props = defineProps<{
    index: ProblemIndex
    // A readable name by node id and by edge id.
    nodeLabels: Record<string, string>
    edgeLabels: Record<string, string>
}>()
const emit = defineEmits<{ select: [nodeId: string] }>()

interface Row {
    key: string
    where: string
    detail: string
    node?: string
}

const rows = computed<Row[]>(() => [
    ...props.index.graph.map((detail, i) => ({ key: `g${i}`, where: 'Pipeline', detail })),
    ...Object.entries(props.index.nodes).flatMap(([id, details]) =>
        details.map((detail, i) => ({
            key: `n${id}-${i}`,
            where: props.nodeLabels[id] ?? 'A deleted node',
            detail,
            node: props.nodeLabels[id] === undefined ? undefined : id
        }))
    ),
    ...Object.entries(props.index.edges).flatMap(([id, details]) =>
        details.map((detail, i) => ({
            key: `e${id}-${i}`,
            where: props.edgeLabels[id] ?? 'A deleted wire',
            detail
        }))
    )
])
</script>

<template>
    <section class="problems" data-test="problems" aria-label="Problems">
        <p v-if="!rows.length" class="ok">
            <i class="pi pi-check-circle" aria-hidden="true" /> No problems: the saved pipeline is
            valid.
        </p>
        <template v-else>
            <h3>
                <i class="pi pi-exclamation-circle" aria-hidden="true" />
                {{ rows.length }} {{ rows.length === 1 ? 'problem' : 'problems' }} in the saved
                pipeline
            </h3>
            <ul>
                <li v-for="r in rows" :key="r.key">
                    <button
                        v-if="r.node"
                        type="button"
                        class="where link"
                        @click="emit('select', r.node)"
                    >
                        {{ r.where }}
                    </button>
                    <span v-else class="where">{{ r.where }}</span>
                    <span class="detail">{{ r.detail }}</span>
                </li>
            </ul>
        </template>
    </section>
</template>

<style scoped>
.problems {
    padding: 0.5rem 0.75rem;
    font-size: 0.85rem;
}
.ok {
    margin: 0;
    color: var(--app-text-muted);
}
.ok .pi {
    color: var(--c-green-500);
}
h3 {
    margin: 0 0 0.35rem;
    font-size: 0.85rem;
    font-weight: 600;
    color: var(--app-danger);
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
