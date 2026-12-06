<script setup lang="ts">
import Toast from 'primevue/toast'
import { RUN_TOAST_GROUP, type MissingValues } from '@/lib/runToasts'

// The toasts of RUN_TOAST_GROUP (missingValuesToast of lib/runToasts.ts): a run
// or preview refused for properties with no value and no default, naming them
// with a link to the pipeline's Run tab. Mounted by each view that adds them.
const detailOf = (message: { detail?: unknown }) => message.detail as MissingValues
</script>

<template>
    <Toast :group="RUN_TOAST_GROUP">
        <template #message="{ message }">
            <i class="p-toast-message-icon pi pi-exclamation-triangle" aria-hidden="true" />
            <div class="p-toast-message-text" data-test="run-missing-values">
                <span class="p-toast-summary">{{ message.summary }}</span>
                <div class="p-toast-detail">
                    No value and no default for: {{ detailOf(message).names.join(', ') }}.
                    <RouterLink
                        :to="{
                            name: 'pipeline',
                            params: { id: detailOf(message).pipelineId },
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
</template>

<style scoped>
.toast-link {
    color: inherit;
    font-weight: 600;
    text-decoration: underline;
}
</style>
