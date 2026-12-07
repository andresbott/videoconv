<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Message from 'primevue/message'
import ProgressSpinner from 'primevue/progressspinner'
import { usePipelinePreview } from '@/composables/useApi'
import { apiErrorMessage, apiErrorStatus } from '@/lib/apiError'
import type { JobRun, PreviewFile } from '@/lib/api/types'
import { isActiveStatus } from '@/lib/jobs'
import {
    fileName,
    formatBitRate,
    formatBytes,
    formatDuration,
    shownOf,
    trackDetail,
    unknownMedia
} from '@/lib/previews'

// What a pipeline preview run found: the input files on the left and the files
// the pipeline would write on the right; a click on a file shows its container
// and tracks. The run comes from the parent (a runs list that polls it), and
// the result is read once the run has ended. Mounted only while shown. An item
// error the pipeline sent to an error output (handled, so it does not fail the
// run) is marked as such, and a file whose media is unknown (its probe failed)
// says so instead of a zero size and length.
const props = defineProps<{
    run: JobRun
}>()

// A stopping run (cancel_error) is still going: it ends with its own status,
// and the preview is stored only then.
const ended = computed(() => !isActiveStatus(props.run.status))
// startedAt is set only once the run's task runs, so a run that ended without
// it (canceled or failed while waiting) never stored a result to read.
const neverStarted = computed(() => ended.value && !props.run.startedAt)
const waitingLabel = computed(() => {
    if (ended.value) return 'Loading the preview…'
    return props.run.status === 'cancel_error' ? 'Stopping the preview…' : 'Preparing preview…'
})

const previewQuery = usePipelinePreview(
    () => props.run.pipelineId ?? '',
    () => props.run.id,
    () => ended.value && !neverStarted.value
)
const preview = computed(() => previewQuery.data.value)

// What is shown, in order: that a run which never started has nothing to show,
// the preview once loaded (a later failed refetch keeps it), else why there is
// none, else that it is on its way.
const state = computed<'not-started' | 'preview' | 'not-found' | 'error' | 'waiting'>(() => {
    if (neverStarted.value) return 'not-started'
    if (preview.value) return 'preview'
    if (previewQuery.isError.value)
        return apiErrorStatus(previewQuery.error.value) === 404 ? 'not-found' : 'error'
    return 'waiting'
})

// --- The split view ---

type Side = 'input' | 'output'
const selected = ref<{ side: Side; index: number } | null>(null)
watch(
    () => props.run.id,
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
    <div class="preview" data-test="preview">
        <p class="muted note">A preview writes no files.</p>

        <div v-if="state === 'waiting'" class="waiting" data-test="preview-waiting">
            <ProgressSpinner style="width: 2rem; height: 2rem" stroke-width="4" />
            <span>{{ waitingLabel }}</span>
        </div>

        <Message
            v-else-if="state === 'not-started'"
            severity="info"
            :closable="false"
            data-test="preview-not-started"
        >
            This preview did not start, so it has no result.
        </Message>

        <Message
            v-else-if="state === 'not-found'"
            severity="warn"
            :closable="false"
            data-test="preview-not-found"
        >
            This preview's result is no longer kept; see the log.
        </Message>

        <Message
            v-else-if="state === 'error'"
            severity="error"
            :closable="false"
            data-test="preview-error"
        >
            {{ apiErrorMessage(previewQuery.error.value) }}
        </Message>

        <template v-else-if="preview">
            <Message
                v-if="preview.status === 'failed'"
                severity="error"
                :closable="false"
                data-test="preview-failed"
            >
                The preview failed: {{ preview.error || 'no reason given' }}. What it found before
                is shown below.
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
                        <em v-if="e.handled" data-test="item-error-handled"
                            >(sent to error output)</em
                        >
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
                                <span v-if="unknownMedia(f.media)" class="muted file-meta">
                                    media unknown
                                </span>
                                <span v-else class="muted file-meta">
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
                <p
                    v-if="unknownMedia(selectedFile.media)"
                    class="muted"
                    data-test="preview-media-unknown"
                >
                    Nothing is known about this file's media.
                </p>
                <dl v-else class="summary">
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
</template>

<style scoped>
.preview {
    display: flex;
    flex-direction: column;
    gap: 1rem;
}
.note {
    margin: 0;
    font-size: 0.85rem;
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
