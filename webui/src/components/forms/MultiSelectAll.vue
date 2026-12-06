<script setup lang="ts">
import { computed, useId } from 'vue'
import Checkbox from 'primevue/checkbox'
import MultiSelect from 'primevue/multiselect'

// A PrimeVue MultiSelect of plain string options whose select-all checkbox is
// labelled "All": PrimeVue has no prop for that label, so its own toggle is
// hidden and the header slot renders a labelled one. "All" picks every option
// in option order, or none when every option is already picked. Other
// attributes (inputId, display, fluid, data-test, ...) go to the MultiSelect.
const props = defineProps<{
    modelValue: string[]
    options: string[]
    placeholder?: string
}>()
const emit = defineEmits<{
    'update:modelValue': [value: string[]]
}>()

const allId = useId()

const allSelected = computed(
    () => props.options.length > 0 && props.options.every((o) => props.modelValue.includes(o))
)

function toggleAll() {
    emit('update:modelValue', allSelected.value ? [] : [...props.options])
}
</script>

<template>
    <MultiSelect
        :model-value="modelValue"
        :options="options"
        :placeholder="placeholder"
        :show-toggle-all="false"
        @update:model-value="emit('update:modelValue', $event ?? [])"
    >
        <template #header>
            <div class="p-multiselect-header" data-test="multiselect-all">
                <Checkbox
                    :input-id="allId"
                    :model-value="allSelected"
                    binary
                    @update:model-value="toggleAll"
                />
                <label :for="allId" class="all-label">All</label>
            </div>
        </template>
    </MultiSelect>
</template>

<style scoped>
.all-label {
    cursor: pointer;
}
</style>
