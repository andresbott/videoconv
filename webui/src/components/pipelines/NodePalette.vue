<script setup lang="ts">
import { computed } from 'vue'
import type { NodeType } from '@/lib/api/types'
import { groupByCategory, NODE_TYPE_MIME } from '@/lib/pipelines'

// The node catalogue by category. An item is dragged onto the canvas, which
// reads the type id from NODE_TYPE_MIME, or clicked to add it at the centre.
const props = defineProps<{ types: NodeType[] }>()
const emit = defineEmits<{ add: [typeId: string] }>()

const groups = computed(() => groupByCategory(props.types))

function dragStart(e: DragEvent, t: NodeType) {
    if (!e.dataTransfer) return
    e.dataTransfer.setData(NODE_TYPE_MIME, t.id)
    e.dataTransfer.effectAllowed = 'copy'
}
</script>

<template>
    <nav class="palette" aria-label="Node types">
        <section v-for="g in groups" :key="g.category" class="group" data-test="palette-group">
            <h3>{{ g.category }}</h3>
            <button
                v-for="t in g.types"
                :key="t.id"
                type="button"
                class="item"
                draggable="true"
                :title="`Drag onto the canvas, or click to add: ${t.label}`"
                :data-test="`palette-item-${t.id}`"
                @dragstart="dragStart($event, t)"
                @click="emit('add', t.id)"
            >
                <i class="pi pi-plus-circle" aria-hidden="true" />
                <span>{{ t.label }}</span>
            </button>
        </section>
    </nav>
</template>

<style scoped>
.palette {
    display: flex;
    flex-direction: column;
    gap: 1rem;
    padding: 0.75rem;
}

h3 {
    margin: 0 0 0.35rem;
    font-size: 0.75rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--app-text-muted);
}

.item {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    width: 100%;
    padding: 0.4rem 0.5rem;
    border: 1px solid var(--app-border);
    border-radius: var(--app-radius);
    background: var(--app-panel);
    color: var(--app-text-primary);
    font: inherit;
    font-size: 0.875rem;
    text-align: left;
    cursor: grab;
}
.item + .item {
    margin-top: 0.35rem;
}
.item:hover {
    background: var(--app-hover);
}
.item:focus-visible {
    outline: 2px solid var(--app-focus-ring);
    outline-offset: 1px;
}
.item i {
    color: var(--app-text-muted);
}
</style>
