<script setup lang="ts">
import { ref, watch } from 'vue'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import NodeSettingsForm from '@/components/pipelines/NodeSettingsForm.vue'
import type { NodeType } from '@/lib/api/types'
import type { FlowNode } from '@/lib/pipelines'

// Edits one node in a dialog: its settings and its unwired value inputs. The
// form works on a copy; Apply hands it back, Cancel (or closing) drops it.
const props = defineProps<{
    node?: FlowNode
    nodeType?: NodeType
    title: string
    wired: string[]
}>()
const emit = defineEmits<{
    apply: [settings: Record<string, unknown>, inputs: Record<string, unknown>]
}>()
const visible = defineModel<boolean>('visible', { required: true })

const settings = ref<Record<string, unknown>>({})
const inputs = ref<Record<string, unknown>>({})
// While the form's folder picker is open, Escape closes only the picker: every
// open PrimeVue dialog listens for it on the document.
const picking = ref(false)

function copy<T>(v: T): T {
    return JSON.parse(JSON.stringify(v)) as T
}

// Each opening starts from the node as it is now.
watch(
    () => [visible.value, props.node?.id] as const,
    ([open]) => {
        if (!open || !props.node) return
        picking.value = false
        settings.value = copy(props.node.data.settings)
        inputs.value = copy(props.node.data.inputs)
    },
    { immediate: true }
)

function withValue(m: Record<string, unknown>, key: string, value: unknown) {
    const out = { ...m }
    if (value === undefined) delete out[key]
    else out[key] = value
    return out
}

function apply() {
    emit('apply', settings.value, inputs.value)
    visible.value = false
}
</script>

<template>
    <Dialog
        v-model:visible="visible"
        :header="`Edit ${title}`"
        modal
        :close-on-escape="!picking"
        :style="{ width: '28rem' }"
        :breakpoints="{ '640px': '100vw' }"
        data-test="node-edit-dialog"
    >
        <NodeSettingsForm
            v-if="node && nodeType"
            :node-id="node.id"
            :node-type="nodeType"
            :settings="settings"
            :inputs="inputs"
            :wired="wired"
            @update="(k, v) => (settings = withValue(settings, k, v))"
            @input="(k, v) => (inputs = withValue(inputs, k, v))"
            @picking="picking = $event"
        />
        <p v-else class="muted">
            This node's type is not in the catalogue; there is nothing to edit.
        </p>
        <template #footer>
            <Button label="Cancel" severity="secondary" text @click="visible = false" />
            <Button
                label="Apply"
                icon="pi pi-check"
                :disabled="!nodeType"
                data-test="node-edit-apply"
                @click="apply"
            />
        </template>
    </Dialog>
</template>
