<script setup lang="ts">
import { ref, watch } from 'vue'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import NodeSettingsForm from '@/components/pipelines/NodeSettingsForm.vue'
import type { NodeType } from '@/lib/api/types'
import {
    activeSettings,
    controlsVisibility,
    type FlowNode,
    withActiveDefaults
} from '@/lib/pipelines'

// Edits one node in a dialog: its settings and its unwired value inputs. The
// form works on a copy; Apply hands it back, Cancel (or closing) drops it.
// A setting that shows (on opening, or when the setting it shows by changes)
// with no value gets its default. Values of hidden settings are kept while the
// dialog is open, so switching back loses nothing, and dropped on Apply, with
// any key that is no setting of the type.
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
        const stored = copy(props.node.data.settings)
        settings.value = props.nodeType ? withActiveDefaults(props.nodeType, stored) : stored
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

function updateSetting(key: string, value: unknown) {
    const next = withValue(settings.value, key, value)
    const t = props.nodeType
    settings.value = t && controlsVisibility(t, key) ? withActiveDefaults(t, next) : next
}

function apply() {
    if (!props.nodeType) return
    emit('apply', activeSettings(props.nodeType, settings.value), inputs.value)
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
            @update="updateSetting"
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
