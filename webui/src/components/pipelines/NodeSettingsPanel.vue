<script setup lang="ts">
import { reactive, watch } from 'vue'
import Button from 'primevue/button'
import InputNumber from 'primevue/inputnumber'
import InputText from 'primevue/inputtext'
import Select from 'primevue/select'
import Textarea from 'primevue/textarea'
import ToggleSwitch from 'primevue/toggleswitch'
import type { NodeSetting, NodeType } from '@/lib/api/types'

// The selected node's settings: a form generated from its type's setting
// schema by kind. An emptied optional field drops the setting (undefined).
const props = defineProps<{
    nodeId: string
    title: string
    nodeType?: NodeType
    settings: Record<string, unknown>
}>()
const emit = defineEmits<{ update: [name: string, value: unknown]; remove: [] }>()

// A textList is edited as one value per line. The text is kept as typed, so a
// fresh empty line survives; it is rebuilt only when the value changes elsewhere.
const lists = reactive<Record<string, string>>({})

function parseList(text: string) {
    return text
        .split('\n')
        .map((l) => l.trim())
        .filter((l) => l !== '')
}

function asList(v: unknown): string[] {
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []
}

watch(
    () => [props.nodeId, props.settings, props.nodeType] as const,
    ([id, settings, t], old) => {
        // Another node: the drafts were the previous one's.
        if (old && old[0] !== id) for (const k of Object.keys(lists)) delete lists[k]
        for (const s of t?.settings ?? []) {
            if (s.kind !== 'textList') continue
            const value = asList(settings[s.name])
            const draft = lists[s.name]
            if (draft === undefined || JSON.stringify(parseList(draft)) !== JSON.stringify(value)) {
                lists[s.name] = value.join('\n')
            }
        }
    },
    { immediate: true, deep: true }
)

function setList(s: NodeSetting, text: string) {
    lists[s.name] = text
    emit('update', s.name, parseList(text))
}

function text(s: NodeSetting) {
    const v = props.settings[s.name]
    return typeof v === 'string' ? v : ''
}

function setText(s: NodeSetting, v: string | undefined) {
    emit('update', s.name, !v && !s.required && s.default === undefined ? undefined : (v ?? ''))
}

// An optional toggle has three states: no value, on and off.
const TRI_STATE = [
    { label: 'No default', value: 'none' },
    { label: 'On', value: 'on' },
    { label: 'Off', value: 'off' }
]

function triState(s: NodeSetting) {
    const v = props.settings[s.name]
    return v === true ? 'on' : v === false ? 'off' : 'none'
}

function fromTriState(v: string) {
    return v === 'on' ? true : v === 'off' ? false : undefined
}

function num(s: NodeSetting) {
    const v = props.settings[s.name]
    return typeof v === 'number' ? v : null
}
</script>

<template>
    <aside class="settings-panel" data-test="node-settings">
        <h3 class="panel-title">{{ title }}</h3>
        <p v-if="!nodeType" class="muted">
            This node's type is not in the catalogue. Delete it, or keep it to fix later.
        </p>
        <form v-else class="fields" @submit.prevent>
            <div v-for="s in nodeType.settings" :key="s.name" class="field">
                <label :for="`setting-${s.name}`">
                    {{ s.label
                    }}<span v-if="s.required" class="required" aria-hidden="true">*</span>
                </label>
                <InputNumber
                    v-if="s.kind === 'number'"
                    :input-id="`setting-${s.name}`"
                    :model-value="num(s)"
                    :input-props="{ 'data-test': `setting-${s.name}` }"
                    fluid
                    @update:model-value="emit('update', s.name, $event ?? undefined)"
                />
                <Select
                    v-else-if="s.kind === 'bool' && !s.required"
                    :input-id="`setting-${s.name}`"
                    :model-value="triState(s)"
                    :options="TRI_STATE"
                    option-label="label"
                    option-value="value"
                    :data-test="`setting-${s.name}`"
                    fluid
                    @update:model-value="emit('update', s.name, fromTriState($event))"
                />
                <ToggleSwitch
                    v-else-if="s.kind === 'bool'"
                    :input-id="`setting-${s.name}`"
                    :model-value="settings[s.name] === true"
                    :data-test="`setting-${s.name}`"
                    @update:model-value="emit('update', s.name, $event)"
                />
                <Select
                    v-else-if="s.kind === 'select'"
                    :input-id="`setting-${s.name}`"
                    :model-value="settings[s.name]"
                    :options="s.options ?? []"
                    :data-test="`setting-${s.name}`"
                    fluid
                    @update:model-value="emit('update', s.name, $event)"
                />
                <Textarea
                    v-else-if="s.kind === 'textList'"
                    :id="`setting-${s.name}`"
                    :model-value="lists[s.name] ?? ''"
                    rows="4"
                    auto-resize
                    fluid
                    :data-test="`setting-${s.name}`"
                    @update:model-value="setList(s, $event ?? '')"
                />
                <InputText
                    v-else
                    :id="`setting-${s.name}`"
                    :model-value="text(s)"
                    :placeholder="s.kind === 'path' ? '/path' : ''"
                    fluid
                    :data-test="`setting-${s.name}`"
                    @update:model-value="setText(s, $event)"
                />
                <small v-if="s.kind === 'textList'" class="muted">One per line.</small>
            </div>
        </form>
        <Button
            label="Delete node"
            icon="pi pi-trash"
            severity="danger"
            text
            size="small"
            data-test="node-delete"
            @click="emit('remove')"
        />
    </aside>
</template>

<style scoped>
.settings-panel {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    padding: 0.75rem;
}
.panel-title {
    margin: 0;
    font-size: 0.95rem;
    font-weight: 600;
}
.fields {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
}
.field {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
}
.field label {
    font-size: 0.85rem;
    font-weight: 500;
}
.required {
    margin-left: 0.15rem;
    color: var(--app-danger);
}
.settings-panel > :deep(.p-button) {
    align-self: flex-start;
}
</style>
