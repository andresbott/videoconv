import { describe, expect, it } from 'vitest'
import editor from '@/views/PipelineEditorView.vue?raw'

// jsdom lays nothing out, so the editor header's narrow rule is read from the
// view's styles: it follows the header's own width (a container), which the
// top bar sets, not the window's.
const style = editor.slice(editor.indexOf('<style'))

function block(selector: string) {
    const m = style.match(new RegExp(`(^|\\n)${selector.replace('.', '\\.')}\\s*\\{([^}]*)\\}`))
    if (!m) throw new Error(`no rule ${selector}`)
    return m[2]!
}

describe('editor header style', () => {
    it('makes the header a size container and lays out the row inside it', () => {
        expect(block('.editor-header')).toMatch(/container:\s*editor-header\s*\/\s*inline-size;/)
        expect(block('.editor-header-row')).toMatch(/display:\s*flex;/)
        expect(block('.editor-header-row')).toMatch(/gap:\s*0\.5rem;/)
    })

    it('shows icons only when the header itself is narrow, not the window', () => {
        expect(style).not.toMatch(/@media[^{]*768px/)
        const narrow = style.slice(style.indexOf('@container editor-header (max-width: 720px)'))
        expect(narrow.length).toBeLessThan(style.length)
        expect(narrow).toMatch(/\.editor-header-row,\s*\.head-status\s*\{\s*gap:\s*0\.25rem;/)
        expect(narrow).toContain('.head-status :deep(.p-button-label)')
        expect(narrow).toContain('.head-status :deep(.p-tag-label)')
    })
})
