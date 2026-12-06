<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import Button from 'primevue/button'
import InputNumber from 'primevue/inputnumber'
import InputText from 'primevue/inputtext'
import MultiSelect from 'primevue/multiselect'
import Select from 'primevue/select'
import Textarea from 'primevue/textarea'
import ToggleSwitch from 'primevue/toggleswitch'
import FolderPickerDialog from '@/components/files/FolderPickerDialog.vue'
import type { NodePort, NodeSetting, NodeType } from '@/lib/api/types'
import {
    acceptsValue,
    PROPERTY_TYPE_SETTING,
    propertyType,
    VALUE_TYPE_LABELS,
    VALUE_TYPES
} from '@/lib/pipelines'

// A node's settings and the values of its unwired value inputs: a form
// generated from its type's schema by kind. A `value` setting (a property's
// default) takes the kind of the property's type. An emptied optional field
// drops the setting (undefined).
const props = defineProps<{
    nodeId: string
    nodeType: NodeType
    settings: Record<string, unknown>
    inputs?: Record<string, unknown>
    // The input ports that have a wire; they get their value from it.
    wired?: string[]
}>()
const emit = defineEmits<{
    update: [name: string, value: unknown]
    input: [port: string, value: unknown]
    // Whether the folder picker is open, so a host dialog can leave Escape to it.
    picking: [open: boolean]
}>()

const valueType = computed(() =>
    props.nodeType.role === 'property' ? propertyType(props.nodeType, props.settings) : 'text'
)

/** The kind a setting is edited as: a `value` setting takes the property's type. */
function kindOf(s: NodeSetting) {
    return s.kind === 'value' ? valueType.value : s.kind
}

const isTypeSetting = (s: NodeSetting) =>
    props.nodeType.role === 'property' && s.name === PROPERTY_TYPE_SETTING

const TYPE_OPTIONS = VALUE_TYPES.map((v) => ({ label: VALUE_TYPE_LABELS[v], value: v }))

// Changing a property's type drops a default the new type cannot hold.
function setType(v: string) {
    emit('update', PROPERTY_TYPE_SETTING, v)
    const def = props.settings.default
    const vt = VALUE_TYPES.find((x) => x === v)
    if (def !== undefined && vt && !acceptsValue(vt, def)) emit('update', 'default', undefined)
}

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
        for (const s of t.settings) {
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

// A multiSelect is stored in the order of its options, whatever the click order.
// Like an emptied text field, an emptied optional one with no default is dropped.
function setPicked(s: NodeSetting, picked: string[] | null | undefined) {
    const value = (s.options ?? []).filter((o) => (picked ?? []).includes(o))
    emit(
        'update',
        s.name,
        !value.length && !s.required && s.default === undefined ? undefined : value
    )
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

// --- Value inputs without a wire ---

const valueInputs = computed(() =>
    props.nodeType.inputs.filter((p) => !p.stream && !(props.wired ?? []).includes(p.name))
)

function inputText(p: NodePort) {
    const v = props.inputs?.[p.name]
    return typeof v === 'string' ? v : ''
}

function inputNum(p: NodePort) {
    const v = props.inputs?.[p.name]
    return typeof v === 'number' ? v : null
}

// --- The folder picker of a path setting or path input ---

// It opens at the typed folder; the folder chosen there fills the field. The
// dialog is mounted on the first browse, as most nodes have no folder field.
const pickerFor = ref<{ kind: 'setting' | 'input'; name: string }>()
const pickerVisible = ref(false)
const pickerMounted = ref(false)

watch(pickerVisible, (open) => emit('picking', open))

function browse(kind: 'setting' | 'input', name: string) {
    pickerFor.value = { kind, name }
    pickerMounted.value = true
    pickerVisible.value = true
}

const pickerStart = computed(() => {
    const f = pickerFor.value
    const v = f && (f.kind === 'setting' ? props.settings : props.inputs)?.[f.name]
    return typeof v === 'string' ? v : ''
})

function pickFolder(path: string) {
    const f = pickerFor.value
    if (!f) return
    if (f.kind === 'input') {
        emit('input', f.name, path)
        return
    }
    const s = props.nodeType.settings.find((x) => x.name === f.name)
    if (s) setText(s, path)
}
</script>

<template>
    <form class="fields" data-test="node-settings-form" @submit.prevent>
        <div v-for="s in nodeType.settings" :key="s.name" class="field">
            <label :for="`setting-${s.name}`">
                {{ s.label }}<span v-if="s.required" class="required" aria-hidden="true">*</span>
            </label>
            <Select
                v-if="isTypeSetting(s)"
                :input-id="`setting-${s.name}`"
                :model-value="valueType"
                :options="TYPE_OPTIONS"
                option-label="label"
                option-value="value"
                :data-test="`setting-${s.name}`"
                fluid
                @update:model-value="setType($event)"
            />
            <InputNumber
                v-else-if="kindOf(s) === 'number'"
                :input-id="`setting-${s.name}`"
                :model-value="num(s)"
                :input-props="{ 'data-test': `setting-${s.name}` }"
                fluid
                @update:model-value="emit('update', s.name, $event ?? undefined)"
            />
            <Select
                v-else-if="kindOf(s) === 'bool' && !s.required"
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
                v-else-if="kindOf(s) === 'bool'"
                :input-id="`setting-${s.name}`"
                :model-value="settings[s.name] === true"
                :data-test="`setting-${s.name}`"
                @update:model-value="emit('update', s.name, $event)"
            />
            <Select
                v-else-if="kindOf(s) === 'select'"
                :input-id="`setting-${s.name}`"
                :model-value="settings[s.name]"
                :options="s.options ?? []"
                :data-test="`setting-${s.name}`"
                fluid
                @update:model-value="emit('update', s.name, $event)"
            />
            <MultiSelect
                v-else-if="kindOf(s) === 'multiSelect'"
                :input-id="`setting-${s.name}`"
                :model-value="asList(settings[s.name])"
                :options="s.options ?? []"
                :placeholder="`Choose ${s.label.toLowerCase()}`"
                display="chip"
                :data-test="`setting-${s.name}`"
                fluid
                @update:model-value="setPicked(s, $event)"
            />
            <Textarea
                v-else-if="kindOf(s) === 'textList'"
                :id="`setting-${s.name}`"
                :model-value="lists[s.name] ?? ''"
                rows="4"
                auto-resize
                fluid
                :data-test="`setting-${s.name}`"
                @update:model-value="setList(s, $event ?? '')"
            />
            <div v-else-if="kindOf(s) === 'path'" class="path-input">
                <InputText
                    :id="`setting-${s.name}`"
                    :model-value="text(s)"
                    placeholder="/path"
                    fluid
                    :data-test="`setting-${s.name}`"
                    @update:model-value="setText(s, $event)"
                />
                <Button
                    icon="pi pi-folder-open"
                    severity="secondary"
                    outlined
                    :aria-label="`Browse folders for ${s.label}`"
                    :data-test="`setting-${s.name}-browse`"
                    @click="browse('setting', s.name)"
                />
            </div>
            <InputText
                v-else
                :id="`setting-${s.name}`"
                :model-value="text(s)"
                fluid
                :data-test="`setting-${s.name}`"
                @update:model-value="setText(s, $event)"
            />
            <small v-if="kindOf(s) === 'textList'" class="muted">One per line.</small>
        </div>

        <div v-for="p in valueInputs" :key="`input-${p.name}`" class="field">
            <label :for="`input-${p.name}`">{{ p.label }}</label>
            <InputNumber
                v-if="p.type === 'number'"
                :input-id="`input-${p.name}`"
                :model-value="inputNum(p)"
                :input-props="{ 'data-test': `input-${p.name}` }"
                fluid
                @update:model-value="emit('input', p.name, $event ?? undefined)"
            />
            <ToggleSwitch
                v-else-if="p.type === 'bool'"
                :input-id="`input-${p.name}`"
                :model-value="inputs?.[p.name] === true"
                :data-test="`input-${p.name}`"
                @update:model-value="emit('input', p.name, $event)"
            />
            <div v-else-if="p.type === 'path'" class="path-input">
                <InputText
                    :id="`input-${p.name}`"
                    :model-value="inputText(p)"
                    placeholder="/path"
                    fluid
                    :data-test="`input-${p.name}`"
                    @update:model-value="emit('input', p.name, $event || undefined)"
                />
                <Button
                    icon="pi pi-folder-open"
                    severity="secondary"
                    outlined
                    :aria-label="`Browse folders for ${p.label}`"
                    :data-test="`input-${p.name}-browse`"
                    @click="browse('input', p.name)"
                />
            </div>
            <InputText
                v-else
                :id="`input-${p.name}`"
                :model-value="inputText(p)"
                fluid
                :data-test="`input-${p.name}`"
                @update:model-value="emit('input', p.name, $event || undefined)"
            />
            <small class="muted">Or wire a property into it on the canvas.</small>
        </div>

        <FolderPickerDialog
            v-if="pickerMounted"
            v-model:visible="pickerVisible"
            :start="pickerStart"
            @select="pickFolder"
        />
    </form>
</template>

<style scoped>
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
.path-input {
    display: flex;
    gap: 0.5rem;
}
.required {
    margin-left: 0.15rem;
    color: var(--app-danger);
}
</style>
