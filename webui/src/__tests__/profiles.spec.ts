import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import Toast from 'primevue/toast'
import ConfirmDialog from 'primevue/confirmdialog'
import ProfilesView from '@/views/settings/ProfilesView.vue'
import type { Profile } from '@/lib/api/types'
import * as api from '@/lib/api/api'
import { profileSummary, toProfileForm, toProfileInput, type ProfileForm } from '@/lib/profiles'
import { mountWithApp, problem } from './helpers'

vi.mock('@/lib/api/api')

const vaapi: Profile = {
    id: 'p1',
    name: 'H.265 VAAPI',
    videoCodec: 'h265',
    encoder: 'vaapi',
    container: 'mkv',
    qualityMode: 'bitrate_by_height',
    bitrateSmall: 1500000,
    bitrateMedium: 1900000,
    bitrateHigh: 2200000,
    maxHeight: 1080,
    h265Profile: 'auto',
    copySubtitles: true,
    createdAt: '2026-11-30T10:00:00Z',
    updatedAt: '2026-11-30T10:00:00Z'
}

function form(over: Partial<ProfileForm> = {}): ProfileForm {
    return { ...toProfileForm(vaapi), ...over }
}

describe('profile helpers', () => {
    it("toProfileInput drops other modes' numbers", () => {
        const input = toProfileInput(
            form({ qualityMode: 'quality_level', qualityLevel: 22, bitrateKbps: 3000 })
        )
        expect(input.qualityLevel).toBe(22)
        for (const k of ['bitrateSmall', 'bitrateMedium', 'bitrateHigh', 'bitrate']) {
            expect(input).not.toHaveProperty(k)
        }
    })

    it('toProfileInput converts kbps to bps', () => {
        const input = toProfileInput(form())
        expect([input.bitrateSmall, input.bitrateMedium, input.bitrateHigh]).toEqual([
            1500000, 1900000, 2200000
        ])
    })

    it('toProfileInput forces copySubtitles off for mp4', () => {
        expect(toProfileInput(form({ container: 'mp4', copySubtitles: true })).copySubtitles).toBe(
            false
        )
    })

    it('toProfileInput trims the name and omits an empty max height', () => {
        const input = toProfileInput(form({ name: '  Fast  ', maxHeight: null }))
        expect(input.name).toBe('Fast')
        expect(input).not.toHaveProperty('maxHeight')
    })

    it('toProfileForm round-trips a Profile', () => {
        const input = toProfileInput(toProfileForm(vaapi))
        expect(input).toEqual({
            name: 'H.265 VAAPI',
            videoCodec: 'h265',
            encoder: 'vaapi',
            container: 'mkv',
            qualityMode: 'bitrate_by_height',
            bitrateSmall: 1500000,
            bitrateMedium: 1900000,
            bitrateHigh: 2200000,
            maxHeight: 1080,
            h265Profile: 'auto',
            copySubtitles: true
        })
    })

    it('profileSummary describes each mode', () => {
        expect(profileSummary(vaapi)).toBe(
            'H.265 · VAAPI · MKV · 1500 / 1900 / 2200 kbps by height · max 1080p'
        )
        expect(
            profileSummary({
                ...vaapi,
                qualityMode: 'fixed_bitrate',
                bitrate: 2000000,
                maxHeight: undefined
            })
        ).toBe('H.265 · VAAPI · MKV · 2000 kbps')
        expect(
            profileSummary({
                ...vaapi,
                encoder: 'software',
                container: 'mp4',
                qualityMode: 'quality_level',
                qualityLevel: 22,
                maxHeight: undefined
            })
        ).toBe('H.265 · Software (libx265) · MP4 · quality 22')
    })
})

// The view with the toast and confirm hosts the app shell provides.
const Host = defineComponent({
    render: () => [h(ProfilesView), h(Toast), h(ConfirmDialog)]
})

function click(selector: string) {
    const el = document.body.querySelector<HTMLElement>(selector)
    if (!el) throw new Error(`no element ${selector}`)
    el.click()
}

function clickText(text: string) {
    const el = Array.from(
        document.body.querySelectorAll<HTMLElement>('button, [role="radio"]')
    ).find((b) => b.textContent?.trim() === text)
    if (!el) throw new Error(`no button ${text}`)
    el.click()
}

function type(selector: string, value: string) {
    const input = document.body.querySelector<HTMLInputElement>(selector)
    if (!input) throw new Error(`no input ${selector}`)
    input.value = value
    input.dispatchEvent(new Event('input'))
    // InputNumber commits its value on blur
    input.dispatchEvent(new Event('blur'))
}

describe('Settings → Profiles', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        vi.mocked(api.listProfiles).mockResolvedValue([vaapi])
    })

    it('lists the profiles with a summary', async () => {
        const w = await mountWithApp(Host)
        const row = w.find('[data-test="profile-p1"]')
        expect(row.text()).toContain('H.265 VAAPI')
        expect(row.text()).toContain('1500 / 1900 / 2200 kbps by height')
    })

    it('shows only the chosen mode’s fields', async () => {
        const w = await mountWithApp(Host)
        await w.find('[data-test="new-profile"]').trigger('click')
        await flushPromises()
        expect(document.body.querySelector('[data-test="profile-bitrate-small"]')).not.toBeNull()

        clickText('Fixed bitrate')
        await flushPromises()
        expect(document.body.querySelector('[data-test="profile-bitrate-small"]')).toBeNull()
        expect(document.body.querySelector('[data-test="profile-bitrate"]')).not.toBeNull()
    })

    it('disables copying subtitles for MP4', async () => {
        const w = await mountWithApp(Host)
        await w.find('[data-test="new-profile"]').trigger('click')
        await flushPromises()
        clickText('MP4')
        await flushPromises()
        const toggle = document.body.querySelector<HTMLInputElement>(
            '[data-test="profile-subtitles"] input'
        )
        expect(toggle?.disabled).toBe(true)
        expect(toggle?.checked).toBe(false)
    })

    it('keeps subtitle copy after a look at MP4 and back to MKV', async () => {
        vi.mocked(api.updateProfile).mockResolvedValue(vaapi)
        const w = await mountWithApp(Host)
        await w.find('[data-test="edit-profile-p1"]').trigger('click')
        await flushPromises()
        clickText('MP4')
        await flushPromises()
        clickText('MKV')
        await flushPromises()
        click('[data-test="profile-save"]')
        await flushPromises()

        expect(api.updateProfile).toHaveBeenCalledWith(
            'p1',
            expect.objectContaining({ container: 'mkv', copySubtitles: true })
        )
    })

    it('shows the server’s field error under the name', async () => {
        vi.mocked(api.updateProfile).mockRejectedValue(
            problem(422, {
                detail: 'invalid profile',
                errors: [{ pointer: '/name', detail: 'a profile with this name already exists' }]
            })
        )
        const w = await mountWithApp(Host)
        await w.find('[data-test="edit-profile-p1"]').trigger('click')
        await flushPromises()
        type('[data-test="profile-name"]', 'H.265 NVENC')
        await flushPromises()
        click('[data-test="profile-save"]')
        await flushPromises()

        expect(api.updateProfile).toHaveBeenCalledWith(
            'p1',
            expect.objectContaining({ name: 'H.265 NVENC', bitrateSmall: 1500000 })
        )
        expect(
            document.body.querySelector('[data-test="profile-name-error"]')?.textContent
        ).toContain('a profile with this name already exists')
    })

    it('creates a profile and refetches the list', async () => {
        vi.mocked(api.createProfile).mockResolvedValue({ ...vaapi, id: 'p2', name: 'New' })
        const w = await mountWithApp(Host)
        await w.find('[data-test="new-profile"]').trigger('click')
        await flushPromises()
        type('[data-test="profile-name"]', 'New')
        clickText('Quality level')
        await flushPromises()
        type('[data-test="profile-quality-level"] input', '22')
        await flushPromises()
        click('[data-test="profile-save"]')
        await flushPromises()

        expect(api.createProfile).toHaveBeenCalledWith(
            expect.objectContaining({ name: 'New', qualityMode: 'quality_level', qualityLevel: 22 })
        )
        expect(api.listProfiles).toHaveBeenCalledTimes(2)
    })

    it('deletes a profile after confirming', async () => {
        vi.mocked(api.deleteProfile).mockResolvedValue()
        const w = await mountWithApp(Host)
        await w.find('[data-test="delete-profile-p1"]').trigger('click')
        await flushPromises()
        clickText('Delete')
        await flushPromises()
        expect(api.deleteProfile).toHaveBeenCalledWith('p1')
    })
})
