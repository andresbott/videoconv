<script setup lang="ts">
import { computed } from 'vue'
import Dialog from 'primevue/dialog'
import ProblemsPanel from '@/components/pipelines/ProblemsPanel.vue'
import type { ProblemIndex } from '@/lib/pipelines'

// The saved version's problems, opened by the editor's Invalid button, with
// their count in the title. Clicking a node's problem emits select and closes
// the dialog, so the selected node is not hidden behind it.
const props = defineProps<{
    index: ProblemIndex
    nodeLabels: Record<string, string>
    edgeLabels: Record<string, string>
    // The canvas has unsaved changes the problems do not cover.
    stale: boolean
}>()
const emit = defineEmits<{ select: [nodeId: string] }>()
const visible = defineModel<boolean>('visible', { required: true })

const header = computed(() => {
    const { graph, nodes, edges } = props.index
    const count = [graph, ...Object.values(nodes), ...Object.values(edges)].reduce(
        (sum, details) => sum + details.length,
        0
    )
    return `${count} ${count === 1 ? 'problem' : 'problems'} in the saved pipeline`
})

function select(nodeId: string) {
    visible.value = false
    emit('select', nodeId)
}
</script>

<template>
    <Dialog
        v-model:visible="visible"
        :header="header"
        modal
        :style="{ width: '36rem' }"
        :breakpoints="{ '640px': '100vw' }"
        data-test="problems-dialog"
    >
        <p v-if="stale" class="muted stale" data-test="problems-stale">
            These are the problems of the saved version; save to check your changes.
        </p>
        <ProblemsPanel
            :index="index"
            :node-labels="nodeLabels"
            :edge-labels="edgeLabels"
            @select="select"
        />
    </Dialog>
</template>

<style scoped>
.stale {
    margin: 0 0 0.5rem;
    font-size: 0.85rem;
}
</style>
