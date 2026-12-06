import { describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import App from '@/App.vue'
import appSource from '@/App.vue?raw'
import * as api from '@/lib/api/api'
import { APP_HEADER_CONTEXT_ID } from '@/lib/appHeader'
import { mountWithApp } from './helpers'

vi.mock('@/lib/api/api')

describe('App', () => {
    it('has a top bar with the brand and no sidebar', async () => {
        const w = await mountWithApp(App)
        expect(w.find('.topbar-title').text()).toBe('Videoconv')
        expect(w.find('aside.sidebar').exists()).toBe(false)
        expect(w.find('[data-test="sidebar-toggle"]').exists()).toBe(false)
        expect(w.find('[data-test="profile"]').exists()).toBe(false)
    })

    it('opens the settings from the top-right button', async () => {
        const w = await mountWithApp(App)
        const btn = w.find('.topbar-actions [data-test="open-settings"]')
        expect(btn.exists()).toBe(true)
        expect(btn.classes()).not.toContain('active')

        await btn.trigger('click')
        await flushPromises()

        expect(w.vm.$route.name).toBe('settings-appearance')
        expect(w.find('[data-test="open-settings"]').classes()).toContain('active')
    })

    it('takes the brand back home', async () => {
        const w = await mountWithApp(App)
        await w.vm.$router.push('/settings/jobs')
        await flushPromises()
        await w.find('.topbar-brand-link').trigger('click')
        await flushPromises()
        expect(w.vm.$route.name).toBe('home')
    })

    it('shows the views even when the server is unreachable', async () => {
        vi.mocked(api.getInfo).mockRejectedValue(new Error('down'))
        const w = await mountWithApp(App)
        expect(w.find('.main-content').exists()).toBe(true)
    })

    it('gives a fullWidth route the whole area under the bar, but not the whole bar', async () => {
        const w = await mountWithApp(App)
        expect(w.find('.main-content').classes()).not.toContain('full-width')
        expect(w.find('header.topbar').classes()).not.toContain('full-width')
        await w.vm.$router.push('/pipelines/a1/edit')
        await flushPromises()
        expect(w.find('.main-content').classes()).toContain('full-width')
        // On the bar too, only so a narrow screen hides the brand's text: the
        // bar keeps the shared column (see the style test below).
        expect(w.find('header.topbar').classes()).toContain('full-width')

        await w.vm.$router.push('/settings/jobs')
        await flushPromises()
        expect(w.find('.main-content').classes()).not.toContain('full-width')
        expect(w.find('header.topbar').classes()).not.toContain('full-width')
    })

    it('keeps a fullWidth route’s bar in the shared column, with the same padding and gutter', () => {
        // Innermost rules only: a @media block's own brace is never matched.
        const style = appSource.slice(appSource.indexOf('<style'))
        const rules = [...style.matchAll(/([^{}]+)\{([^{}]*)\}/g)].map((m) => ({
            selector: m[1]!.replace(/\/\*[\s\S]*?\*\//g, '').trim(),
            body: m[2]!
        }))
        const barRules = rules.filter((r) => r.selector.includes('.topbar.full-width'))
        expect(barRules.map((r) => r.selector)).toEqual(['.topbar.full-width .topbar-title'])
        for (const r of barRules) expect(r.body).not.toMatch(/max-width|padding|overflow/)
        // The narrow screen's side padding covers every bar, the editor's too.
        expect(rules.some((r) => r.selector.includes('.topbar:not(.full-width)'))).toBe(false)
        expect(
            rules.some(
                (r) => /(^|,)\s*\.topbar\s*(,|$)/.test(r.selector) && /padding-left/.test(r.body)
            )
        ).toBe(true)
    })

    it('has an empty context region in the bar, between the brand and the actions', async () => {
        const w = await mountWithApp(App)
        const inner = w.find('.topbar-inner').element
        const region = inner.querySelector(`#${APP_HEADER_CONTEXT_ID}`)
        expect(region).not.toBeNull()
        const [brand, context, actions] = Array.from(inner.children)
        expect(brand!.classList).toContain('topbar-brand-link')
        expect(context).toBe(region)
        expect(actions!.classList).toContain('topbar-actions')
        expect(region!.childElementCount).toBe(0)

        await w.vm.$router.push('/settings/jobs')
        await flushPromises()
        expect(w.find(`#${APP_HEADER_CONTEXT_ID}`).element.childElementCount).toBe(0)
    })
})
