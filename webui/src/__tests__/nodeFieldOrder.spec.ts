import { defineComponent, h } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import NodeSettingsForm from '@/components/pipelines/NodeSettingsForm.vue'
import PipelineNode from '@/components/pipelines/PipelineNode.vue'
import type { NodeType } from '@/lib/api/types'
import { nodeTypes } from './pipelineFixtures'

// A Handle needs a Vue Flow store; the order of the rows does not.
vi.mock('@vue-flow/core', () => ({
    Handle: defineComponent({ setup: () => () => h('span') }),
    Position: { Left: 'left', Right: 'right' },
    useVueFlow: () => ({ updateNodeInternals: () => {} })
}))

/** The labels of a node's value sockets on the canvas, top to bottom. */
function canvasSockets(t: NodeType): string[] {
    const w = mount(PipelineNode, {
        props: {
            id: 'n1',
            data: { nodeType: t.id, settings: {}, inputs: {} },
            nodeType: t,
            wired: [],
            problems: []
        }
    })
    const value = new Set(t.inputs.filter((p) => !p.stream).map((p) => p.label))
    return w
        .findAll('.port.in .port-label')
        .map((l) => l.text())
        .filter((l) => value.has(l))
}

/** The labels of a node's fields in its edit dialog, top to bottom. */
function dialogFields(t: NodeType): string[] {
    const w = mount(NodeSettingsForm, {
        props: { nodeId: 'n1', nodeType: t, settings: {}, inputs: {}, wired: [] },
        global: { plugins: [PrimeVue] }
    })
    return w.findAll('.field > label').map((l) => l.text().replace(/\*$/, ''))
}

describe('a node’s sockets and its edit dialog', () => {
    it.each(nodeTypes.map((t) => [t.id, t] as const))(
        '%s lists its value sockets in the order of its dialog fields',
        (_id, t) => {
            const sockets = canvasSockets(t)
            const fields = dialogFields(t)
            // The settings with no socket come first, then one field per
            // value socket, in the canvas order.
            expect(fields.slice(fields.length - sockets.length)).toEqual(sockets)
        }
    )
})
