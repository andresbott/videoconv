<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute } from 'vue-router'
import Button from 'primevue/button'
import InputNumber from 'primevue/inputnumber'
import InputText from 'primevue/inputtext'
import Message from 'primevue/message'
import Tab from 'primevue/tab'
import TabList from 'primevue/tablist'
import TabPanel from 'primevue/tabpanel'
import TabPanels from 'primevue/tabpanels'
import Tabs from 'primevue/tabs'
import ToggleSwitch from 'primevue/toggleswitch'
import { useToast } from 'primevue/usetoast'
import FolderPickerDialog from '@/components/files/FolderPickerDialog.vue'
import PathInput from '@/components/files/PathInput.vue'
import MultiSelectAll from '@/components/forms/MultiSelectAll.vue'
import JobRunLogDialog from '@/components/jobs/JobRunLogDialog.vue'
import JobRunsTable from '@/components/jobs/JobRunsTable.vue'
import PipelineScheduleDialog from '@/components/pipelines/PipelineScheduleDialog.vue'
import PipelineStatusTags from '@/components/pipelines/PipelineStatusTags.vue'
import {
    useCancelJobRun,
    useNodeTypes,
    usePipeline,
    usePipelineRuns,
    usePreviewPipeline,
    useRunPipeline,
    useSetPipelineDefaults,
    useSetPipelineDefaultsKeepalive
} from '@/composables/useApi'
import { useDebouncedSave } from '@/composables/useDebouncedSave'
import { useQueryTab } from '@/composables/useQueryTab'
import { apiErrorMessage, apiErrorStatus, fieldErrors } from '@/lib/apiError'
import type { JobRun } from '@/lib/api/types'
import {
    pipelineRefreshError,
    propertiesOf,
    runErrorsByProperty,
    sameValue,
    VALUE_TYPE_LABELS,
    type PipelineProperty
} from '@/lib/pipelines'

// A pipeline's page: what it is, then two tabs: Run, a form with a field per
// property (filled with the property's default; an edit is saved as the new
// default), Run, Preview and Schedule, and Runs, the
// pipeline's runs and previews with their logs (and a preview's result). The graph is changed in the editor, one
// click away. The form's state and the runs query live here, not in the tab
// panels, so they outlive a tab switch and the runs keep polling.
const route = useRoute()
const toast = useToast()

// --- The tabs ---

// The open tab is in the URL (?tab=run|runs) so it can be linked to; anything
// else is the Run tab.
const activeTab = useQueryTab(['run', 'runs'] as const, 'run')

const id = computed(() => String(route.params.id ?? ''))
const query = usePipeline(id)
const typesQuery = useNodeTypes()
const runsQuery = usePipelineRuns(id)
const runPipeline = useRunPipeline()
const cancelRun = useCancelJobRun()
const setDefaults = useSetPipelineDefaults()
const setDefaultsKeepalive = useSetPipelineDefaultsKeepalive()

const pipeline = computed(() => query.data.value)
const runs = computed(() => runsQuery.data.value ?? [])

// Only when there is no pipeline to show: a failed refetch keeps the page (and
// the form) on the data already loaded.
const loadError = computed(() => {
    if (!query.isError.value || pipeline.value) return ''
    return apiErrorStatus(query.error.value) === 404
        ? 'This pipeline does not exist.'
        : apiErrorMessage(query.error.value)
})

// A refetch (a poll, or the one after saving a default) failed while a
// pipeline is shown: say so above the tabs and keep the form. Cleared by the
// next successful refetch.
const refreshError = computed(() =>
    query.isError.value && pipeline.value ? pipelineRefreshError(query.error.value) : ''
)

// The shown pipeline was deleted (a refetch answered 404): the page keeps it,
// with the notice, but nothing is sent for it any more (no run, no default).
// usePipeline stops polling it; a later successful refetch clears this.
const deleted = computed(
    () => query.isError.value && !!pipeline.value && apiErrorStatus(query.error.value) === 404
)

const properties = computed<PipelineProperty[]>(() =>
    pipeline.value ? propertiesOf(pipeline.value.graph, typesQuery.data.value ?? []) : []
)

// --- The run form ---

const values = ref<Record<string, unknown>>({})
const errors = ref<Record<string, string>>({})

// A new pipeline, or new properties: start again from the defaults. Keyed on
// the names, types and a list's options only, so the refetch after saving a
// default does not overwrite what the user is typing, while an option removed
// in the editor does not stay picked.
watch(
    () => JSON.stringify([id.value, properties.value.map((p) => [p.name, p.type, p.options])]),
    () => {
        values.value = Object.fromEntries(properties.value.map((p) => [p.name, p.default]))
        errors.value = {}
    },
    { immediate: true }
)

// Every edit becomes the property's default: typed values and list picks 600 ms
// after the last change (or when the field loses focus, the list's dropdown
// closes), toggles at once. A cleared field, or an emptied pick, removes the
// default. What is pending is saved before a run, and when the
// user leaves the page or moves to another pipeline; when the browser unloads
// the page (closed, reloaded), through a keepalive request.
const SAVE_DELAY_MS = 600

type DefaultValue = string | number | boolean | string[] | null

const defaults = useDebouncedSave<string, DefaultValue>(
    (pipelineId, properties) => setDefaults.mutateAsync({ id: pipelineId, properties }),
    {
        target: () => id.value,
        delay: SAVE_DELAY_MS,
        sendOnPageHide: setDefaultsKeepalive,
        onError: (err) =>
            toast.add({
                severity: 'error',
                summary: 'The default could not be saved',
                detail: `${apiErrorMessage(err)} The change was not saved.`,
                life: 5000
            })
    }
)
// The form follows the server except for edits in progress: a field shows its
// stored default unless its change is pending or still being saved. So a
// default changed elsewhere shows up on the next refetch (every second while a
// run is active, every 15 seconds otherwise), and a field whose save settled
// shows what the server holds (after a failed save, the stored default again).
watch(
    () => properties.value.map((p) => [p.name, p.default, defaults.busy(p.name)] as const),
    (fields) => {
        const next = { ...values.value }
        const cleared: Record<string, string> = {}
        let changed = false
        for (const [name, stored, busy] of fields) {
            if (busy || sameValue(next[name], stored)) continue
            next[name] = stored
            cleared[name] = ''
            changed = true
        }
        if (!changed) return
        values.value = next
        errors.value = { ...errors.value, ...cleared }
    }
)

// A deleted pipeline takes no defaults: what was still to be saved when the
// 404 landed is dropped, so no later flush (the debounce, leaving the page,
// unmounting, unloading it) sends a save bound to fail.
watch(deleted, (gone) => {
    if (gone) defaults.discard()
})

onBeforeRouteLeave(() => void defaults.flush())
onBeforeRouteUpdate(() => void defaults.flush())

// InputNumber emits blur before its last value, so save on the next tick.
function saveAfterBlur() {
    void nextTick(() => defaults.flush())
}

function setValue(name: string, v: unknown, immediate = false) {
    const value = v === '' || v === null || (Array.isArray(v) && !v.length) ? undefined : v
    values.value = { ...values.value, [name]: value }
    if (errors.value[name]) errors.value = { ...errors.value, [name]: '' }
    if (deleted.value) return
    defaults.change(name, (value ?? null) as DefaultValue, immediate)
}

const text = (name: string) => {
    const v = values.value[name]
    return typeof v === 'string' ? v : ''
}
const num = (name: string) => {
    const v = values.value[name]
    return typeof v === 'number' ? v : null
}
const list = (name: string) => {
    const v = values.value[name]
    return Array.isArray(v) ? (v as string[]) : []
}

// A list pick is kept in the order of the options, whatever the click order, so
// a reordered pick is no change.
function ordered(p: PipelineProperty, picked: string[]) {
    return (p.options ?? []).filter((o) => picked.includes(o))
}

// The message of a property with no value: a list asks for a pick, as the server does.
const missingMessage = (p: PipelineProperty) =>
    p.type === 'list' ? 'Pick at least one' : 'A value is required'

// The folder picker of a folder (path) property: it opens at the typed folder,
// and a selection is saved at once, like a toggle.
const pickerVisible = ref(false)
const pickerFor = ref('')

function browse(name: string) {
    pickerFor.value = name
    pickerVisible.value = true
}

function pickFolder(path: string) {
    if (pickerFor.value) setValue(pickerFor.value, path, true)
}

// Cleared when the page goes away, so a run accepted afterwards does not switch
// the tab of the page shown then (even a new page of the same pipeline).
let mounted = true
onBeforeUnmount(() => {
    mounted = false
})

type Started = { run: JobRun; reused: boolean }

// What Run and Preview share: save what is pending (without waiting), flag the
// properties with no value, send the form's values, and on failure show the
// properties the server refused under their fields, or `failure` with the
// server's message. Resolves to the accepted run and the pipeline it is for,
// or null when nothing was started.
async function start(
    send: (pipelineId: string, values: Record<string, unknown>) => Promise<Started>,
    failure: string
): Promise<(Started & { pipelineId: string }) | null> {
    const p = pipeline.value
    if (!p || deleted.value) return null
    void defaults.flush()
    const missing = properties.value.filter((x) => values.value[x.name] === undefined)
    errors.value = Object.fromEntries(missing.map((x) => [x.name, missingMessage(x)]))
    if (missing.length) return null
    try {
        return { ...(await send(p.id, values.value)), pipelineId: p.id }
    } catch (err) {
        // A property the server refused (no value, or the wrong type) shows its
        // message under its field. The re-sync from the server clears it only
        // when it replaces the field's value with a different stored default (a
        // failed save, an edit elsewhere), which makes the message stale.
        const refused = apiErrorStatus(err) === 422 ? runErrorsByProperty(fieldErrors(err)) : {}
        const names = Object.keys(refused)
        if (names.length) {
            errors.value = { ...errors.value, ...refused }
            toast.add({
                severity: 'warn',
                summary: 'Some properties need a valid value',
                detail: names.join(', '),
                life: 5000
            })
            return null
        }
        toast.add({ severity: 'error', summary: failure, detail: apiErrorMessage(err), life: 5000 })
        return null
    }
}

// Still the page the request was sent from: the user did not leave it or move
// to another pipeline meanwhile.
const showsPipeline = (pipelineId: string) => mounted && id.value === pipelineId

async function run() {
    const started = await start(
        (pipelineId, properties) => runPipeline.mutateAsync({ id: pipelineId, properties }),
        'The pipeline could not be run'
    )
    if (!started) return
    const { reused } = started
    toast.add({
        severity: reused ? 'info' : 'success',
        summary: reused ? 'Already running' : 'Run queued',
        detail: reused ? 'This pipeline has a run waiting or running.' : undefined,
        life: 3000
    })
    if (showsPipeline(started.pipelineId)) activeTab.value = 'runs'
}

// --- Preview ---

// A dry run with the form's values: a run of its own that writes nothing and
// shows in the Runs tab like a real run, where it opens on what it found. On a
// 200 the preview already waiting or running is kept (it runs with the values
// it was started with), with a toast.
const previewPipeline = usePreviewPipeline()

async function preview() {
    const started = await start(
        (pipelineId, properties) => previewPipeline.mutateAsync({ id: pipelineId, properties }),
        'The preview could not be started'
    )
    if (!started) return
    const { reused } = started
    toast.add({
        severity: reused ? 'info' : 'success',
        summary: reused ? 'Preview already running' : 'Preview queued',
        detail: reused ? 'A preview of this pipeline is already waiting or running.' : undefined,
        life: 3000
    })
    if (showsPipeline(started.pipelineId)) activeTab.value = 'runs'
}

// --- Schedules ---

// A scheduled run uses the saved values, so what is pending is saved first and
// the dialog's warnings follow the form. Open for an invalid pipeline too (the
// dialog warns), not for a deleted one, whose schedules are gone with it. The
// dialog is mounted only from its opening until it has closed, as it observes
// this pipeline's query too and would otherwise poll it a second time.
const scheduleMounted = ref(false)
const scheduleVisible = ref(false)

function openSchedules() {
    if (deleted.value) return
    void defaults.flush()
    scheduleMounted.value = true
    scheduleVisible.value = true
}

// --- Runs ---

const logVisible = ref(false)
const logRun = ref<JobRun | null>(null)
const cancelingId = ref<string | null>(null)

// A poll of the runs failed while runs are shown: say so above the table and
// keep the rows. Cleared by the next successful poll. A 404 says nothing here:
// the pipeline was deleted, and the pipeline's notice already explains it.
const runsRefreshError = computed(() =>
    runsQuery.isError.value && runsQuery.data.value && apiErrorStatus(runsQuery.error.value) !== 404
        ? `Could not refresh the runs: ${apiErrorMessage(runsQuery.error.value)}`
        : ''
)

// The open run as the latest poll sees it, so the dialog's status follows it.
const openRun = computed(() => runs.value.find((r) => r.id === logRun.value?.id) ?? logRun.value)

// Once the pipeline is deleted its runs stop polling, so the open run dialog
// keeps its last snapshot; it says why, with the page's own notice.
const runNotice = computed(() => (deleted.value ? refreshError.value : ''))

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
                        <PipelineStatusTags :valid="pipeline.valid" :last-run="pipeline.lastRun" />
                    </h1>
                    <p v-if="pipeline.description" class="page-sub">{{ pipeline.description }}</p>
                </div>
                <div class="head-actions">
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

            <Message
                v-if="refreshError"
                severity="warn"
                :closable="false"
                data-test="refresh-error"
            >
                {{ refreshError }}
            </Message>

            <Tabs v-model:value="activeTab">
                <TabList>
                    <Tab value="run" data-test="tab-run">Run</Tab>
                    <Tab value="runs" data-test="tab-runs">Runs</Tab>
                </TabList>
                <TabPanels>
                    <TabPanel value="run">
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
                                    @blur="saveAfterBlur"
                                />
                                <ToggleSwitch
                                    v-else-if="p.type === 'bool'"
                                    :input-id="`prop-${p.name}`"
                                    :model-value="values[p.name] === true"
                                    :data-test="`prop-${p.name}`"
                                    @update:model-value="setValue(p.name, $event, true)"
                                />
                                <MultiSelectAll
                                    v-else-if="p.type === 'list'"
                                    :input-id="`prop-${p.name}`"
                                    :model-value="list(p.name)"
                                    :options="p.options ?? []"
                                    :placeholder="`Choose ${p.name}`"
                                    :invalid="!!errors[p.name]"
                                    display="chip"
                                    :data-test="`prop-${p.name}`"
                                    fluid
                                    @update:model-value="setValue(p.name, ordered(p, $event))"
                                    @hide="defaults.flush()"
                                />
                                <PathInput
                                    v-else-if="p.type === 'path'"
                                    :id="`prop-${p.name}`"
                                    :model-value="text(p.name)"
                                    :label="p.name"
                                    :invalid="!!errors[p.name]"
                                    :data-test="`prop-${p.name}`"
                                    @update:model-value="setValue(p.name, $event)"
                                    @blur="saveAfterBlur"
                                    @browse="browse(p.name)"
                                />
                                <InputText
                                    v-else
                                    :id="`prop-${p.name}`"
                                    :model-value="text(p.name)"
                                    :invalid="!!errors[p.name]"
                                    fluid
                                    :data-test="`prop-${p.name}`"
                                    @update:model-value="setValue(p.name, $event)"
                                    @blur="saveAfterBlur"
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
                                    :disabled="!pipeline.valid || deleted"
                                    :loading="runPipeline.isPending.value"
                                    data-test="run-pipeline"
                                />
                                <Button
                                    type="button"
                                    label="Preview"
                                    icon="pi pi-eye"
                                    severity="secondary"
                                    :disabled="!pipeline.valid || deleted"
                                    :loading="previewPipeline.isPending.value"
                                    data-test="preview-pipeline"
                                    @click="preview"
                                />
                                <Button
                                    type="button"
                                    label="Schedule"
                                    icon="pi pi-calendar"
                                    severity="secondary"
                                    :disabled="deleted"
                                    data-test="schedule-pipeline"
                                    @click="openSchedules"
                                />
                            </div>
                        </form>
                    </TabPanel>
                    <TabPanel value="runs">
                        <Message
                            v-if="runsRefreshError"
                            severity="warn"
                            :closable="false"
                            class="runs-refresh-error"
                            data-test="runs-refresh-error"
                        >
                            {{ runsRefreshError }}
                        </Message>
                        <JobRunsTable
                            :runs="runs"
                            :jobs="[]"
                            :loading="runsQuery.isLoading.value"
                            :canceling-id="cancelingId"
                            :show-job="false"
                            @cancel="cancel"
                            @open="openLog"
                        />
                    </TabPanel>
                </TabPanels>
            </Tabs>

            <JobRunLogDialog
                v-model:visible="logVisible"
                :run="openRun"
                :title="pipeline.name"
                :notice="runNotice"
            />
            <PipelineScheduleDialog
                v-if="scheduleMounted"
                v-model:visible="scheduleVisible"
                :pipeline-id="pipeline.id"
                @hidden="scheduleMounted = false"
            />
            <FolderPickerDialog
                v-model:visible="pickerVisible"
                :start="text(pickerFor)"
                @select="pickFolder"
            />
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
.head-actions {
    display: flex;
    gap: 0.5rem;
    flex-shrink: 0;
}
.run-form {
    display: flex;
    flex-direction: column;
    gap: 0.9rem;
    max-width: 32rem;
}
.run-actions {
    display: flex;
    gap: 0.5rem;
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
.runs-refresh-error {
    margin-bottom: 1rem;
}
.muted {
    color: var(--app-text-muted);
    margin: 0;
}
</style>
