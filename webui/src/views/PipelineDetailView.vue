<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Button from 'primevue/button'
import InputNumber from 'primevue/inputnumber'
import InputText from 'primevue/inputtext'
import Message from 'primevue/message'
import Tag from 'primevue/tag'
import ToggleSwitch from 'primevue/toggleswitch'
import { useToast } from 'primevue/usetoast'
import JobRunLogDialog from '@/components/jobs/JobRunLogDialog.vue'
import JobRunsTable from '@/components/jobs/JobRunsTable.vue'
import {
    useCancelJobRun,
    useDuplicatePipeline,
    useNodeTypes,
    usePipeline,
    usePipelineRuns,
    usePipelines,
    useRunPipeline
} from '@/composables/useApi'
import { apiErrorMessage, apiErrorStatus } from '@/lib/apiError'
import type { JobRun } from '@/lib/api/types'
import { formatDate } from '@/lib/format'
import { copyName, propertiesOf, VALUE_TYPE_LABELS, type PipelineProperty } from '@/lib/pipelines'

// A pipeline's page: what it is, a form with a field per property (filled
// with the property's default) and Run, and the pipeline's runs with their
// logs. The graph is changed in the editor, one click away.
const route = useRoute()
const router = useRouter()
const toast = useToast()

const id = computed(() => String(route.params.id ?? ''))
const query = usePipeline(id)
const typesQuery = useNodeTypes()
const listQuery = usePipelines()
const runsQuery = usePipelineRuns(id)
const runPipeline = useRunPipeline()
const cancelRun = useCancelJobRun()
const duplicate = useDuplicatePipeline()

const pipeline = computed(() => query.data.value)
const runs = computed(() => runsQuery.data.value ?? [])

const loadError = computed(() => {
    if (!query.isError.value) return ''
    return apiErrorStatus(query.error.value) === 404
        ? 'This pipeline does not exist.'
        : apiErrorMessage(query.error.value)
})

const properties = computed<PipelineProperty[]>(() =>
    pipeline.value ? propertiesOf(pipeline.value.graph, typesQuery.data.value ?? []) : []
)

// --- The run form ---

const values = ref<Record<string, unknown>>({})
const errors = ref<Record<string, string>>({})

// A new pipeline, or new properties: start again from the defaults.
watch(
    () => JSON.stringify(properties.value),
    () => {
        values.value = Object.fromEntries(properties.value.map((p) => [p.name, p.default]))
        errors.value = {}
    },
    { immediate: true }
)

function setValue(name: string, v: unknown) {
    values.value = { ...values.value, [name]: v === '' || v === null ? undefined : v }
    if (errors.value[name]) errors.value = { ...errors.value, [name]: '' }
}

const text = (name: string) => {
    const v = values.value[name]
    return typeof v === 'string' ? v : ''
}
const num = (name: string) => {
    const v = values.value[name]
    return typeof v === 'number' ? v : null
}

async function run() {
    const p = pipeline.value
    if (!p) return
    const missing = properties.value.filter((x) => values.value[x.name] === undefined)
    errors.value = Object.fromEntries(missing.map((x) => [x.name, 'A value is required']))
    if (missing.length) return
    try {
        const { reused } = await runPipeline.mutateAsync({ id: p.id, properties: values.value })
        toast.add({
            severity: reused ? 'info' : 'success',
            summary: reused ? 'Already running' : 'Run queued',
            detail: reused ? 'This pipeline has a run waiting or running.' : undefined,
            life: 3000
        })
    } catch (err) {
        toast.add({
            severity: 'error',
            summary: 'The pipeline could not be run',
            detail: apiErrorMessage(err),
            life: 5000
        })
    }
}

// --- Runs ---

const logVisible = ref(false)
const logRun = ref<JobRun | null>(null)
const cancelingId = ref<string | null>(null)

// The open run as the latest poll sees it, so the dialog's status follows it.
const openRun = computed(() => runs.value.find((r) => r.id === logRun.value?.id) ?? logRun.value)

function openLog(r: JobRun) {
    logRun.value = r
    logVisible.value = true
}

async function cancel(runId: string) {
    cancelingId.value = runId
    try {
        await cancelRun.mutateAsync(runId)
    } catch (err) {
        toast.add({
            severity: 'error',
            summary: 'The run could not be canceled',
            detail: apiErrorMessage(err),
            life: 5000
        })
    } finally {
        cancelingId.value = null
    }
}

// --- Duplicate ---

async function copy() {
    const p = pipeline.value
    if (!p) return
    const taken = (listQuery.data.value ?? []).map((x) => x.name)
    try {
        const created = await duplicate.mutateAsync({ id: p.id, name: copyName(p.name, taken) })
        toast.add({ severity: 'success', summary: `Copied as ${created.name}`, life: 3000 })
        await router.push({ name: 'pipeline', params: { id: created.id } })
    } catch (err) {
        toast.add({
            severity: 'error',
            summary: `${p.name} could not be copied`,
            detail: apiErrorMessage(err),
            life: 5000
        })
    }
}
</script>

<template>
    <section class="pipeline-detail" aria-label="Pipeline" data-test="pipeline-detail">
        <RouterLink :to="{ name: 'home' }" class="back" data-test="back-to-pipelines">
            <i class="pi pi-arrow-left" aria-hidden="true" /> Pipelines
        </RouterLink>

        <Message v-if="loadError" severity="error" :closable="false">{{ loadError }}</Message>

        <template v-else-if="pipeline">
            <header class="page-head">
                <div class="title-block">
                    <h1 class="page-title" data-test="pipeline-title">
                        {{ pipeline.name }}
                        <Tag v-if="pipeline.valid" value="Valid" severity="success" />
                        <Tag v-else value="Invalid" severity="warn" />
                    </h1>
                    <p v-if="pipeline.description" class="page-sub">{{ pipeline.description }}</p>
                    <p class="page-meta">
                        {{ pipeline.graph.nodes.length }} nodes · updated
                        {{ formatDate(pipeline.updatedAt) }}
                    </p>
                </div>
                <div class="head-actions">
                    <Button
                        label="Duplicate"
                        icon="pi pi-copy"
                        severity="secondary"
                        outlined
                        :loading="duplicate.isPending.value"
                        data-test="duplicate-pipeline"
                        @click="copy"
                    />
                    <RouterLink
                        v-slot="{ navigate }"
                        :to="{ name: 'pipeline-editor', params: { id: pipeline.id } }"
                        custom
                    >
                        <Button
                            label="Edit graph"
                            icon="pi pi-pencil"
                            data-test="edit-graph"
                            @click="navigate"
                        />
                    </RouterLink>
                </div>
            </header>

            <Message
                v-if="!pipeline.valid"
                severity="warn"
                :closable="false"
                data-test="invalid-note"
            >
                This pipeline has {{ pipeline.problems.length }}
                {{ pipeline.problems.length === 1 ? 'problem' : 'problems' }}; fix
                {{ pipeline.problems.length === 1 ? 'it' : 'them' }} in the editor before running
                it.
            </Message>

            <section class="card" aria-labelledby="run-title">
                <h2 id="run-title" class="card-title">Run</h2>
                <form class="run-form" data-test="run-form" @submit.prevent="run">
                    <p v-if="!properties.length" class="muted">
                        This pipeline has no properties: it runs as it is.
                    </p>
                    <div v-for="p in properties" :key="p.name" class="field">
                        <label :for="`prop-${p.name}`">
                            {{ p.name }}
                            <span class="type">{{ VALUE_TYPE_LABELS[p.type] }}</span>
                        </label>
                        <InputNumber
                            v-if="p.type === 'number'"
                            :input-id="`prop-${p.name}`"
                            :model-value="num(p.name)"
                            :invalid="!!errors[p.name]"
                            :data-test="`prop-${p.name}`"
                            fluid
                            @update:model-value="setValue(p.name, $event)"
                        />
                        <ToggleSwitch
                            v-else-if="p.type === 'bool'"
                            :input-id="`prop-${p.name}`"
                            :model-value="values[p.name] === true"
                            :data-test="`prop-${p.name}`"
                            @update:model-value="setValue(p.name, $event)"
                        />
                        <InputText
                            v-else
                            :id="`prop-${p.name}`"
                            :model-value="text(p.name)"
                            :placeholder="p.type === 'path' ? '/path' : ''"
                            :invalid="!!errors[p.name]"
                            fluid
                            :data-test="`prop-${p.name}`"
                            @update:model-value="setValue(p.name, $event)"
                        />
                        <small
                            v-if="errors[p.name]"
                            class="error"
                            :data-test="`prop-${p.name}-error`"
                        >
                            {{ errors[p.name] }}
                        </small>
                    </div>
                    <div class="run-actions">
                        <Button
                            type="submit"
                            label="Run"
                            icon="pi pi-play"
                            :disabled="!pipeline.valid"
                            :loading="runPipeline.isPending.value"
                            data-test="run-pipeline"
                        />
                    </div>
                </form>
            </section>

            <section class="card" aria-labelledby="runs-title">
                <h2 id="runs-title" class="card-title">Runs</h2>
                <JobRunsTable
                    :runs="runs"
                    :jobs="[]"
                    :loading="runsQuery.isLoading.value"
                    :canceling-id="cancelingId"
                    :show-job="false"
                    @cancel="cancel"
                    @open="openLog"
                />
            </section>

            <JobRunLogDialog v-model:visible="logVisible" :run="openRun" :title="pipeline.name" />
        </template>
    </section>
</template>

<style scoped>
.pipeline-detail {
    display: flex;
    flex-direction: column;
    gap: 1.25rem;
}
.back {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    align-self: flex-start;
    color: var(--app-text-muted);
    text-decoration: none;
    font-size: 0.9rem;
}
.back:hover,
.back:focus-visible {
    color: var(--app-text-primary);
    text-decoration: underline;
}
.page-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 1rem;
}
.page-title {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    margin: 0;
    font-size: 1.75rem;
}
.page-sub {
    margin: 0.35rem 0 0;
}
.page-meta {
    margin: 0.35rem 0 0;
    color: var(--app-text-muted);
    font-size: 0.85rem;
}
.head-actions {
    display: flex;
    gap: 0.5rem;
    flex-shrink: 0;
}
.card {
    padding: 1rem 1.25rem;
    background: var(--app-panel);
    border: 1px solid var(--app-border);
    border-radius: var(--app-radius-lg);
}
.card-title {
    margin: 0 0 0.75rem;
    font-size: 1.1rem;
}
.run-form {
    display: flex;
    flex-direction: column;
    gap: 0.9rem;
    max-width: 32rem;
}
.field {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
}
.field label {
    font-weight: 500;
}
.type {
    margin-left: 0.4rem;
    color: var(--app-text-muted);
    font-size: 0.8rem;
    font-weight: 400;
}
.error {
    color: var(--app-danger);
}
.muted {
    color: var(--app-text-muted);
    margin: 0;
}
</style>
