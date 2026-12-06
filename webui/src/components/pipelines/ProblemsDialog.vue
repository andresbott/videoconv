<script setup lang="ts">
import { computed } from 'vue'
import Dialog from 'primevue/dialog'
import ProblemsPanel from '@/components/pipelines/ProblemsPanel.vue'
import type { ProblemIndex, ProblemTarget } from '@/lib/pipelines'

// The problems the editor shows (the saved version's, or those of its unsaved
// changes once the server has checked them), opened by the editor's Invalid
// button, with their count in the title. Clicking the problem of a node or a
// wire emits select and closes the dialog, so the selection is not hidden
// behind it.
const props = defineProps<{
    index: ProblemIndex
    nodeLabels: Record<string, string>
    edgeLabels: Record<string, string>
    // The problems are those of the unsaved changes, not of the saved version.
    draft: boolean
    // The canvas has graph changes the problems do not cover: they are the
    // saved version's, or an older draft's.
    stale: boolean
    // Why the check of those changes failed; '' while they are not checked yet.
    checkError: string
}>()
const emit = defineEmits<{ select: [target: ProblemTarget] }>()
const visible = defineModel<boolean>('visible', { required: true })

const header = computed(() => {
    const { graph, nodes, edges } = props.index
    const count = [graph, ...Object.values(nodes), ...Object.values(edges)].reduce(
        (sum, details) => sum + details.length,
        0
    )
    const where = props.draft ? 'the unsaved changes' : 'the saved pipeline'
    return `${count} ${count === 1 ? 'problem' : 'problems'} in ${where}`
})

const staleNote = computed(() => {
    const whose = props.draft ? 'your earlier changes' : 'the saved version'
    const why = props.checkError
        ? `your changes could not be checked: ${props.checkError}`
        : 'your changes are not checked yet.'
    return `These are the problems of ${whose}; ${why}`
})

function select(target: ProblemTarget) {
    visible.value = false
    emit('select', target)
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
            {{ staleNote }}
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
