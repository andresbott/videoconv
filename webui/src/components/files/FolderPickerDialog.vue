<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Button from 'primevue/button'
import Checkbox from 'primevue/checkbox'
import Dialog from 'primevue/dialog'
import Message from 'primevue/message'
import { useDirectories } from '@/composables/useApi'
import { apiErrorMessage, apiErrorStatus, fieldErrors } from '@/lib/apiError'

// Browses the server's folders (inside the configured roots) and picks one.
// It opens at `start`; a start folder that is missing falls back to its
// nearest existing parent, one naming a file to its parent, and one the server
// refuses otherwise (outside the roots) to the list of roots. Select emits the shown folder and closes.
// With no roots at all it only says browsing is off.
const visible = defineModel<boolean>('visible', { required: true })
const props = defineProps<{ start: string }>()
const emit = defineEmits<{ select: [path: string] }>()

// The folder shown; '' is the list of roots.
const current = ref('')
const hidden = ref(false)
// The start folder that could not be opened, said once above the list.
const notice = ref('')

watch(
    visible,
    (open) => {
        if (!open) return
        current.value = props.start.trim()
        notice.value = ''
    },
    { immediate: true }
)

const query = useDirectories(current, hidden, visible)
const listing = computed(() => (query.isError.value ? undefined : query.data.value))
const atRoots = computed(() => current.value === '')
// No root to list: the server has browsing off (Files.Disabled), or none of its
// folders exist. The property field still takes a typed path.
const off = computed(() => atRoots.value && !!listing.value && !listing.value.entries.length)

// The folder above path, or '' (the roots) when there is none.
function parentOf(path: string): string {
    const trimmed = path.replace(/\/+$/, '')
    const i = trimmed.lastIndexOf('/')
    if (i < 0 || trimmed === '') return ''
    return i === 0 ? '/' : trimmed.slice(0, i)
}

// The /path detail of the 422 the server sends for a path that names no folder
// (fsbrowse.ErrNotDirectory), compared trimmed and case-insensitively.
const NOT_A_FOLDER = 'not a folder'

function namesNoFolder(err: unknown): boolean {
    return fieldErrors(err).path?.trim().toLowerCase() === NOT_A_FOLDER
}

// A missing folder or one naming a file moves up to its parent, one the server
// refuses otherwise to the roots; the first one that failed is noted.
watch(
    () => query.error.value,
    (err) => {
        if (!err || atRoots.value) return
        const status = apiErrorStatus(err)
        if (status !== 404 && status !== 422) return
        if (!notice.value) notice.value = current.value
        const up = status === 404 || namesNoFolder(err)
        current.value = up ? parentOf(current.value) : ''
    }
)

const fatalError = computed(() => {
    const err = query.error.value
    if (!err) return ''
    const status = apiErrorStatus(err)
    if ((status === 404 || status === 422) && !atRoots.value) return ''
    return apiErrorMessage(err)
})

function open(path: string) {
    notice.value = ''
    current.value = path
}

function up() {
    open(listing.value?.parent ?? parentOf(current.value))
}

function select() {
    const path = listing.value?.path
    if (!path) return
    emit('select', path)
    visible.value = false
}
</script>

<template>
    <Dialog
        v-model:visible="visible"
        header="Choose a folder"
        modal
        :style="{ width: '32rem' }"
        :breakpoints="{ '640px': '100vw' }"
    >
        <div class="picker">
            <div class="location">
                <Button
                    icon="pi pi-arrow-up"
                    text
                    severity="secondary"
                    aria-label="Up one folder"
                    :disabled="atRoots"
                    data-test="folder-up"
                    @click="up"
                />
                <span class="current" data-test="folder-current">
                    {{ atRoots ? 'Folders you can browse' : (listing?.path ?? current) }}
                </span>
            </div>
            <Message v-if="off" severity="info" :closable="false" data-test="folder-off">
                Folder browsing is turned off on the server, or none of its folders exist. Type the
                path in the field instead.
            </Message>
            <Message
                v-else-if="notice"
                severity="warn"
                size="small"
                :closable="false"
                data-test="folder-notice"
            >
                {{ notice }} could not be opened.
            </Message>
            <Message v-if="fatalError" severity="error" :closable="false" data-test="folder-error">
                {{ fatalError }}
            </Message>
            <div v-else-if="!off" class="entries" role="list" aria-label="Subfolders">
                <button
                    v-for="e in listing?.entries ?? []"
                    :key="e.path"
                    type="button"
                    class="entry"
                    role="listitem"
                    data-test="folder-entry"
                    @click="open(e.path)"
                >
                    <i class="pi pi-folder" aria-hidden="true" />
                    {{ e.name }}
                </button>
                <p v-if="listing && !listing.entries.length" class="muted" data-test="folder-empty">
                    No subfolders.
                </p>
            </div>
            <label v-if="!off" class="hidden-toggle">
                <Checkbox v-model="hidden" binary data-test="folder-hidden" />
                Show hidden folders
            </label>
        </div>
        <template #footer>
            <Button label="Cancel" text severity="secondary" @click="visible = false" />
            <Button
                label="Select this folder"
                icon="pi pi-check"
                :disabled="atRoots || !listing"
                data-test="folder-select"
                @click="select"
            />
        </template>
    </Dialog>
</template>

<style scoped>
.picker {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    padding: 0.25rem 0;
}
.location {
    display: flex;
    align-items: center;
    gap: 0.5rem;
}
.current {
    font-family: var(--p-font-family-mono, monospace);
    overflow-wrap: anywhere;
}
.entries {
    display: flex;
    flex-direction: column;
    max-height: 20rem;
    min-height: 6rem;
    overflow-y: auto;
    border: 1px solid var(--p-content-border-color);
    border-radius: var(--p-content-border-radius);
}
.entry {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    padding: 0.5rem 0.75rem;
    border: none;
    background: none;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
}
.entry:hover,
.entry:focus-visible {
    background: var(--p-content-hover-background);
}
.hidden-toggle {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.9rem;
}
.muted {
    color: var(--app-text-muted);
    margin: 0.75rem;
}
</style>
