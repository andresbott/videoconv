import { describe, expect, it } from 'vitest'
import editor from '@/views/PipelineEditorView.vue?raw'
import node from '@/components/pipelines/PipelineNode.vue?raw'

// The colour of each type's rule, as `.<prefix><type> … { <prop>: <colour>; }`.
function coloursOf(src: string, prefix: string, prop: string): Record<string, string> {
    const re = new RegExp(`\\.${prefix}([a-z]+)[^{]*\\{\\s*${prop}:\\s*([^;]+);`, 'g')
    const out: Record<string, string> = {}
    for (const m of src.matchAll(re)) out[m[1]!] = m[2]!.trim()
    return out
}

describe('wire colours', () => {
    it('colours each wire like its socket', () => {
        const sockets = coloursOf(node, 'port-', 'background')
        const wires = coloursOf(editor, 'edge-', 'stroke')
        delete wires.problem
        expect(Object.keys(sockets)).toContain('list')
        expect(wires).toEqual(sockets)
    })
})
