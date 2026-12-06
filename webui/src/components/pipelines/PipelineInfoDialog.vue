<script setup lang="ts">
import { ref, watch } from 'vue'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import InputText from 'primevue/inputtext'

// Edits the editor's pipeline name and description in a dialog, opened by
// the name button in the top bar. The form works on a copy; Apply hands it
// back (into the editor's draft, which only Save sends), Cancel (or closing)
// drops it. errors are the fields the last Save refused: each opening shows
// them under their inputs, a message until the user edits its field.
const props = defineProps<{
    name: string
    description: string
    errors: { name?: string; description?: string }
}>()
const emit = defineEmits<{ apply: [name: string, description: string] }>()
const visible = defineModel<boolean>('visible', { required: true })

const name = ref('')
const description = ref('')
const errors = ref<{ name?: string; description?: string }>({})

// Each opening starts from the draft as it is now.
watch(
    visible,
    (open) => {
        if (!open) return
        name.value = props.name
        description.value = props.description
        errors.value = { ...props.errors }
    },
    { immediate: true }
)

function clearError(field: 'name' | 'description') {
    if (errors.value[field]) errors.value = { ...errors.value, [field]: undefined }
}

function apply() {
    emit('apply', name.value, description.value)
    visible.value = false
}
</script>

<template>
    <Dialog
        v-model:visible="visible"
        header="Name and description"
        modal
        :style="{ width: '28rem' }"
        :breakpoints="{ '640px': '100vw' }"
        data-test="pipeline-info-dialog"
    >
        <!-- Apply is the form's submit button, so Enter in a field applies too. -->
        <form id="pipeline-info-form" class="info-form" @submit.prevent="apply">
            <div class="field">
                <label for="pipeline-info-name">Name</label>
                <InputText
                    id="pipeline-info-name"
                    v-model="name"
                    :invalid="!!errors.name"
                    :aria-describedby="errors.name ? 'pipeline-info-name-error' : undefined"
                    fluid
                    data-test="pipeline-name"
                    @input="clearError('name')"
                />
                <small
                    v-if="errors.name"
                    id="pipeline-info-name-error"
                    class="error"
                    data-test="pipeline-name-error"
                    >{{ errors.name }}</small
                >
            </div>
            <div class="field">
                <label for="pipeline-info-description">Description</label>
                <InputText
                    id="pipeline-info-description"
                    v-model="description"
                    :invalid="!!errors.description"
                    :aria-describedby="
                        errors.description ? 'pipeline-info-description-error' : undefined
                    "
                    fluid
                    data-test="pipeline-description"
                    @input="clearError('description')"
                />
                <small
                    v-if="errors.description"
                    id="pipeline-info-description-error"
                    class="error"
                    data-test="pipeline-description-error"
                    >{{ errors.description }}</small
                >
            </div>
        </form>
        <template #footer>
            <Button
                label="Cancel"
                severity="secondary"
                text
                data-test="pipeline-info-cancel"
                @click="visible = false"
            />
            <Button
                type="submit"
                form="pipeline-info-form"
                label="Apply"
                icon="pi pi-check"
                data-test="pipeline-info-apply"
            />
        </template>
    </Dialog>
</template>

<style scoped>
.info-form {
    display: flex;
    flex-direction: column;
    gap: 1rem;
    padding: 0.5rem 0;
}
.field {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
}
.field label {
    font-weight: 600;
}
.error {
    color: var(--app-danger);
}
</style>
