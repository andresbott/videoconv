import { defineComponent, h } from 'vue'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import PipelineNode from '@/components/pipelines/PipelineNode.vue'
import { nodeTypes } from './pipelineFixtures'

// The store's updateNodeInternals, which the tests check.
const flow = vi.hoisted(() => ({ updateNodeInternals: vi.fn() }))

vi.mock('@vue-flow/core', () => ({
    Handle: defineComponent({ setup: () => () => h('span') }),
    Position: { Left: 'left', Right: 'right' },
    useVueFlow: () => flow
}))

function mountNode(typeId: string, wired: string[]) {
    const t = nodeTypes.find((n) => n.id === typeId)!
    return mount(PipelineNode, {
        props: {
            id: 'n1',
            data: { nodeType: t.id, settings: {}, inputs: {} },
            nodeType: t,
            wired,
            problems: []
        }
    })
}

// Vue Flow measures a node's handles when it mounts or resizes: a node whose
// input handles change asks it to measure that node again.
describe('a node re-measuring its handles', () => {
    beforeEach(() => flow.updateNodeInternals.mockClear())

    it('asks Vue Flow to measure it again when a repeatable input gains an instance', async () => {
        const w = mountNode('mock.container', [])
        await flushPromises()
        expect(flow.updateNodeInternals).not.toHaveBeenCalled()

        await w.setProps({ wired: ['video_1'] })
        await flushPromises()
        expect(flow.updateNodeInternals).toHaveBeenCalledOnce()
        expect(flow.updateNodeInternals).toHaveBeenCalledWith(['n1'])
    })

    it('leaves Vue Flow alone when its handles stay the same', async () => {
        const w = mountNode('mock.save_folder', [])
        await w.setProps({ wired: ['in'] })
        await w.setProps({ problems: ['folder is not set'] })
        await flushPromises()
        expect(flow.updateNodeInternals).not.toHaveBeenCalled()
    })
})
