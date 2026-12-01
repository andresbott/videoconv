<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import Button from 'primevue/button'
import Message from 'primevue/message'
import Toast from 'primevue/toast'
import { useConfirm } from 'primevue/useconfirm'
import { useToast } from 'primevue/usetoast'
import NewPipelineDialog from '@/components/pipelines/NewPipelineDialog.vue'
import PipelineScheduleDialog from '@/components/pipelines/PipelineScheduleDialog.vue'
import PipelineStatusTags from '@/components/pipelines/PipelineStatusTags.vue'
import {
    useDeletePipeline,
    useDuplicatePipeline,
    usePipelines,
    useRunPipeline
} from '@/composables/useApi'
import { apiErrorMessage, apiErrorStatus, fieldErrors } from '@/lib/apiError'
import type { PipelineListItem } from '@/lib/api/types'
import { formatDate } from '@/lib/format'
import { copyName, propertiesOfRunErrors } from '@/lib/pipelines'

// The home page: every pipeline in one table. A row (or its name, which the
// keyboard can reach) opens the pipeline's page; the actions run it at once
// with its stored defaults, manage its schedules, open the editor, copy the
// pipeline or delete it (after asking). New asks for a name first.
const router = useRouter()
const confirm = useConfirm()
const toast = useToast()

const query = usePipelines()
const deletePipeline = useDeletePipeline()
const duplicate = useDuplicatePipeline()
const runPipeline = useRunPipeline()

const pipelines = computed(() => query.data.value ?? [])
// Only when there is no list to show: a failed refetch (the idle poll) keeps
// the rows already loaded and shows refreshError above them until the next
// successful one.
const loadError = computed(() =>
    query.isError.value && !query.data.value ? apiErrorMessage(query.error.value) : ''
)
const refreshError = computed(() =>
    query.isError.value && query.data.value
        ? `Could not refresh the pipelines: ${apiErrorMessage(query.error.value)}`
        : ''
)

const summary = computed(() => {
    const n = pipelines.value.length
    const invalid = pipelines.value.filter((p) => !p.valid).length
    const total = `${n} ${n === 1 ? 'pipeline' : 'pipelines'}`
    return invalid ? `${total}, ${invalid} invalid` : total
})

const dialogVisible = ref(false)

function open(p: PipelineListItem) {
    router.push({ name: 'pipeline', params: { id: p.id } })
}

function edit(p: PipelineListItem) {
    router.push({ name: 'pipeline-editor', params: { id: p.id } })
}

// The pipeline whose schedules the dialog shows. Kept until the dialog has
// closed, so it does not empty while closing; then cleared, which unmounts the
// dialog and its queries (the pipeline it reads would otherwise keep polling).
const scheduleId = ref('')
const scheduleVisible = ref(false)

function schedule(p: PipelineListItem) {
    scheduleId.value = p.id
    scheduleVisible.value = true
}

// The toast group whose messages can link to a pipeline's Run tab.
const RUN_TOAST_GROUP = 'pipelines-run'

interface MissingValues {
    pipelineId: string
    names: string[]
}

// The ids of the pipelines whose run request is in flight; each row has its own.
const runningIds = reactive(new Set<string>())

// Runs p with an empty properties object, so the server uses the stored
// defaults; a property with neither is a 422 that links to the Run tab.
async function run(p: PipelineListItem) {
    runningIds.add(p.id)
    try {
        const { reused } = await runPipeline.mutateAsync({ id: p.id, properties: {} })
        toast.add({
            severity: reused ? 'info' : 'success',
            summary: reused ? 'Already running' : 'Run queued',
            detail: reused ? `${p.name} has a run waiting or running.` : p.name,
            life: 3000
        })
    } catch (err) {
        const names = apiErrorStatus(err) === 422 ? propertiesOfRunErrors(fieldErrors(err)) : []
        if (names.length) {
            toast.add({
                group: RUN_TOAST_GROUP,
                severity: 'warn',
                summary: `${p.name} needs values to run`,
                detail: { pipelineId: p.id, names } satisfies MissingValues,
                life: 8000
            })
            return
        }
        toast.add({
            severity: 'error',
            summary: `${p.name} could not be run`,
            detail: apiErrorMessage(err),
            life: 5000
        })
    } finally {
        runningIds.delete(p.id)
    }
}

// One copy at a time: copyName picks a free name from the list, so parallel copies could collide.
const copyingId = ref<string | null>(null)

async function copy(p: PipelineListItem) {
    copyingId.value = p.id
    try {
        const name = copyName(
            p.name,
            pipelines.value.map((x) => x.name)
        )
        const created = await duplicate.mutateAsync({ id: p.id, name })
        toast.add({ severity: 'success', summary: `Copied as ${created.name}`, life: 3000 })
    } catch (err) {
        toast.add({
            severity: 'error',
            summary: `${p.name} could not be copied`,
            detail: apiErrorMessage(err),
            life: 5000
        })
    } finally {
        copyingId.value = null
    }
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
    <section class="pipelines" aria-label="Pipelines" data-test="home">
        <header class="page-head">
            <div>
                <h1 class="page-title">Pipelines</h1>
                <p v-if="!query.isLoading.value" class="page-sub" data-test="pipelines-summary">
                    {{ summary }}
                </p>
            </div>
            <Button
                label="New pipeline"
                icon="pi pi-plus"
                data-test="new-pipeline"
                @click="dialogVisible = true"
            />
        </header>

        <Message
            v-if="refreshError"
            severity="warn"
            :closable="false"
            class="refresh-error"
            data-test="refresh-error"
        >
            {{ refreshError }}
        </Message>
        <Message v-if="loadError" severity="error" :closable="false" data-test="load-error">
            {{ loadError }}
        </Message>
        <div v-else class="table-card">
            <table class="pipelines-table">
                <thead>
                    <tr>
                        <th>Name</th>
                        <th>Description</th>
                        <th>Status</th>
                        <th>Updated</th>
                        <th class="actions-col"><span class="sr-only">Actions</span></th>
                    </tr>
                </thead>
                <tbody>
                    <tr v-if="!query.isLoading.value && !pipelines.length">
                        <td colspan="5" class="empty">
                            No pipelines yet. Create one with <strong>New pipeline</strong>.
                        </td>
                    </tr>
                    <tr
                        v-for="p in pipelines"
                        :key="p.id"
                        class="pipeline-row"
                        :data-test="`pipeline-${p.id}`"
                        @click="open(p)"
                    >
                        <td class="name">
                            <RouterLink
                                :to="{ name: 'pipeline', params: { id: p.id } }"
                                class="pipeline-link"
                                :data-test="`open-pipeline-${p.id}`"
                                @click.stop
                            >
                                {{ p.name }}
                            </RouterLink>
                        </td>
                        <td class="muted">{{ p.description }}</td>
                        <td :data-test="`pipeline-status-${p.id}`">
                            <PipelineStatusTags :valid="p.valid" :last-run="p.lastRun" />
                        </td>
                        <td class="muted">{{ formatDate(p.updatedAt) }}</td>
                        <td class="actions">
                            <Button
                                icon="pi pi-play"
                                text
                                rounded
                                size="small"
                                severity="secondary"
                                aria-label="Run pipeline"
                                :title="
                                    p.valid
                                        ? 'Run with the saved values'
                                        : 'Fix the pipeline to run it'
                                "
                                :loading="runningIds.has(p.id)"
                                :disabled="!p.valid || runningIds.has(p.id)"
                                :data-test="`run-pipeline-${p.id}`"
                                @click.stop="run(p)"
                            />
                            <Button
                                icon="pi pi-calendar"
                                text
                                rounded
                                size="small"
                                severity="secondary"
                                aria-label="Schedule pipeline"
                                title="Schedule runs"
                                :data-test="`schedule-pipeline-${p.id}`"
                                @click.stop="schedule(p)"
                            />
                            <Button
                                icon="pi pi-pencil"
                                text
                                rounded
                                size="small"
                                severity="secondary"
                                aria-label="Edit graph"
                                title="Edit graph"
                                :data-test="`edit-pipeline-${p.id}`"
                                @click.stop="edit(p)"
                            />
                            <Button
                                icon="pi pi-copy"
                                text
                                rounded
                                size="small"
                                severity="secondary"
                                aria-label="Duplicate pipeline"
                                title="Duplicate"
                                :loading="copyingId === p.id"
                                :disabled="copyingId !== null"
                                :data-test="`duplicate-pipeline-${p.id}`"
                                @click.stop="copy(p)"
                            />
                            <Button
                                icon="pi pi-trash"
                                text
                                rounded
                                size="small"
                                severity="danger"
                                aria-label="Delete pipeline"
                                title="Delete"
                                :data-test="`delete-pipeline-${p.id}`"
                                @click.stop="askDelete(p)"
                            />
                        </td>
                    </tr>
                </tbody>
            </table>
        </div>
        <NewPipelineDialog v-model:visible="dialogVisible" />
        <PipelineScheduleDialog
            v-if="scheduleId"
            v-model:visible="scheduleVisible"
            :pipeline-id="scheduleId"
            @hidden="scheduleId = ''"
        />
        <Toast :group="RUN_TOAST_GROUP">
            <template #message="{ message }">
                <i class="p-toast-message-icon pi pi-exclamation-triangle" aria-hidden="true" />
                <div class="p-toast-message-text" data-test="run-missing-values">
                    <span class="p-toast-summary">{{ message.summary }}</span>
                    <div class="p-toast-detail">
                        No value and no default for:
                        {{ (message.detail as MissingValues).names.join(', ') }}.
                        <RouterLink
                            :to="{
                                name: 'pipeline',
                                params: { id: (message.detail as MissingValues).pipelineId },
                                query: { tab: 'run' }
                            }"
                            class="toast-link"
                            data-test="run-missing-values-link"
                        >
                            Set them on the Run tab
                        </RouterLink>
                    </div>
                </div>
            </template>
        </Toast>
    </section>
</template>

<style scoped>
.page-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 1rem;
    margin-bottom: 1.5rem;
}
.page-title {
    margin: 0;
    font-size: 1.75rem;
}
.page-sub {
    margin: 0.35rem 0 0;
    color: var(--app-text-muted);
}
.refresh-error {
    margin-bottom: 1rem;
}
.table-card {
    background: var(--app-panel);
    border: 1px solid var(--app-border);
    border-radius: var(--app-radius-lg);
    overflow-x: auto;
}
.pipelines-table {
    width: 100%;
    border-collapse: collapse;
}
.pipelines-table th {
    text-align: left;
    font-size: 0.8rem;
    font-weight: 600;
    color: var(--app-text-muted);
    padding: 0.75rem 1rem;
    border-bottom: 1px solid var(--app-border);
    white-space: nowrap;
}
.pipelines-table td {
    padding: 0.85rem 1rem;
    vertical-align: middle;
}
.pipelines-table tbody tr + tr td {
    border-top: 1px solid var(--app-border);
}
.pipeline-row {
    cursor: pointer;
}
.pipeline-row:hover td {
    background: var(--app-hover);
}
.name {
    font-weight: 600;
}
.pipeline-link {
    color: inherit;
    text-decoration: none;
}
.pipeline-link:hover,
.pipeline-link:focus-visible {
    text-decoration: underline;
}
.muted {
    color: var(--app-text-muted);
}
.actions-col {
    width: 13rem;
}
.toast-link {
    color: inherit;
    font-weight: 600;
    text-decoration: underline;
}
.actions {
    text-align: right;
    white-space: nowrap;
}
.empty {
    color: var(--app-text-muted);
    padding: 1.25rem 1rem;
}
.sr-only {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip: rect(0 0 0 0);
    white-space: nowrap;
}
</style>
