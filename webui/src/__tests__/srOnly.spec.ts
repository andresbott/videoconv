import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import editor from '@/views/PipelineEditorView.vue?raw'
import pipelines from '@/views/PipelinesView.vue?raw'

// The visually-hidden helper is one global utility, .sr-only in main.css;
// views use the class and define no copy of their own. Vitest does not
// process CSS (a ?raw import of it is empty), so main.css is read from disk;
// not through new URL, which is jsdom's here.
const here = dirname(fileURLToPath(import.meta.url))
const mainCss = readFileSync(resolve(here, '../assets/main.css'), 'utf8')

function styleOf(src: string) {
    return src.slice(src.indexOf('<style'))
}

describe('sr-only utility', () => {
    it('is defined once, in main.css, with clip-path', () => {
        const m = mainCss.match(/(^|\n)\.sr-only\s*\{([^}]*)\}/)
        expect(m).not.toBeNull()
        const body = m![2]!
        expect(body).toMatch(/position:\s*absolute;/)
        expect(body).toMatch(/width:\s*1px;/)
        expect(body).toMatch(/height:\s*1px;/)
        expect(body).toMatch(/overflow:\s*hidden;/)
        expect(body).toMatch(/clip-path:\s*inset\(50%\);/)
        expect(body).toMatch(/white-space:\s*nowrap;/)
    })

    it('is used, not redefined, by the views', () => {
        for (const src of [editor, pipelines]) {
            expect(src).toMatch(/class="sr-only"/)
            expect(styleOf(src)).not.toMatch(/\.(sr-only|visually-hidden)\s*\{/)
        }
    })
})
