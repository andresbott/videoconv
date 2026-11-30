<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import Button from 'primevue/button'
import Message from 'primevue/message'
import Tag from 'primevue/tag'
import { useConfirm } from 'primevue/useconfirm'
import { useToast } from 'primevue/usetoast'
import NewPipelineDialog from '@/components/pipelines/NewPipelineDialog.vue'
import { useDeletePipeline, usePipelines } from '@/composables/useApi'
import { apiErrorMessage } from '@/lib/apiError'
import type { PipelineListItem } from '@/lib/api/types'

// The pipelines: a card listing each one; a row opens the editor, New asks
// for a name first, Delete asks for confirmation.
const router = useRouter()
const confirm = useConfirm()
const toast = useToast()

const query = usePipelines()
const deletePipeline = useDeletePipeline()

const pipelines = computed(() => query.data.value ?? [])
const loadError = computed(() => (query.isError.value ? apiErrorMessage(query.error.value) : ''))

const dialogVisible = ref(false)

// A click anywhere on the row opens the editor; the name is a real link, so
// the keyboard can open it too.
function open(p: PipelineListItem) {
    router.push({ name: 'pipeline-editor', params: { id: p.id } })
}

function nodes(n: number) {
    return `${n} ${n === 1 ? 'node' : 'nodes'}`
}

function askDelete(p: PipelineListItem) {
    confirm.require({
        header: 'Delete pipeline',
        message: `Delete the pipeline "${p.name}"?`,
        icon: 'pi pi-exclamation-triangle',
        rejectProps: { label: 'Cancel', severity: 'secondary', text: true },
        acceptProps: { label: 'Delete', severity: 'danger' },
        accept: async () => {
            try {
                await deletePipeline.mutateAsync(p.id)
            } catch (err) {
                toast.add({
                    severity: 'error',
                    summary: `${p.name} could not be deleted`,
                    detail: apiErrorMessage(err),
                    life: 5000
                })
            }
        }
    })
}
</script>

<template>
    <section>
        <div class="pipelines-head">
            <h2 class="set-section-title">Pipelines</h2>
            <Button
                label="New pipeline"
                icon="pi pi-plus"
                size="small"
                data-test="new-pipeline"
                @click="dialogVisible = true"
            />
        </div>
        <Message v-if="loadError" severity="error" :closable="false">{{ loadError }}</Message>
        <div v-else class="set-card">
            <p v-if="!query.isLoading.value && !pipelines.length" class="muted empty">
                No pipelines yet.
            </p>
            <div
                v-for="p in pipelines"
                :key="p.id"
                class="set-row pipeline-row"
                :data-test="`pipeline-${p.id}`"
                @click="open(p)"
            >
                <div class="pipeline-info">
                    <span class="pipeline-name">
                        <RouterLink
                            :to="{ name: 'pipeline-editor', params: { id: p.id } }"
                            class="pipeline-link"
                            :data-test="`open-pipeline-${p.id}`"
                            @click.stop
                        >
                            {{ p.name }}
                        </RouterLink>
                        <Tag v-if="!p.valid" value="Invalid" severity="warn" />
                    </span>
                    <span v-if="p.description" class="muted">{{ p.description }}</span>
                    <span class="muted">{{ nodes(p.nodeCount) }}</span>
                </div>
                <div class="pipeline-actions">
                    <Button
                        icon="pi pi-trash"
                        text
                        rounded
                        size="small"
                        severity="danger"
                        aria-label="Delete pipeline"
                        :data-test="`delete-pipeline-${p.id}`"
                        @click.stop="askDelete(p)"
                    />
                </div>
            </div>
        </div>
        <NewPipelineDialog v-model:visible="dialogVisible" />
    </section>
</template>

<style scoped>
.pipelines-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 1rem;
}
.pipelines-head .set-section-title {
    flex: 1;
}
.pipeline-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    padding: 0.75rem 0;
    cursor: pointer;
}
.pipeline-row + .pipeline-row {
    border-top: 1px solid var(--app-border);
}
.pipeline-info {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    min-width: 0;
}
.pipeline-name {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-weight: 600;
}
.pipeline-link {
    color: inherit;
    text-decoration: none;
}
.pipeline-link:hover {
    text-decoration: underline;
}
.pipeline-actions {
    display: flex;
    gap: 0.25rem;
}
.muted {
    color: var(--p-text-muted-color);
}
.empty {
    padding: 0.75rem 0;
}
</style>
