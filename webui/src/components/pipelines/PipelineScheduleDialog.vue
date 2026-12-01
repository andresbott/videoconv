<script setup lang="ts">
import { computed } from 'vue'
import ScheduleDialog from '@/components/schedules/ScheduleDialog.vue'
import { useNodeTypes, usePipeline, usePipelineSchedules } from '@/composables/useApi'
import { apiErrorMessage } from '@/lib/apiError'
import { scheduleWarnings } from '@/lib/pipelines'

// The schedules of one pipeline. It reads the pipeline itself (shared with its
// page through the query cache) to warn about what makes a scheduled run fail:
// a fire runs with the saved values only. The schedules are fetched while the
// dialog is open.
const props = defineProps<{
    pipelineId: string
}>()

const visible = defineModel<boolean>('visible', { required: true })
// The dialog has closed (after its leave animation).
const emit = defineEmits<{ hidden: [] }>()

const pipelineQuery = usePipeline(() => props.pipelineId)
const typesQuery = useNodeTypes()
const { schedules, mutations, query } = usePipelineSchedules(
    () => props.pipelineId,
    () => visible.value
)

const pipeline = computed(() => pipelineQuery.data.value)
const title = computed(() => (pipeline.value ? `Schedules: ${pipeline.value.name}` : 'Schedules'))
// Waits for the catalogue too: without it every property looks unsaved.
const warnings = computed(() =>
    pipeline.value && typesQuery.data.value
        ? scheduleWarnings(pipeline.value, typesQuery.data.value)
        : []
)
const loadError = computed(() => (query.isError.value ? apiErrorMessage(query.error.value) : ''))
</script>

<template>
    <ScheduleDialog
        v-model:visible="visible"
        :title="title"
        :schedules="schedules"
        :mutations="mutations"
        :loading="query.isLoading.value"
        :load-error="loadError"
        note="Each scheduled run uses the pipeline's saved values, as Run on the pipelines list does. A run due while the pipeline is still running is skipped."
        :warnings="warnings"
        @hidden="emit('hidden')"
    />
</template>
