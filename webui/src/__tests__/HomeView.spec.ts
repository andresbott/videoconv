import { describe, expect, it } from 'vitest'
import HomeView from '@/views/HomeView.vue'
import { mountWithApp } from './helpers'

describe('HomeView', () => {
    it('is the placeholder until the conversions arrive', async () => {
        const w = await mountWithApp(HomeView)
        expect(w.find('[data-test="home"]').exists()).toBe(true)
        expect(w.find('h1').text()).toBe('Videoconv')
        expect(w.text()).toContain('Video conversion coming soon.')
    })
})
