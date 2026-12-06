<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import Message from 'primevue/message'
import { useJobRunLog } from '@/composables/useApi'
import { apiErrorMessage } from '@/lib/apiError'

// A run's log, after aether's LogViewer: polled while mounted and kept
// scrolled to its end, so a running job's lines show as they come.
const props = defineProps<{
    runId: string
}>()

const {
    data: logText,
    isError,
    error
} = useJobRunLog(
    () => props.runId,
    () => true
)

const logBox = ref<HTMLElement | null>(null)
watch(
    logText,
    async () => {
        await nextTick()
        if (logBox.value) logBox.value.scrollTop = logBox.value.scrollHeight
    },
    { immediate: true }
)
</script>

<template>
    <Message v-if="isError" severity="error" :closable="false" class="log-error">
        {{ apiErrorMessage(error) }}
    </Message>
    <div ref="logBox" class="log-content">
        <pre v-if="logText" data-test="run-log">{{ logText }}</pre>
        <div v-else class="log-empty">
            <i class="pi pi-file" aria-hidden="true"></i>
            <p>No log output</p>
        </div>
    </div>
</template>

<style scoped>
.log-error {
    margin-bottom: 0.75rem;
}
.log-content {
    max-height: 70vh;
    overflow-y: auto;
    padding: 1rem;
    border: 1px solid var(--app-border);
    border-radius: var(--app-radius-lg);
    background: var(--app-background);
}
.log-content pre {
    margin: 0;
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
    font-size: 0.8rem;
    line-height: 1.6;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
}
.log-empty {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.5rem;
    padding: 2rem;
    color: var(--app-text-muted);
}
.log-empty .pi {
    font-size: 1.5rem;
}
.log-empty p {
    margin: 0;
}
</style>
