<script setup lang="ts">
import { ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import Dialog from 'primevue/dialog'
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'
import Message from 'primevue/message'
import { useCreatePipeline } from '@/composables/useApi'
import { apiErrorMessage, apiErrorStatus, fieldErrors } from '@/lib/apiError'

// Asks for a name, creates an empty pipeline and opens its editor. A 422 shows
// the field's message under the input.
const visible = defineModel<boolean>('visible', { required: true })

const router = useRouter()
const createPipeline = useCreatePipeline()

const name = ref('')
const errors = ref<Record<string, string>>({})
const formError = ref('')
const saving = ref(false)

watch(visible, (v) => {
    if (!v) return
    name.value = ''
    errors.value = {}
    formError.value = ''
})

async function save() {
    if (saving.value) return
    errors.value = {}
    formError.value = ''
    saving.value = true
    try {
        const created = await createPipeline.mutateAsync({ name: name.value.trim() })
        visible.value = false
        await router.push({ name: 'pipeline-editor', params: { id: created.id } })
    } catch (err) {
        const fields = fieldErrors(err)
        if (apiErrorStatus(err) === 422 && Object.keys(fields).length) {
            errors.value = fields
        } else {
            formError.value = apiErrorMessage(err)
        }
    } finally {
        saving.value = false
    }
}
</script>

<template>
    <Dialog
        v-model:visible="visible"
        header="New pipeline"
        modal
        :style="{ width: '26rem' }"
        :breakpoints="{ '640px': '100vw' }"
    >
        <form class="pipeline-form" @submit.prevent="save">
            <div class="field">
                <label for="pipeline-name">Name</label>
                <InputText
                    id="pipeline-name"
                    v-model="name"
                    placeholder="e.g. Re-encode movies"
                    :invalid="!!errors.name"
                    data-test="pipeline-name"
                    @input="errors = { ...errors, name: '' }"
                />
                <small v-if="errors.name" class="error" data-test="pipeline-name-error">{{
                    errors.name
                }}</small>
            </div>
            <Message v-if="formError" severity="error" :closable="false">{{ formError }}</Message>
        </form>
        <template #footer>
            <Button label="Cancel" text severity="secondary" @click="visible = false" />
            <Button
                label="Create pipeline"
                icon="pi pi-check"
                :loading="saving"
                data-test="pipeline-create"
                @click="save"
            />
        </template>
    </Dialog>
</template>

<style scoped>
.pipeline-form {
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
    color: var(--p-red-500);
}
</style>
