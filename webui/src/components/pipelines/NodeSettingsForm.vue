<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import InputNumber from 'primevue/inputnumber'
import InputText from 'primevue/inputtext'
import Select from 'primevue/select'
import Textarea from 'primevue/textarea'
import ToggleSwitch from 'primevue/toggleswitch'
import FolderPickerDialog from '@/components/files/FolderPickerDialog.vue'
import PathInput from '@/components/files/PathInput.vue'
import MultiSelectAll from '@/components/forms/MultiSelectAll.vue'
import type { NodePort, NodeSetting, NodeType } from '@/lib/api/types'
import {
    acceptsValue,
    PROPERTY_OPTIONS_SETTING,
    PROPERTY_TYPE_SETTING,
    propertyOptions,
    propertyType,
    showsSetting,
    VALUE_TYPE_LABELS,
    VALUE_TYPES
} from '@/lib/pipelines'

// A node's settings and the values of its unwired value inputs: a form
// generated from its type's schema by kind. A `value` setting (a property's
// default) takes the kind of the property's type; a list property also shows
// its options, and its default is a pick of them. An emptied optional field
// drops the setting (undefined). An optional input has no field: its value is
// the setting of the same name, which is hidden while the input is wired.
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

const isProperty = computed(() => props.nodeType.role === 'property')

const isTypeSetting = (s: NodeSetting) => isProperty.value && s.name === PROPERTY_TYPE_SETTING

const isOptionsSetting = (s: NodeSetting) => isProperty.value && s.name === PROPERTY_OPTIONS_SETTING

const shownSettings = computed(() =>
    props.nodeType.settings.filter((s) =>
        showsSetting(props.nodeType, props.settings, s, props.wired ?? [])
    )
)

const TYPE_OPTIONS = VALUE_TYPES.map((v) => ({ label: VALUE_TYPE_LABELS[v], value: v }))

// Changing a property's type drops a default the new type cannot hold, and
// leaving list drops the options, which no other type uses.
function setType(v: string) {
    emit('update', PROPERTY_TYPE_SETTING, v)
    const def = props.settings.default
    const vt = VALUE_TYPES.find((x) => x === v)
    if (def !== undefined && vt && !acceptsValue(vt, def)) emit('update', 'default', undefined)
    if (v !== 'list' && props.settings[PROPERTY_OPTIONS_SETTING] !== undefined)
        emit('update', PROPERTY_OPTIONS_SETTING, undefined)
}

// The options of a list property, which its default picks from.
const listOptions = computed(() => propertyOptions(props.settings))

// A list default is stored in the order of the options; an emptied one is
// dropped, as a default is optional.
function setListDefault(name: string, picked: string[] | null | undefined) {
    const value = listOptions.value.filter((o) => (picked ?? []).includes(o))
    emit('update', name, value.length ? value : undefined)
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

// A property's options also drop repeats.
function parseSetting(s: NodeSetting, text: string) {
    const items = parseList(text)
    return isOptionsSetting(s) ? [...new Set(items)] : items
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
            if (
                draft === undefined ||
                JSON.stringify(parseSetting(s, draft)) !== JSON.stringify(value)
            ) {
                lists[s.name] = value.join('\n')
            }
        }
    },
    { immediate: true, deep: true }
)

function setList(s: NodeSetting, text: string) {
    lists[s.name] = text
    emit('update', s.name, parseSetting(s, text))
}

// When a textList field blurs (its change event). Only the options use it, so
// retyping an option does not lose its pick; a click on Apply blurs the field
// first, so the default is trimmed before it is applied.
function blurList(s: NodeSetting) {
    if (isOptionsSetting(s)) pruneDefault(parseSetting(s, lists[s.name] ?? ''))
}

// A list property's default keeps only the picks still among its options.
function pruneDefault(options: string[]) {
    const def = props.settings.default
    if (!Array.isArray(def)) return
    const kept = options.filter((o) => def.includes(o))
    if (kept.length === def.length) return
    emit('update', 'default', kept.length ? kept : undefined)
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

// An optional input never has a field: its setting is its value.
const valueInputs = computed(() =>
    props.nodeType.inputs.filter(
        (p) => !p.stream && !p.optional && !(props.wired ?? []).includes(p.name)
    )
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
        <div v-for="s in shownSettings" :key="s.name" class="field">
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
            <MultiSelectAll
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
            <MultiSelectAll
                v-else-if="kindOf(s) === 'list'"
                :input-id="`setting-${s.name}`"
                :model-value="asList(settings[s.name])"
                :options="listOptions"
                placeholder="Choose the default"
                display="chip"
                :data-test="`setting-${s.name}`"
                fluid
                @update:model-value="setListDefault(s.name, $event)"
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
                @change="blurList(s)"
            />
            <PathInput
                v-else-if="kindOf(s) === 'path'"
                :id="`setting-${s.name}`"
                :model-value="text(s)"
                :label="s.label"
                :data-test="`setting-${s.name}`"
                @update:model-value="setText(s, $event)"
                @browse="browse('setting', s.name)"
            />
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
            <PathInput
                v-else-if="p.type === 'path'"
                :id="`input-${p.name}`"
                :model-value="inputText(p)"
                :label="p.label"
                :data-test="`input-${p.name}`"
                @update:model-value="emit('input', p.name, $event || undefined)"
                @browse="browse('input', p.name)"
            />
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
.required {
    margin-left: 0.15rem;
    color: var(--app-danger);
}
</style>
