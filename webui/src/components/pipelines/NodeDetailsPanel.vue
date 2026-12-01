<script setup lang="ts">
import { computed } from 'vue'
import Button from 'primevue/button'
import type { NodeType } from '@/lib/api/types'
import { nodeFields, type FlowNode } from '@/lib/pipelines'

// The selected node, read only: its settings and value inputs. Edit opens the
// edit dialog (as a double click on the node does); Delete removes the node.
const props = defineProps<{
    node: FlowNode
    title: string
    nodeType?: NodeType
    // The node each wired value input gets its value from, by port name.
    wiredFrom: Record<string, string>
}>()
const emit = defineEmits<{ edit: []; remove: [] }>()

const fields = computed(() =>
    props.nodeType ? nodeFields(props.nodeType, props.node.data, props.wiredFrom) : []
)
</script>

<template>
    <aside class="details-panel" data-test="node-details">
        <h3 class="panel-title">{{ title }}</h3>
        <p v-if="!nodeType" class="muted">
            This node's type is not in the catalogue. Delete it, or keep it to fix later.
        </p>
        <dl v-else class="fields">
            <template v-for="f in fields" :key="f.label">
                <dt>{{ f.label }}</dt>
                <dd :data-test="`field-${f.label}`">{{ f.value }}</dd>
            </template>
        </dl>
        <div class="actions">
            <Button
                v-if="nodeType"
                label="Edit"
                icon="pi pi-pencil"
                size="small"
                data-test="node-edit"
                @click="emit('edit')"
            />
            <Button
                label="Delete node"
                icon="pi pi-trash"
                severity="danger"
                text
                size="small"
                data-test="node-delete"
                @click="emit('remove')"
            />
        </div>
    </aside>
</template>

<style scoped>
.details-panel {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    padding: 0.75rem;
}
.panel-title {
    margin: 0;
    font-size: 0.95rem;
    font-weight: 600;
}
.fields {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: 0.4rem 0.75rem;
    margin: 0;
    font-size: 0.85rem;
}
.fields dt {
    color: var(--app-text-muted);
}
.fields dd {
    margin: 0;
    overflow-wrap: anywhere;
}
.actions {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
}
</style>
