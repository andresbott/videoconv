<script setup lang="ts">
import { computed } from 'vue'
import Tag from 'primevue/tag'
import type { PipelineLastRun } from '@/lib/api/types'
import { formatDate } from '@/lib/format'
import { statusLabel, statusSeverity } from '@/lib/jobs'

// A pipeline's status: whether its graph is valid and, beside it, the state of
// its latest run. Two independent facts, so two tags; no run tag when the
// pipeline has no run in the server's history.
const props = defineProps<{ valid: boolean; lastRun?: PipelineLastRun }>()

const runTitle = computed(() => {
    const r = props.lastRun
    if (!r) return ''
    return r.endedAt ? `Last run ended ${formatDate(r.endedAt)}` : 'Last run'
})
</script>

<template>
    <span class="status-tags">
        <Tag v-if="valid" value="Valid" severity="success" data-test="validity" />
        <Tag v-else value="Invalid" severity="warn" data-test="validity" />
        <Tag
            v-if="lastRun"
            :value="statusLabel(lastRun.status)"
            :severity="statusSeverity(lastRun.status)"
            :title="runTitle"
            data-test="last-run-status"
        />
    </span>
</template>

<style scoped>
.status-tags {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    flex-wrap: wrap;
    vertical-align: middle;
}
</style>
