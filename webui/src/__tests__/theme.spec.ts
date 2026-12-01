import { describe, expect, it } from 'vitest'
import { DEFAULT_THEME, THEMES, primaryPalettes } from '@/theme'

describe('theme', () => {
    it('defaults to the dark blue navy palette, listed first', () => {
        expect(DEFAULT_THEME).toBe('navy')
        expect(THEMES[0].name).toBe('navy')
        expect(THEMES.map((t) => t.name)).toContain('teal')
    })

    it('keeps the navy accent dark enough for white text on the top bar', () => {
        // the light-mode primary is the 500 shade: its luminance stays low
        const hex = primaryPalettes.navy[500].slice(1)
        const [r, g, b] = [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
        const lin = (c: number) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)
        const luminance = 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b)
        expect((1 + 0.05) / (luminance + 0.05)).toBeGreaterThan(7)
    })
})
