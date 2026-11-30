<script setup lang="ts">
import { computed, ref } from 'vue'
import Button from 'primevue/button'
import Message from 'primevue/message'
import { useConfirm } from 'primevue/useconfirm'
import { useToast } from 'primevue/usetoast'
import ProfileDialog from '@/components/profiles/ProfileDialog.vue'
import { useDeleteProfile, useProfiles } from '@/composables/useApi'
import { apiErrorMessage } from '@/lib/apiError'
import type { Profile } from '@/lib/api/types'
import { profileSummary } from '@/lib/profiles'

// The conversion profiles: a card listing each one with its summary; New and
// Edit open ProfileDialog, Delete asks first.
const confirm = useConfirm()
const toast = useToast()

const query = useProfiles()
const deleteProfile = useDeleteProfile()

const profiles = computed(() => query.data.value ?? [])
const loadError = computed(() => (query.isError.value ? apiErrorMessage(query.error.value) : ''))

const dialogVisible = ref(false)
const editing = ref<Profile | null>(null)

function openNew() {
    editing.value = null
    dialogVisible.value = true
}

function openEdit(p: Profile) {
    editing.value = p
    dialogVisible.value = true
}

function askDelete(p: Profile) {
    confirm.require({
        header: 'Delete profile',
        message: `Delete the profile "${p.name}"?`,
        icon: 'pi pi-exclamation-triangle',
        rejectProps: { label: 'Cancel', severity: 'secondary', text: true },
        acceptProps: { label: 'Delete', severity: 'danger' },
        accept: async () => {
            try {
                await deleteProfile.mutateAsync(p.id)
            } catch (err) {
                toast.add({
                    severity: 'error',
                    summary: `${p.name} could not be deleted`,
                    detail: apiErrorMessage(err),
                    life: 5000
                })
            }
        }
    })
}
</script>

<template>
    <section>
        <div class="profiles-head">
            <h2 class="set-section-title">Conversion profiles</h2>
            <Button
                label="New profile"
                icon="pi pi-plus"
                size="small"
                data-test="new-profile"
                @click="openNew"
            />
        </div>
        <Message v-if="loadError" severity="error" :closable="false">{{ loadError }}</Message>
        <div v-else class="set-card">
            <p v-if="!query.isLoading.value && !profiles.length" class="muted empty">
                No profiles yet.
            </p>
            <div
                v-for="p in profiles"
                :key="p.id"
                class="set-row profile-row"
                :data-test="`profile-${p.id}`"
            >
                <div class="profile-info">
                    <span class="profile-name">{{ p.name }}</span>
                    <span class="muted">{{ profileSummary(p) }}</span>
                </div>
                <div class="profile-actions">
                    <Button
                        icon="pi pi-pencil"
                        text
                        rounded
                        size="small"
                        aria-label="Edit profile"
                        :data-test="`edit-profile-${p.id}`"
                        @click="openEdit(p)"
                    />
                    <Button
                        icon="pi pi-trash"
                        text
                        rounded
                        size="small"
                        severity="danger"
                        aria-label="Delete profile"
                        :data-test="`delete-profile-${p.id}`"
                        @click="askDelete(p)"
                    />
                </div>
            </div>
        </div>
        <ProfileDialog v-model:visible="dialogVisible" :profile="editing" />
    </section>
</template>

<style scoped>
.profiles-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 1rem;
}
.profiles-head .set-section-title {
    flex: 1;
}
.profile-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    padding: 0.75rem 0;
}
.profile-row + .profile-row {
    border-top: 1px solid var(--app-border);
}
.profile-info {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    min-width: 0;
}
.profile-name {
    font-weight: 600;
}
.profile-actions {
    display: flex;
    gap: 0.25rem;
}
.muted {
    color: var(--p-text-muted-color);
}
.empty {
    padding: 0.75rem 0;
}
</style>
