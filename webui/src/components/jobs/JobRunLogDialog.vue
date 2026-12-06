<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Dialog from 'primevue/dialog'
import Message from 'primevue/message'
import Tab from 'primevue/tab'
import TabList from 'primevue/tablist'
import TabPanel from 'primevue/tabpanel'
import TabPanels from 'primevue/tabpanels'
import Tabs from 'primevue/tabs'
import Tag from 'primevue/tag'
import JobRunLog from '@/components/jobs/JobRunLog.vue'
import PipelinePreviewResult from '@/components/pipelines/PipelinePreviewResult.vue'
import type { JobRun } from '@/lib/api/types'
import { formatDate } from '@/lib/format'
import { isPreviewRun, runDuration, statusLabel, statusSeverity } from '@/lib/jobs'

// A run's details: its status and times over its log. A pipeline preview run
// has two tabs, Result (what the preview found) and Log, and opens on Result.
// The tabs are lazy, so the log is polled only while its tab is open, and
// nothing is polled once the dialog has closed. A `notice` from the parent
// (the pipeline page's "This pipeline no longer exists.") shows above the run,
// which stays as last handed down.
const props = defineProps<{
    run: JobRun | null
    title?: string
    notice?: string
}>()

const visible = defineModel<boolean>('visible', { required: true })

const isPreview = computed(() => isPreviewRun(props.run))
const header = computed(() => {
    const what = isPreview.value ? 'Preview run' : 'Run log'
    return props.title ? `${what}: ${props.title}` : what
})

// Every opening, and every other run, starts on the Result tab.
const tab = ref<'result' | 'log'>('result')
watch([visible, () => props.run?.id], ([open], [wasOpen, wasRun]) => {
    if ((open && !wasOpen) || props.run?.id !== wasRun) tab.value = 'result'
})
</script>

<template>
    <Dialog
        v-model:visible="visible"
        :header="header"
        modal
        :style="{ width: '90vw', maxWidth: isPreview ? '72rem' : '64rem' }"
        :breakpoints="{ '640px': '100vw' }"
    >
        <Message
            v-if="notice"
            severity="warn"
            :closable="false"
            class="run-notice"
            data-test="run-notice"
        >
            {{ notice }}
        </Message>
        <div v-if="run" class="run-meta" data-test="run-log-meta">
            <Tag :value="statusLabel(run.status)" :severity="statusSeverity(run.status)" />
            <span>Queued {{ formatDate(run.queuedAt) }}</span>
            <span v-if="run.startedAt">· Started {{ formatDate(run.startedAt) }}</span>
            <span v-if="run.endedAt">· Took {{ runDuration(run) }}</span>
        </div>
        <Tabs v-if="run && isPreview" v-model:value="tab" lazy>
            <TabList>
                <Tab value="result" data-test="run-tab-result">Result</Tab>
                <Tab value="log" data-test="run-tab-log">Log</Tab>
            </TabList>
            <TabPanels class="run-panels">
                <TabPanel value="result">
                    <PipelinePreviewResult :run="run" />
                </TabPanel>
                <TabPanel value="log">
                    <JobRunLog :run-id="run.id" />
                </TabPanel>
            </TabPanels>
        </Tabs>
        <JobRunLog v-else-if="run" :run-id="run.id" />
    </Dialog>
</template>

<style scoped>
.run-notice {
    margin-bottom: 0.75rem;
}
.run-meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    margin-bottom: 0.75rem;
    font-size: 0.85rem;
    color: var(--app-text-muted);
}
.run-panels {
    padding: 1rem 0 0;
}
</style>
