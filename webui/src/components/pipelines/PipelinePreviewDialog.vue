<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import Message from 'primevue/message'
import ProgressSpinner from 'primevue/progressspinner'
import Tag from 'primevue/tag'
import { useToast } from 'primevue/usetoast'
import { useCancelJobRun, usePipelinePreview, usePreviewRun } from '@/composables/useApi'
import { apiErrorMessage, apiErrorStatus } from '@/lib/apiError'
import type { PreviewFile } from '@/lib/api/types'
import { isActiveStatus, statusLabel, statusSeverity } from '@/lib/jobs'
import {
    fileName,
    formatBitRate,
    formatBytes,
    formatDuration,
    shownOf,
    trackDetail
} from '@/lib/previews'

// A pipeline preview: the run is polled until it ends, then what it found is
// shown side by side, the input files on the left and the files the pipeline
// would write on the right; a click on a file shows its container and tracks.
// The parent mounts it while in use, so nothing polls once it has closed.
const props = defineProps<{
    pipelineId: string
    runId: string
    title?: string
}>()

const visible = defineModel<boolean>('visible', { required: true })
// The dialog has closed (after its leave animation).
const emit = defineEmits<{ hidden: [] }>()

const toast = useToast()

const runQuery = usePreviewRun(
    () => props.runId,
    () => visible.value
)
const run = computed(() => runQuery.data.value)
// A stopping run (cancel_error) is still going: it ends with its own status,
// and the preview is stored only then.
const ended = computed(() => !!run.value && !isActiveStatus(run.value.status))
const waitingLabel = computed(() => {
    if (ended.value) return 'Loading the preview…'
    return run.value?.status === 'cancel_error' ? 'Stopping the preview…' : 'Preparing preview…'
})

const previewQuery = usePipelinePreview(
    () => props.pipelineId,
    () => props.runId,
    () => visible.value && ended.value
)
const preview = computed(() => previewQuery.data.value)

// What the dialog shows, in order: the preview once loaded (a later failed
// refetch keeps it), else why there is none, else that it is on its way.
const state = computed<'preview' | 'not-found' | 'error' | 'waiting'>(() => {
    if (preview.value) return 'preview'
    if (previewQuery.isError.value)
        return apiErrorStatus(previewQuery.error.value) === 404 ? 'not-found' : 'error'
    if (runQuery.isError.value && !run.value) return 'error'
    return 'waiting'
})
const loadError = computed(() =>
    previewQuery.isError.value
        ? apiErrorMessage(previewQuery.error.value)
        : apiErrorMessage(runQuery.error.value)
)

// --- Cancel ---

const canceling = ref(false)
const cancelRun = useCancelJobRun()
const cancelable = computed(() => !!run.value && isActiveStatus(run.value.status))

async function cancel() {
    canceling.value = true
    try {
        await cancelRun.mutateAsync(props.runId)
    } catch (err) {
        toast.add({
            severity: 'error',
            summary: 'The preview could not be canceled',
            detail: apiErrorMessage(err),
            life: 5000
        })
    } finally {
        canceling.value = false
    }
}

// --- The split view ---

type Side = 'input' | 'output'
const selected = ref<{ side: Side; index: number } | null>(null)
watch(
    () => props.runId,
    () => (selected.value = null)
)

const selectedFile = computed<PreviewFile | null>(() => {
    const s = selected.value
    const p = preview.value
    if (!s || !p) return null
    return (s.side === 'input' ? p.inputs : p.outputs)[s.index] ?? null
})

function select(side: Side, index: number) {
    const s = selected.value
    selected.value = s && s.side === side && s.index === index ? null : { side, index }
}

const isSelected = (side: Side, index: number) =>
    selected.value?.side === side && selected.value.index === index

// The other side of the selection: an output's input, an input's outputs.
function isRelated(side: Side, f: PreviewFile): boolean {
    const s = selectedFile.value
    if (!s || selected.value?.side === side) return false
    return side === 'input' ? s.source === f.path : f.source === s.path
}

const columns = computed(() => {
    const p = preview.value
    if (!p) return []
    return [
        {
            side: 'input' as const,
            label: 'Inputs',
            files: p.inputs,
            shown: shownOf(p.inputs.length, p.inputsTotal),
            empty: 'No input files found.'
        },
        {
            side: 'output' as const,
            label: 'Outputs',
            files: p.outputs,
            shown: shownOf(p.outputs.length, p.outputsTotal),
            empty: 'No files would be written.'
        }
    ]
})

const kindLabels = { video: 'Video', audio: 'Audio', subtitle: 'Subtitle' } as const
</script>

<template>
    <Dialog
        v-model:visible="visible"
        :header="title ? `Preview: ${title}` : 'Preview'"
        modal
        :style="{ width: '90vw', maxWidth: '72rem' }"
        :breakpoints="{ '640px': '100vw' }"
        @after-hide="emit('hidden')"
    >
        <div class="preview" data-test="preview">
            <div v-if="run" class="run-meta" data-test="preview-run">
                <Tag :value="statusLabel(run.status)" :severity="statusSeverity(run.status)" />
                <span class="muted">A preview writes no files.</span>
                <Button
                    v-if="cancelable"
                    label="Cancel"
                    icon="pi pi-times"
                    severity="secondary"
                    size="small"
                    :loading="canceling"
                    class="cancel"
                    data-test="preview-cancel"
                    @click="cancel"
                />
            </div>

            <div v-if="state === 'waiting'" class="waiting" data-test="preview-waiting">
                <ProgressSpinner style="width: 2rem; height: 2rem" stroke-width="4" />
                <span>{{ waitingLabel }}</span>
            </div>

            <Message
                v-else-if="state === 'not-found'"
                severity="warn"
                :closable="false"
                data-test="preview-not-found"
            >
                The preview did not complete<template v-if="run">
                    (run {{ statusLabel(run.status) }})</template
                >, so there is nothing to show. Its log is under
                <RouterLink :to="{ name: 'settings-jobs', query: { tab: 'runs' } }"
                    >Settings → Jobs → Runs</RouterLink
                >.
            </Message>

            <Message
                v-else-if="state === 'error'"
                severity="error"
                :closable="false"
                data-test="preview-error"
            >
                {{ loadError }}
            </Message>

            <template v-else-if="preview">
                <Message
                    v-if="preview.status === 'failed'"
                    severity="error"
                    :closable="false"
                    data-test="preview-failed"
                >
                    The preview failed: {{ preview.error || 'no reason given' }}. What it found
                    before is shown below.
                </Message>
                <Message
                    v-else-if="preview.status === 'canceled'"
                    severity="info"
                    :closable="false"
                    data-test="preview-canceled"
                >
                    The preview was canceled. What it found before is shown below.
                </Message>
                <Message
                    v-if="preview.errors.length"
                    severity="warn"
                    :closable="false"
                    data-test="preview-item-errors"
                >
                    <ul class="item-errors">
                        <li v-for="(e, i) in preview.errors" :key="i">
                            <strong>{{ e.node }}</strong>
                            <span v-if="e.item >= 0"> (item {{ e.item + 1 }})</span>:
                            {{ e.message }}
                        </li>
                    </ul>
                </Message>

                <div class="split">
                    <section
                        v-for="col in columns"
                        :key="col.side"
                        class="column"
                        :aria-label="col.label"
                        :data-test="`preview-${col.side}s`"
                    >
                        <h3 class="column-head">
                            {{ col.label }}
                            <span class="muted count">
                                {{ col.shown || col.files.length }}
                            </span>
                        </h3>
                        <p v-if="!col.files.length" class="muted empty">{{ col.empty }}</p>
                        <ul v-else class="files">
                            <li v-for="(f, i) in col.files" :key="`${f.path}-${i}`">
                                <button
                                    type="button"
                                    class="file"
                                    :class="{
                                        selected: isSelected(col.side, i),
                                        related: isRelated(col.side, f)
                                    }"
                                    :aria-pressed="isSelected(col.side, i)"
                                    :title="f.path"
                                    :data-test="`preview-${col.side}-${i}`"
                                    @click="select(col.side, i)"
                                >
                                    <span class="file-name">{{ fileName(f.path) }}</span>
                                    <span class="muted file-meta">
                                        {{ f.media.container }} ·
                                        {{ formatBytes(f.media.sizeBytes) }}
                                    </span>
                                </button>
                            </li>
                        </ul>
                    </section>
                </div>

                <section
                    v-if="selectedFile"
                    class="details"
                    aria-label="File details"
                    data-test="preview-details"
                >
                    <h3 class="details-path">{{ selectedFile.path }}</h3>
                    <p v-if="selectedFile.source" class="muted" data-test="preview-source">
                        From {{ selectedFile.source }}
                    </p>
                    <dl class="summary">
                        <div>
                            <dt>Container</dt>
                            <dd>{{ selectedFile.media.container }}</dd>
                        </div>
                        <div>
                            <dt>Duration</dt>
                            <dd>{{ formatDuration(selectedFile.media.durationSeconds) }}</dd>
                        </div>
                        <div>
                            <dt>Size</dt>
                            <dd>{{ formatBytes(selectedFile.media.sizeBytes) }}</dd>
                        </div>
                        <div>
                            <dt>Bit rate</dt>
                            <dd>{{ formatBitRate(selectedFile.media.bitRate) }}</dd>
                        </div>
                    </dl>
                    <table class="tracks" data-test="preview-tracks">
                        <thead>
                            <tr>
                                <th scope="col">#</th>
                                <th scope="col">Kind</th>
                                <th scope="col">Codec</th>
                                <th scope="col">Language</th>
                                <th scope="col">Details</th>
                                <th scope="col">Bit rate</th>
                            </tr>
                        </thead>
                        <tbody>
                            <tr
                                v-for="t in selectedFile.media.tracks"
                                :key="t.index"
                                :data-test="`preview-track-${t.index}`"
                            >
                                <td>{{ t.index }}</td>
                                <td>{{ kindLabels[t.kind] ?? t.kind }}</td>
                                <td>{{ t.codec }}</td>
                                <td>{{ t.language || '-' }}</td>
                                <td>{{ trackDetail(t) || t.title || '-' }}</td>
                                <td>{{ formatBitRate(t.bitRate) }}</td>
                            </tr>
                            <tr v-if="!selectedFile.media.tracks.length">
                                <td colspan="6" class="muted">No tracks.</td>
                            </tr>
                        </tbody>
                    </table>
                </section>
                <p v-else class="muted hint">Select a file to see its tracks.</p>
            </template>
        </div>
    </Dialog>
</template>

<style scoped>
.preview {
    display: flex;
    flex-direction: column;
    gap: 1rem;
}
.run-meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.85rem;
}
.cancel {
    margin-left: auto;
}
.waiting {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 1.5rem 0;
    color: var(--app-text-muted);
}
.item-errors {
    margin: 0;
    padding-left: 1.2rem;
}
.split {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 1rem;
}
@media (max-width: 640px) {
    .split {
        grid-template-columns: 1fr;
    }
}
.column {
    display: flex;
    flex-direction: column;
    min-width: 0;
    border: 1px solid var(--app-border);
    border-radius: var(--app-radius-lg);
    background: var(--app-panel);
}
.column-head {
    display: flex;
    justify-content: space-between;
    gap: 0.5rem;
    margin: 0;
    padding: 0.6rem 0.75rem;
    border-bottom: 1px solid var(--app-border);
    font-size: 0.95rem;
}
.count {
    font-weight: 400;
    font-size: 0.85rem;
}
.empty {
    margin: 0;
    padding: 0.75rem;
}
.files {
    list-style: none;
    margin: 0;
    padding: 0.25rem;
    max-height: 40vh;
    overflow-y: auto;
}
.file {
    display: flex;
    justify-content: space-between;
    gap: 0.75rem;
    width: 100%;
    padding: 0.45rem 0.5rem;
    border: 0;
    border-radius: var(--app-radius);
    background: none;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
}
.file:hover {
    background: var(--app-hover);
}
.file:focus-visible {
    outline: 2px solid var(--app-focus-ring);
}
.file.related {
    background: var(--app-hover);
    box-shadow: inset 3px 0 0 var(--app-accent);
}
.file.selected {
    background: var(--app-accent-soft);
}
.file-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}
.file-meta {
    flex-shrink: 0;
    font-size: 0.85rem;
}
.details {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
}
.details-path {
    margin: 0;
    font-size: 0.95rem;
    overflow-wrap: anywhere;
}
.details p {
    margin: 0;
}
.summary {
    display: flex;
    flex-wrap: wrap;
    gap: 1.5rem;
    margin: 0;
}
.summary dt {
    color: var(--app-text-muted);
    font-size: 0.8rem;
}
.summary dd {
    margin: 0;
}
.tracks {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.9rem;
}
.tracks th,
.tracks td {
    padding: 0.4rem 0.5rem;
    border-bottom: 1px solid var(--app-border);
    text-align: left;
}
.tracks th {
    color: var(--app-text-muted);
    font-weight: 500;
}
.hint {
    margin: 0;
}
</style>
