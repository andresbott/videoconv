import { describe, expect, it } from 'vitest'
import html from '../../index.html?raw'

describe('index.html', () => {
    it('titles the page Videoconv', () => {
        expect(html).toMatch(/<title>Videoconv<\/title>/)
    })
})
