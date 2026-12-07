import { defineComponent, h } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PipelineNode from '@/components/pipelines/PipelineNode.vue'
import { nodeTypes } from './pipelineFixtures'

// A Handle needs a Vue Flow store; its classes fall through to the span.
vi.mock('@vue-flow/core', () => ({
    Handle: defineComponent({ setup: () => () => h('span') }),
    Position: { Left: 'left', Right: 'right' },
    useVueFlow: () => ({ updateNodeInternals: () => {} })
}))

function mountLoadFolder() {
    const t = nodeTypes.find((n) => n.id === 'mock.load_folder')!
    return mount(PipelineNode, {
        props: {
            id: 'load',
            data: { nodeType: t.id, settings: {}, inputs: {} },
            nodeType: t,
            wired: [],
            problems: []
        }
    })
}

describe('an error output on the canvas', () => {
    it('marks the error output row and only that one', () => {
        const w = mountLoadFolder()
        const rows = w.findAll('.port.out.error-output')
        expect(rows).toHaveLength(1)
        expect(rows[0].find('.port-label').text()).toBe('Failed')

        const files = w.findAll('.port.out').find((r) => r.find('.port-label').text() === 'Files')!
        expect(files.classes()).not.toContain('error-output')
    })

    it('keeps the socket coloured by its type', () => {
        const row = mountLoadFolder().find('.port.out.error-output')
        expect(row.find('.handle').classes()).toContain('port-file')
    })

    it('says on the label that it is an error output', () => {
        const label = mountLoadFolder().find('.port.out.error-output .port-label')
        expect(label.attributes('title')).toMatch(/error output/i)
    })
})
