<script setup lang="ts">
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'

// A folder field: the typed path and a button asking to browse for it. It only
// shows and reports; the host owns the FolderPickerDialog that browse opens.
// The button's data-test is the input's with `-browse` appended; describedBy is
// the id of a text that describes the input (its aria-describedby).
defineProps<{
    id: string
    modelValue: string
    label: string
    invalid?: boolean
    describedBy?: string
    dataTest: string
}>()
const emit = defineEmits<{
    'update:modelValue': [value: string | undefined]
    blur: [event: FocusEvent]
    browse: []
}>()
</script>

<template>
    <div class="path-input">
        <InputText
            :id="id"
            :model-value="modelValue"
            placeholder="/path"
            :invalid="invalid"
            :aria-describedby="describedBy"
            fluid
            :data-test="dataTest"
            @update:model-value="emit('update:modelValue', $event)"
            @blur="emit('blur', $event)"
        />
        <Button
            icon="pi pi-folder-open"
            severity="secondary"
            outlined
            :aria-label="`Browse folders for ${label}`"
            :data-test="`${dataTest}-browse`"
            @click="emit('browse')"
        />
    </div>
</template>

<style scoped>
.path-input {
    display: flex;
    gap: 0.5rem;
}
</style>
