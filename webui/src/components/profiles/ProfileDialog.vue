<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Dialog from 'primevue/dialog'
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'
import InputNumber from 'primevue/inputnumber'
import SelectButton from 'primevue/selectbutton'
import ToggleSwitch from 'primevue/toggleswitch'
import Message from 'primevue/message'
import type { Profile } from '@/lib/api/types'
import { useCreateProfile, useUpdateProfile } from '@/composables/useApi'
import { apiErrorMessage, apiErrorStatus, fieldErrors } from '@/lib/apiError'
import {
    CONTAINER_LABELS,
    ENCODER_LABELS,
    H265_PROFILE_LABELS,
    MODE_LABELS,
    toProfileForm,
    toProfileInput,
    type ProfileForm
} from '@/lib/profiles'

// Creates a profile, or edits the one given. The form shows only the chosen
// quality mode's numbers; a 422 shows each field's message under its input.
const props = defineProps<{
    profile: Profile | null
}>()

const visible = defineModel<boolean>('visible', { required: true })

const createProfile = useCreateProfile()
const updateProfile = useUpdateProfile()

const form = ref<ProfileForm>(toProfileForm())
const errors = ref<Record<string, string>>({})
const formError = ref('')
const saving = ref(false)

watch(visible, (v) => {
    if (!v) return
    form.value = toProfileForm(props.profile ?? undefined)
    errors.value = {}
    formError.value = ''
})

// MP4 cannot hold most subtitle formats: the toggle shows off and is disabled,
// but the form keeps its value, so a look at MP4 and back loses nothing;
// toProfileInput sends false for MP4.
const isMp4 = computed(() => form.value.container === 'mp4')
const subtitles = computed({
    get: () => !isMp4.value && form.value.copySubtitles,
    set: (v: boolean) => {
        if (!isMp4.value) form.value.copySubtitles = v
    }
})

const options = <K extends string>(labels: Record<K, string>) =>
    (Object.keys(labels) as K[]).map((value) => ({ value, label: labels[value] }))
const encoderOptions = options(ENCODER_LABELS)
const containerOptions = options(CONTAINER_LABELS)
const modeOptions = options(MODE_LABELS)
const h265Options = options(H265_PROFILE_LABELS)

const title = computed(() => (props.profile ? `Edit ${props.profile.name}` : 'New profile'))

function clearError(field: string) {
    if (errors.value[field]) errors.value = { ...errors.value, [field]: '' }
}

async function save() {
    errors.value = {}
    formError.value = ''
    saving.value = true
    try {
        const input = toProfileInput(form.value)
        if (props.profile) {
            await updateProfile.mutateAsync({ id: props.profile.id, input })
        } else {
            await createProfile.mutateAsync(input)
        }
        visible.value = false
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
        :header="title"
        modal
        :style="{ width: '38rem' }"
        :breakpoints="{ '640px': '100vw' }"
    >
        <form class="profile-form" @submit.prevent="save">
            <div class="field">
                <label for="profile-name">Name</label>
                <InputText
                    id="profile-name"
                    v-model="form.name"
                    placeholder="e.g. H.265 VAAPI 1080p"
                    :invalid="!!errors.name"
                    data-test="profile-name"
                    @input="clearError('name')"
                />
                <small v-if="errors.name" class="error" data-test="profile-name-error">{{
                    errors.name
                }}</small>
            </div>

            <div class="field">
                <span class="label">Encoder</span>
                <SelectButton
                    v-model="form.encoder"
                    :options="encoderOptions"
                    option-label="label"
                    option-value="value"
                    :allow-empty="false"
                    data-test="profile-encoder"
                />
                <small class="muted">Video codec: H.265.</small>
            </div>

            <div class="field">
                <span class="label">Container</span>
                <SelectButton
                    v-model="form.container"
                    :options="containerOptions"
                    option-label="label"
                    option-value="value"
                    :allow-empty="false"
                    data-test="profile-container"
                />
            </div>

            <div class="field">
                <span class="label">Quality</span>
                <SelectButton
                    v-model="form.qualityMode"
                    :options="modeOptions"
                    option-label="label"
                    option-value="value"
                    :allow-empty="false"
                    data-test="profile-mode"
                />
            </div>

            <div v-if="form.qualityMode === 'bitrate_by_height'" class="tiers">
                <div class="field" data-test="profile-bitrate-small">
                    <label for="profile-bitrate-small">Below 720p (kbps)</label>
                    <InputNumber
                        v-model="form.bitrateSmallKbps"
                        input-id="profile-bitrate-small"
                        :min="1"
                        :max="1000000"
                        :use-grouping="false"
                        :invalid="!!errors.bitrateSmall"
                        @input="clearError('bitrateSmall')"
                    />
                    <small v-if="errors.bitrateSmall" class="error">{{
                        errors.bitrateSmall
                    }}</small>
                </div>
                <div class="field" data-test="profile-bitrate-medium">
                    <label for="profile-bitrate-medium">720p–1079p (kbps)</label>
                    <InputNumber
                        v-model="form.bitrateMediumKbps"
                        input-id="profile-bitrate-medium"
                        :min="1"
                        :max="1000000"
                        :use-grouping="false"
                        :invalid="!!errors.bitrateMedium"
                        @input="clearError('bitrateMedium')"
                    />
                    <small v-if="errors.bitrateMedium" class="error">{{
                        errors.bitrateMedium
                    }}</small>
                </div>
                <div class="field" data-test="profile-bitrate-high">
                    <label for="profile-bitrate-high">1080p and up (kbps)</label>
                    <InputNumber
                        v-model="form.bitrateHighKbps"
                        input-id="profile-bitrate-high"
                        :min="1"
                        :max="1000000"
                        :use-grouping="false"
                        :invalid="!!errors.bitrateHigh"
                        @input="clearError('bitrateHigh')"
                    />
                    <small v-if="errors.bitrateHigh" class="error">{{ errors.bitrateHigh }}</small>
                </div>
                <small class="muted tiers-help">
                    A source already below its bitrate is copied, not re-encoded.
                </small>
            </div>

            <div
                v-else-if="form.qualityMode === 'fixed_bitrate'"
                class="field"
                data-test="profile-bitrate"
            >
                <label for="profile-bitrate">Bitrate (kbps)</label>
                <InputNumber
                    v-model="form.bitrateKbps"
                    input-id="profile-bitrate"
                    :min="1"
                    :max="1000000"
                    :use-grouping="false"
                    :invalid="!!errors.bitrate"
                    @input="clearError('bitrate')"
                />
                <small v-if="errors.bitrate" class="error">{{ errors.bitrate }}</small>
                <small v-else class="muted">
                    A source already below it is copied, not re-encoded.
                </small>
            </div>

            <div v-else class="field" data-test="profile-quality-level">
                <label for="profile-quality-level">Quality level (CRF/QP, 0–51)</label>
                <InputNumber
                    v-model="form.qualityLevel"
                    input-id="profile-quality-level"
                    :min="0"
                    :max="51"
                    :use-grouping="false"
                    :invalid="!!errors.qualityLevel"
                    @input="clearError('qualityLevel')"
                />
                <small v-if="errors.qualityLevel" class="error">{{ errors.qualityLevel }}</small>
                <small v-else class="muted">Lower is better quality and bigger files.</small>
            </div>

            <div class="field" data-test="profile-max-height">
                <label for="profile-max-height">Max height (px)</label>
                <InputNumber
                    v-model="form.maxHeight"
                    input-id="profile-max-height"
                    :min="144"
                    :max="4320"
                    :use-grouping="false"
                    placeholder="keep the source size"
                    :invalid="!!errors.maxHeight"
                    @input="clearError('maxHeight')"
                />
                <small v-if="errors.maxHeight" class="error">{{ errors.maxHeight }}</small>
                <small v-else class="muted"
                    >Taller sources are downscaled; empty keeps the size.</small
                >
            </div>

            <div class="field">
                <span class="label">H.265 profile</span>
                <SelectButton
                    v-model="form.h265Profile"
                    :options="h265Options"
                    option-label="label"
                    option-value="value"
                    :allow-empty="false"
                    data-test="profile-h265"
                />
            </div>

            <div class="field-inline" data-test="profile-subtitles">
                <ToggleSwitch
                    v-model="subtitles"
                    input-id="profile-subtitles"
                    :disabled="isMp4"
                />
                <label for="profile-subtitles">Copy subtitles</label>
                <small v-if="form.container === 'mp4'" class="muted">
                    MP4 cannot hold most subtitle formats.
                </small>
            </div>
            <small v-if="errors.copySubtitles" class="error">{{ errors.copySubtitles }}</small>

            <Message v-if="formError" severity="error" :closable="false">{{ formError }}</Message>
        </form>
        <template #footer>
            <Button label="Cancel" text severity="secondary" @click="visible = false" />
            <Button
                :label="profile ? 'Save changes' : 'Create profile'"
                icon="pi pi-check"
                :loading="saving"
                data-test="profile-save"
                @click="save"
            />
        </template>
    </Dialog>
</template>

<style scoped>
.profile-form {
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
.field .label,
.field label {
    font-weight: 600;
}
.field-inline {
    display: flex;
    align-items: center;
    gap: 0.5rem;
}
.tiers {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 0.75rem;
}
.tiers-help {
    grid-column: 1 / -1;
}
.muted {
    color: var(--p-text-muted-color);
}
.error {
    color: var(--p-red-500);
}
</style>
