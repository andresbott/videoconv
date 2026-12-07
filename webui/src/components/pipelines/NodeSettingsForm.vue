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
    formFields,
    type FormField,
    PROPERTY_OPTIONS_SETTING,
    PROPERTY_TYPE_SETTING,
    propertyOptions,
    propertyType,
    selectOptions,
    showsSetting,
    VALUE_TYPE_LABELS,
    VALUE_TYPES
} from '@/lib/pipelines'

// A node's settings and the values of its unwired value inputs: a form
// generated from its type's schema by kind, its fields in the order of the
// node's sockets (formFields). A `value` setting (a property's
// default) takes the kind of the property's type; a list property also shows
// its options, and its default is a pick of them. A select shows its options by
// their labels and stores the option; a setting's help shows under its field. An emptied optional field
// drops the setting (undefined). An optional input has no field: its value is
// the setting of the same name, which is hidden while the input is wired. An
// inactive setting (its showWhen unmet) is hidden; the form fills no defaults,
// so a cleared field stays empty (the host dialog fills them when one shows).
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

// The fields shown, in the order of the node's sockets (formFields): a setting
// unless showsSetting hides it, a value input unless it is wired. An optional
// input is its setting, so it never has a field of its own.
const fields = computed(() => {
    const wired = props.wired ?? []
    return formFields(props.nodeType).filter((f) =>
        f.kind === 'setting'
            ? showsSetting(props.nodeType, props.settings, f.setting, wired)
            : !wired.includes(f.port.name)
    )
})

function fieldKey(f: FormField) {
    return f.kind === 'setting' ? f.setting.name : `input-${f.port.name}`
}

// The id of a setting's help line; undefined when it has none.
function helpId(s: NodeSetting) {
    return s.help ? `setting-${s.name}-help` : undefined
}

// A pass-through that puts aria-describedby, pointing at the help line, on the
// part of a PrimeVue field that takes the focus (a Select's label, a
// ToggleSwitch's input, a MultiSelect's hidden input).
function describedPart(s: NodeSetting, part: 'label' | 'input' | 'hiddenInput') {
    return { [part]: { 'aria-describedby': helpId(s) } }
}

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
        <template v-for="f in fields" :key="fieldKey(f)">
            <div v-if="f.kind === 'setting'" class="field">
                <label :for="`setting-${f.setting.name}`">
                    {{ f.setting.label
                    }}<span v-if="f.setting.required" class="required" aria-hidden="true">*</span>
                </label>
                <Select
                    v-if="isTypeSetting(f.setting)"
                    :input-id="`setting-${f.setting.name}`"
                    :model-value="valueType"
                    :options="TYPE_OPTIONS"
                    option-label="label"
                    option-value="value"
                    :pt="describedPart(f.setting, 'label')"
                    :data-test="`setting-${f.setting.name}`"
                    fluid
                    @update:model-value="setType($event)"
                />
                <InputNumber
                    v-else-if="kindOf(f.setting) === 'number'"
                    :input-id="`setting-${f.setting.name}`"
                    :model-value="num(f.setting)"
                    :max-fraction-digits="f.setting.integer ? 0 : undefined"
                    :use-grouping="false"
                    :pt="{
                        pcInputText: {
                            root: {
                                'data-test': `setting-${f.setting.name}`,
                                'aria-describedby': helpId(f.setting)
                            }
                        }
                    }"
                    fluid
                    @update:model-value="emit('update', f.setting.name, $event ?? undefined)"
                />
                <Select
                    v-else-if="kindOf(f.setting) === 'bool' && !f.setting.required"
                    :input-id="`setting-${f.setting.name}`"
                    :model-value="triState(f.setting)"
                    :options="TRI_STATE"
                    option-label="label"
                    option-value="value"
                    :pt="describedPart(f.setting, 'label')"
                    :data-test="`setting-${f.setting.name}`"
                    fluid
                    @update:model-value="emit('update', f.setting.name, fromTriState($event))"
                />
                <ToggleSwitch
                    v-else-if="kindOf(f.setting) === 'bool'"
                    :input-id="`setting-${f.setting.name}`"
                    :model-value="settings[f.setting.name] === true"
                    :pt="describedPart(f.setting, 'input')"
                    :data-test="`setting-${f.setting.name}`"
                    @update:model-value="emit('update', f.setting.name, $event)"
                />
                <Select
                    v-else-if="kindOf(f.setting) === 'select'"
                    :input-id="`setting-${f.setting.name}`"
                    :model-value="settings[f.setting.name]"
                    :options="selectOptions(f.setting)"
                    option-label="label"
                    option-value="value"
                    :pt="describedPart(f.setting, 'label')"
                    :data-test="`setting-${f.setting.name}`"
                    fluid
                    @update:model-value="emit('update', f.setting.name, $event)"
                />
                <MultiSelectAll
                    v-else-if="kindOf(f.setting) === 'multiSelect'"
                    :input-id="`setting-${f.setting.name}`"
                    :model-value="asList(settings[f.setting.name])"
                    :options="f.setting.options ?? []"
                    :placeholder="`Choose ${f.setting.label.toLowerCase()}`"
                    display="chip"
                    :pt="describedPart(f.setting, 'hiddenInput')"
                    :data-test="`setting-${f.setting.name}`"
                    fluid
                    @update:model-value="setPicked(f.setting, $event)"
                />
                <MultiSelectAll
                    v-else-if="kindOf(f.setting) === 'list'"
                    :input-id="`setting-${f.setting.name}`"
                    :model-value="asList(settings[f.setting.name])"
                    :options="listOptions"
                    placeholder="Choose the default"
                    display="chip"
                    :pt="describedPart(f.setting, 'hiddenInput')"
                    :data-test="`setting-${f.setting.name}`"
                    fluid
                    @update:model-value="setListDefault(f.setting.name, $event)"
                />
                <Textarea
                    v-else-if="kindOf(f.setting) === 'textList'"
                    :id="`setting-${f.setting.name}`"
                    :model-value="lists[f.setting.name] ?? ''"
                    rows="4"
                    auto-resize
                    fluid
                    :aria-describedby="helpId(f.setting)"
                    :data-test="`setting-${f.setting.name}`"
                    @update:model-value="setList(f.setting, $event ?? '')"
                    @change="blurList(f.setting)"
                />
                <PathInput
                    v-else-if="kindOf(f.setting) === 'path'"
                    :id="`setting-${f.setting.name}`"
                    :model-value="text(f.setting)"
                    :label="f.setting.label"
                    :described-by="helpId(f.setting)"
                    :data-test="`setting-${f.setting.name}`"
                    @update:model-value="setText(f.setting, $event)"
                    @browse="browse('setting', f.setting.name)"
                />
                <InputText
                    v-else
                    :id="`setting-${f.setting.name}`"
                    :model-value="text(f.setting)"
                    fluid
                    :aria-describedby="helpId(f.setting)"
                    :data-test="`setting-${f.setting.name}`"
                    @update:model-value="setText(f.setting, $event)"
                />
                <small v-if="kindOf(f.setting) === 'textList'" class="muted">One per line.</small>
                <small
                    v-if="f.setting.help"
                    :id="helpId(f.setting)"
                    class="muted"
                    :data-test="`help-${f.setting.name}`"
                    >{{ f.setting.help }}</small
                >
            </div>

            <div v-else class="field">
                <label :for="`input-${f.port.name}`">{{ f.port.label }}</label>
                <InputNumber
                    v-if="f.port.type === 'number'"
                    :input-id="`input-${f.port.name}`"
                    :model-value="inputNum(f.port)"
                    :use-grouping="false"
                    :pt="{ pcInputText: { root: { 'data-test': `input-${f.port.name}` } } }"
                    fluid
                    @update:model-value="emit('input', f.port.name, $event ?? undefined)"
                />
                <ToggleSwitch
                    v-else-if="f.port.type === 'bool'"
                    :input-id="`input-${f.port.name}`"
                    :model-value="inputs?.[f.port.name] === true"
                    :data-test="`input-${f.port.name}`"
                    @update:model-value="emit('input', f.port.name, $event)"
                />
                <PathInput
                    v-else-if="f.port.type === 'path'"
                    :id="`input-${f.port.name}`"
                    :model-value="inputText(f.port)"
                    :label="f.port.label"
                    :data-test="`input-${f.port.name}`"
                    @update:model-value="emit('input', f.port.name, $event || undefined)"
                    @browse="browse('input', f.port.name)"
                />
                <InputText
                    v-else
                    :id="`input-${f.port.name}`"
                    :model-value="inputText(f.port)"
                    fluid
                    :data-test="`input-${f.port.name}`"
                    @update:model-value="emit('input', f.port.name, $event || undefined)"
                />
                <small class="muted">Or wire a property into it on the canvas.</small>
            </div>
        </template>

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
